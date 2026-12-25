package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	circlml "github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	cfg "github.com/cometbft/cometbft/config"
	cmtml "github.com/cometbft/cometbft/crypto/mldsa65"
	"github.com/cometbft/cometbft/libs/log"
	"github.com/cometbft/cometbft/node"
	"github.com/cometbft/cometbft/p2p"
	"github.com/cometbft/cometbft/privval"
	"github.com/cometbft/cometbft/proxy"
	cmttypes "github.com/cometbft/cometbft/types"
	c "tevra/labcontinuity"
)

const count = 4

type signer struct {
	key  c.Key
	sign func([]byte) []byte
}

func ml() signer {
	p, s, e := circlml.GenerateKey(rand.Reader)
	must(e)
	return signer{c.Key{Alg: c.MLDSA65, Pub: p.Bytes()}, func(b []byte) []byte {
		sig := make([]byte, circlml.SignatureSize)
		must(circlml.SignTo(s, b, []byte("TEVRA-CONTINUITY"), true, sig))
		return sig
	}}
}
func slh() signer {
	p, s, e := slhdsa.GenerateKey(rand.Reader, slhdsa.SHA2_192s)
	must(e)
	q, e := p.MarshalBinary()
	must(e)
	return signer{c.Key{Alg: c.SLH192, Pub: q}, func(b []byte) []byte {
		sig, e := slhdsa.SignRandomized(&s, rand.Reader, slhdsa.NewMessage(b), []byte("TEVRA-CONTINUITY"))
		must(e)
		return sig
	}}
}

type account struct {
	id   c.ID
	hot  signer
	cold [3]signer
}

func cs(w account, i int, data []byte) c.Approval {
	return c.Approval{Index: uint8(i), Signature: w.cold[i].sign(data)}
}
func reg(l *c.Ledger, balance uint64) account {
	w := account{hot: ml(), cold: [3]signer{slh(), slh(), slh()}}
	k := [3]c.Key{w.cold[0].key, w.cold[1].key, w.cold[2].key}
	b := c.RegistrationBytes(w.hot.key, k)
	a := c.Auth{Hot: w.hot.sign(b), Cold: []c.Approval{cs(w, 0, b), cs(w, 1, b), cs(w, 2, b)}}
	id, e := l.GenesisAccount(w.hot.key, k, balance, a)
	must(e)
	w.id = id
	return w
}
func must(e error) {
	if e != nil {
		panic(e)
	}
}
func save(path string, v any) {
	b, e := json.MarshalIndent(v, "", "  ")
	must(e)
	must(os.WriteFile(path, b, 0600))
}
func tx(i c.Intent, a c.Auth) string {
	b, e := json.Marshal(c.Envelope{Intent: &i, Authorization: &a})
	must(e)
	return base64.StdEncoding.EncodeToString(b)
}
func settle(id, target c.ID) string {
	b, e := json.Marshal(c.Envelope{Settle: &c.Settlement{Account: id, Target: target}})
	must(e)
	return base64.StdEncoding.EncodeToString(b)
}
func base(w account, action c.Action, epoch, nonce uint64) c.Intent {
	return c.Intent{Chain: c.Chain, Account: w.id, Epoch: epoch, Nonce: nonce, Expires: 500, Action: action}
}
func pay(w, dst account, action c.Action, epoch, n, amount uint64) c.Intent {
	i := base(w, action, epoch, n)
	i.Amount = amount * c.Unit
	i.Recipient = dst.id
	return i
}
func hot(w account, i c.Intent) c.Auth { return c.Auth{Hot: w.hot.sign(c.Bytes(i))} }
func dual(w account, i c.Intent) c.Auth {
	b := c.Bytes(i)
	return c.Auth{Hot: w.hot.sign(b), Cold: []c.Approval{cs(w, 0, b)}}
}

type manifest struct {
	Index         int
	Peers         string
	GenesisSHA256 string
}

func config(home string, i int) *cfg.Config {
	config := cfg.DefaultConfig().SetRoot(home)
	config.Moniker = fmt.Sprintf("tevra-continuity-lab-%d", i)
	config.RPC.ListenAddress = fmt.Sprintf("tcp://127.0.0.1:%d", 41157+i*100)
	config.RPC.PprofListenAddress = ""
	config.RPC.Unsafe = false
	config.P2P.ListenAddress = fmt.Sprintf("tcp://127.0.0.1:%d", 41156+i*100)
	config.P2P.AllowDuplicateIP = true
	config.P2P.AddrBookStrict = false
	config.P2P.PexReactor = false
	config.Instrumentation.Prometheus = false
	config.Consensus.TimeoutCommit = time.Second
	config.Mempool.Size = 100
	config.Mempool.MaxTxBytes = c.MaxTxBytes
	return config
}
func fixture(root string) {
	if _, e := os.Stat(root); !errors.Is(e, os.ErrNotExist) {
		panic("fixture directory must not exist")
	}
	must(os.MkdirAll(root, 0700))
	l := c.New()
	alice := reg(l, 1000*c.Unit)
	bob := reg(l, 0)
	raw, hash, e := l.Snapshot()
	must(e)
	gstate, e := json.Marshal(c.GenesisState{Snapshot: raw, Hash: hash})
	must(e)
	genesis := cmttypes.GenesisDoc{ChainID: c.Chain, InitialHeight: 1, GenesisTime: time.Now().UTC(), ConsensusParams: cmttypes.DefaultConsensusParams(), AppHash: hash[:], AppState: gstate}
	genesis.ConsensusParams.Validator.PubKeyTypes = []string{"ml_dsa_65"}
	genesis.ConsensusParams.Block.MaxBytes = 1024 * 1024
	genesis.ConsensusParams.Block.MaxGas = 1000000
	var peers []string
	for i := 0; i < count; i++ {
		home := filepath.Join(root, fmt.Sprintf("node%d", i))
		cfg.EnsureRoot(home)
		f := config(home, i)
		pk, e := cmtml.GenPrivKey()
		must(e)
		pv := privval.NewFilePV(pk, f.PrivValidatorKeyFile(), f.PrivValidatorStateFile())
		pv.Save()
		pub, e := pv.GetPubKey()
		must(e)
		genesis.Validators = append(genesis.Validators, cmttypes.GenesisValidator{Address: pub.Address(), PubKey: pub, Power: 10, Name: fmt.Sprintf("lab%d", i)})
		nk, e := p2p.LoadOrGenNodeKey(f.NodeKeyFile())
		must(e)
		peers = append(peers, fmt.Sprintf("%s@127.0.0.1:%d", nk.ID(), 41156+i*100))
	}
	must(genesis.ValidateAndComplete())
	for i := 0; i < count; i++ {
		home := filepath.Join(root, fmt.Sprintf("node%d", i))
		f := config(home, i)
		must(genesis.SaveAs(f.GenesisFile()))
		data, e := os.ReadFile(f.GenesisFile())
		must(e)
		h := sha256.Sum256(data)
		var p []string
		for j, peer := range peers {
			if i != j {
				p = append(p, peer)
			}
		}
		save(filepath.Join(home, "lab-manifest.json"), manifest{i, strings.Join(p, ","), hex.EncodeToString(h[:])})
	}
	// These signed synthetic intents have no private account keys in the output.
	// They are testnet-only and bound to this random lab genesis's account IDs.
	out := map[string]any{"chain": c.Chain, "alice": fmt.Sprintf("%X", alice.id), "bob": fmt.Sprintf("%X", bob.id), "genesis_balance": 1000, "testnet": true}
	first := pay(alice, bob, c.Fast, 0, 0, 60)
	out["first"] = tx(first, hot(alice, first))
	split := pay(alice, bob, c.Fast, 0, 1, 41)
	out["split"] = tx(split, hot(alice, split))
	big := pay(alice, bob, c.Reserve, 0, 1, 200)
	out["unapproved"] = tx(big, hot(alice, big))
	out["reserve"] = tx(big, dual(alice, big))
	out["premature"] = settle(alice.id, c.IntentID(big))
	cancel := base(alice, c.Cancel, 0, 0)
	cancel.Target = c.IntentID(big)
	out["cancel"] = tx(cancel, c.Auth{Cold: []c.Approval{cs(alice, 1, c.Bytes(cancel))}})
	big2 := pay(alice, bob, c.Reserve, 0, 2, 120)
	out["reserve2"] = tx(big2, dual(alice, big2))
	out["settle"] = settle(alice.id, c.IntentID(big2))
	big3 := pay(alice, bob, c.Reserve, 0, 3, 110)
	out["reserve3"] = tx(big3, dual(alice, big3))
	out["cancelled_by_freeze"] = settle(alice.id, c.IntentID(big3))
	freeze := base(alice, c.Freeze, 0, 1)
	z := c.Bytes(freeze)
	f0 := cs(alice, 0, z)
	f1 := cs(alice, 1, z)
	out["freeze_bad"] = tx(freeze, c.Auth{Cold: []c.Approval{f0, f0}})
	out["freeze"] = tx(freeze, c.Auth{Cold: []c.Approval{f0, f1}})
	newHot := slh()
	rotate := base(alice, c.Rotate, 0, 2)
	rotate.NewHot = newHot.key
	b := c.Bytes(rotate)
	out["rotate"] = tx(rotate, c.Auth{Cold: []c.Approval{cs(alice, 0, b), cs(alice, 2, b)}, NewHotProof: newHot.sign(b)})
	post := pay(alice, bob, c.Fast, 1, 0, 20)
	out["old_key"] = tx(post, hot(alice, post))
	alice.hot = newHot
	out["post"] = tx(post, hot(alice, post))
	save(filepath.Join(root, "fixture.json"), out)
	fmt.Println("Created 4 isolated test validators and signed test intents. No private account keys exported.")
}
func start(home string) {
	b, e := os.ReadFile(filepath.Join(home, "lab-manifest.json"))
	must(e)
	var man manifest
	must(json.Unmarshal(b, &man))
	if man.Index < 0 || man.Index >= count {
		panic("lab index")
	}
	f := config(home, man.Index)
	f.P2P.PersistentPeers = man.Peers
	g, e := os.ReadFile(f.GenesisFile())
	must(e)
	sha := sha256.Sum256(g)
	if man.GenesisSHA256 != hex.EncodeToString(sha[:]) {
		panic("genesis changed")
	}
	genesis, e := cmttypes.GenesisDocFromFile(f.GenesisFile())
	must(e)
	if genesis.ChainID != c.Chain {
		panic("test lab only")
	}
	app, e := c.NewLabApp(filepath.Join(home, "data", "continuity-state.json"))
	must(e)
	nk, e := p2p.LoadOrGenNodeKey(f.NodeKeyFile())
	must(e)
	pv := privval.LoadFilePV(f.PrivValidatorKeyFile(), f.PrivValidatorStateFile())
	n, e := node.NewNode(f, pv, nk, proxy.NewLocalClientCreator(app), node.DefaultGenesisDocProviderFunc(f), cfg.DefaultDBProvider, node.DefaultMetricsProvider(f.Instrumentation), log.NewNopLogger())
	must(e)
	must(n.Start())
	fmt.Println("Continuity isolated validator ready", man.Index)
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
	<-sig
	must(n.Stop())
	n.Wait()
}
func main() {
	if len(os.Args) < 2 {
		panic("fixture or start")
	}
	switch os.Args[1] {
	case "fixture":
		fs := flag.NewFlagSet("fixture", flag.ExitOnError)
		out := fs.String("out", "", "new isolated directory")
		fs.Parse(os.Args[2:])
		if *out == "" {
			panic("out required")
		}
		fixture(*out)
	case "start":
		fs := flag.NewFlagSet("start", flag.ExitOnError)
		home := fs.String("home", "", "existing lab home")
		fs.Parse(os.Args[2:])
		if *home == "" {
			panic("home required")
		}
		start(*home)
	default:
		panic("unknown command")
	}
}
