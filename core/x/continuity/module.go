// Isolated testnet candidate. No production upgrade handler.
// Stores the validated Continuity state behind a module escrow with no mint/burn permissions.
package continuity

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"

	corestore "cosmossdk.io/core/store"
	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	s "tevra/x/continuity/state"
	t "tevra/x/continuity/types"
)

const Name = "continuity"
const maxBytes = 128 * 1024

var snapshotKey = []byte("continuity-v1")
var rowPrefix = []byte("continuity-v2/account/")
var aggregateKey = []byte("continuity-v2/total")

type stored struct {
	Snapshot []byte
	Hash     s.ID
}
type Registration struct {
	Hot    s.Key
	Cold   [3]s.Key
	Proofs s.Auth
}
type Settlement struct {
	Account, Target s.ID
	External        bool
}
type Envelope struct {
	Intent        *s.Intent
	Authorization *s.Auth
	Settle        *Settlement
}
type Keeper struct {
	store corestore.KVStoreService
	bank  bankkeeper.Keeper
}

func NewKeeper(service corestore.KVStoreService, bank bankkeeper.Keeper) Keeper {
	return Keeper{service, bank}
}
func decode(b []byte, v any) error {
	if len(b) == 0 || len(b) > maxBytes {
		return errors.New("continuity payload size")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("trailing data")
	}
	// A fresh-chain wire-version gate. Go JSON otherwise silently ignores extra
	// fixed-array elements, zero fills missing elements, folds field case and
	// selects the last duplicate key. Wallet signing already marshals these
	// exact typed structs. Reject alternate wire representations entirely.
	canonical, e := json.Marshal(v)
	if e != nil || !bytes.Equal(b, canonical) {
		return errors.New("noncanonical continuity payload")
	}
	return nil
}
func token(n uint64) sdk.Coin { return sdk.NewCoin("utev", sdkmath.NewIntFromUint64(n)) }
func amount(text string) (uint64, error) {
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, errors.New("integer utev required")
		}
	}
	n, e := strconv.ParseUint(text, 10, 64)
	if e != nil || n == 0 || n > 1000000000000 {
		return 0, errors.New("test deposit must be between 1 utev and 1,000,000 TEV")
	}
	return n, nil
}
func id(raw []byte) (s.ID, error) {
	var v s.ID
	if len(raw) != 32 {
		return v, errors.New("protected account ID must be 32 bytes")
	}
	copy(v[:], raw)
	return v, nil
}

// The v2 storage is a fresh-chain candidate only; refuses existing legacy data.
type kvRows struct{ kv corestore.KVStore }

func rowKey(id s.ID) []byte { return append(append([]byte(nil), rowPrefix...), id[:]...) }
func (r kvRows) ReadAccount(id s.ID) ([]byte, error) {
	key := rowKey(id)
	b, e := r.kv.Get(key)
	if e != nil {
		return nil, e
	}
	if len(b) == 0 {
		has, e := r.kv.Has(key)
		if e != nil {
			return nil, e
		}
		if has {
			return nil, errors.New("empty persisted row")
		}
		return nil, nil
	}
	return b, nil
}
func (r kvRows) ReadTotal() (uint64, error) {
	v, e := r.kv.Get(aggregateKey)
	if e != nil {
		return 0, e
	}
	if len(v) == 0 {
		has, e := r.kv.Has(aggregateKey)
		if e != nil {
			return 0, e
		}
		if has {
			return 0, errors.New("empty aggregate")
		}
		return 0, nil
	}
	if len(v) != 8 {
		return 0, errors.New("aggregate width")
	}
	return binary.BigEndian.Uint64(v), nil
}
func (k Keeper) escrow(ctx context.Context) sdkmath.Int {
	return k.bank.GetBalance(ctx, authtypes.NewModuleAddress(Name), "utev").Amount
}
func (k Keeper) rows(ctx context.Context) (kvRows, error) {
	c := sdk.UnwrapSDKContext(ctx)
	if c.ChainID() != s.Chain || c.BlockHeight() < 1 {
		return kvRows{}, errors.New("sharded Continuity fresh lab chain only")
	}
	kv := k.store.OpenKVStore(ctx)
	has, e := kv.Has(snapshotKey)
	if e != nil {
		return kvRows{}, e
	}
	if has {
		return kvRows{}, errors.New("legacy state found; migration not enabled")
	}
	return kvRows{kv}, nil
}
func (k Keeper) prepare(ctx context.Context) (kvRows, uint64, error) {
	r, e := k.rows(ctx)
	if e != nil {
		return r, 0, e
	}
	c := sdk.UnwrapSDKContext(ctx)
	n, e := r.ReadTotal()
	if e != nil {
		return r, 0, e
	}
	if !k.escrow(ctx).Equal(sdkmath.NewIntFromUint64(n)) {
		return r, 0, errors.New("escrow aggregate mismatch")
	}
	return r, uint64(c.BlockHeight()), nil
}

// All bank changes and writes are made inside an explicit child cache, committed only
// after the checked old rows and aggregate exactly match and the new escrow matches.
func (k Keeper) commit(ctx context.Context, r kvRows, p s.ShardPlan) error {
	n, e := r.ReadTotal()
	if e != nil {
		return e
	}
	if n != p.OldTotal {
		return errors.New("stale aggregate")
	}
	reads := make([]s.ID, 0, len(p.Reads))
	for id := range p.Reads {
		reads = append(reads, id)
	}
	sort.Slice(reads, func(i, j int) bool { return bytes.Compare(reads[i][:], reads[j][:]) < 0 })
	for _, id := range reads {
		b := p.Reads[id]
		old, e := r.ReadAccount(id)
		if e != nil {
			return e
		}
		if !bytes.Equal(b, old) {
			return errors.New("stale account row")
		}
	}
	if !k.escrow(ctx).Equal(sdkmath.NewIntFromUint64(p.Total)) {
		return errors.New("new escrow mismatch")
	}
	ids := make([]s.ID, 0, len(p.Writes))
	for id := range p.Writes {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	for _, id := range ids {
		if e = r.kv.Set(rowKey(id), p.Writes[id]); e != nil {
			return e
		}
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], p.Total)
	return r.kv.Set(aggregateKey, buf[:])
}
func (k Keeper) Open(ctx context.Context, m *t.MsgOpen) (*t.MsgOpenResponse, error) {
	// Charge before JSON parsing, row access or cryptographic checks.
	sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(250000, "continuity bounded message work")
	sender, e := sdk.AccAddressFromBech32(m.Sender)
	if e != nil {
		return nil, e
	}
	n, e := amount(m.Amount)
	if e != nil {
		return nil, e
	}
	var reg Registration
	if e = decode(m.Registration, &reg); e != nil {
		return nil, e
	}
	c, write := sdk.UnwrapSDKContext(ctx).CacheContext()
	r, h, e := k.prepare(c)
	if e != nil {
		return nil, e
	}
	p, id, e := s.PlanOpen(r, h, reg.Hot, reg.Cold, n, reg.Proofs)
	if e != nil {
		return nil, e
	}
	if e = k.bank.SendCoinsFromAccountToModule(c, sender, Name, sdk.NewCoins(token(n))); e != nil {
		return nil, e
	}
	if e = k.commit(c, r, p); e != nil {
		return nil, e
	}
	write()
	return &t.MsgOpenResponse{AccountId: id[:]}, nil
}
func (k Keeper) Deposit(ctx context.Context, m *t.MsgDeposit) (*t.MsgDepositResponse, error) {
	// Charge before JSON parsing, row access or cryptographic checks.
	sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(250000, "continuity bounded message work")
	sender, e := sdk.AccAddressFromBech32(m.Sender)
	if e != nil {
		return nil, e
	}
	n, e := amount(m.Amount)
	if e != nil {
		return nil, e
	}
	account, e := id(m.AccountId)
	if e != nil {
		return nil, e
	}
	c, write := sdk.UnwrapSDKContext(ctx).CacheContext()
	r, h, e := k.prepare(c)
	if e != nil {
		return nil, e
	}
	p, e := s.PlanDeposit(r, h, account, n)
	if e != nil {
		return nil, e
	}
	if e = k.bank.SendCoinsFromAccountToModule(c, sender, Name, sdk.NewCoins(token(n))); e != nil {
		return nil, e
	}
	if e = k.commit(c, r, p); e != nil {
		return nil, e
	}
	write()
	return &t.MsgDepositResponse{}, nil
}
func (k Keeper) destination(v string) (sdk.AccAddress, error) {
	dst, e := sdk.AccAddressFromBech32(v)
	if e != nil || dst.String() != v || k.bank.BlockedAddr(dst) || dst.Equals(authtypes.NewModuleAddress(Name)) {
		return nil, errors.New("invalid or blocked external recipient")
	}
	return dst, nil
}
func (k Keeper) Submit(ctx context.Context, m *t.MsgSubmit) (*t.MsgSubmitResponse, error) {
	// Charge before JSON parsing, row access or cryptographic checks.
	sdk.UnwrapSDKContext(ctx).GasMeter().ConsumeGas(250000, "continuity bounded message work")
	if _, e := sdk.AccAddressFromBech32(m.Sender); e != nil {
		return nil, e
	}
	var env Envelope
	if e := decode(m.Payload, &env); e != nil {
		return nil, e
	}
	c, write := sdk.UnwrapSDKContext(ctx).CacheContext()
	r, h, e := k.prepare(c)
	if e != nil {
		return nil, e
	}
	var p s.ShardPlan
	var intentID s.ID
	if env.Settle != nil {
		if env.Intent != nil || env.Authorization != nil {
			return nil, errors.New("ambiguous settlement")
		}
		q := env.Settle
		intentID = q.Target
		var address string
		var n uint64
		p, address, n, e = s.PlanFinalize(r, h, q.Account, q.Target, q.External)
		if e != nil {
			return nil, e
		}
		if q.External {
			dst, e := k.destination(address)
			if e != nil {
				return nil, e
			}
			if e = k.bank.SendCoinsFromModuleToAccount(c, Name, dst, sdk.NewCoins(token(n))); e != nil {
				return nil, e
			}
		}
	} else {
		if env.Intent == nil || env.Authorization == nil {
			return nil, errors.New("signatures required")
		}
		if env.Intent.Action == s.Withdraw {
			if _, e = k.destination(env.Intent.ExternalRecipient); e != nil {
				return nil, e
			}
		}
		p, e = s.PlanApply(r, h, *env.Intent, *env.Authorization)
		if e != nil {
			return nil, e
		}
		intentID = s.IntentID(*env.Intent)
	}
	if e = k.commit(c, r, p); e != nil {
		return nil, e
	}
	write()
	return &t.MsgSubmitResponse{IntentId: intentID[:]}, nil
}

// Constant-time online check of the maintained aggregate versus bank escrow. The
// full independent row sum below is deliberately not exposed via public RPC.
func (k Keeper) State(ctx context.Context, _ *t.QueryStateRequest) (*t.QueryStateResponse, error) {
	r, e := k.rows(ctx)
	if e != nil {
		return nil, e
	}
	n, e := r.ReadTotal()
	if e != nil {
		return nil, e
	}
	esc := k.escrow(ctx)
	return &t.QueryStateResponse{EscrowUtev: esc.String(), InternalUtev: fmt.Sprint(n), Invariant: esc.Equal(sdkmath.NewIntFromUint64(n))}, nil
}
func (k Keeper) Account(ctx context.Context, q *t.QueryAccountRequest) (*t.QueryAccountResponse, error) {
	id, e := id(q.AccountId)
	if e != nil {
		return nil, e
	}
	r, e := k.rows(ctx)
	if e != nil {
		return nil, e
	}
	b, e := r.ReadAccount(id)
	if e != nil {
		return nil, e
	}
	v, e := s.ReadShardView(id, b, uint64(sdk.UnwrapSDKContext(ctx).BlockHeight()))
	if e != nil {
		return nil, e
	}
	j, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	return &t.QueryAccountResponse{AccountJson: j}, nil
}

// Offline/admin full invariant: every row independently parsed; not a public query.
func auditRows(r kvRows, h uint64) error {
	it, e := r.kv.Iterator(rowPrefix, []byte("continuity-v2/account0"))
	if e != nil {
		return e
	}
	defer it.Close()
	var sum uint64
	for ; it.Valid(); it.Next() {
		key := it.Key()
		if len(key) != len(rowPrefix)+32 || !bytes.HasPrefix(key, rowPrefix) {
			return errors.New("unexpected row key")
		}
		var id s.ID
		copy(id[:], key[len(rowPrefix):])
		n, refs, e := s.AuditShardRow(id, it.Value(), h)
		if e != nil {
			return e
		}
		for _, ref := range refs {
			b, err := r.ReadAccount(ref)
			if err != nil {
				return err
			}
			if len(b) == 0 {
				return errors.New("missing protected reserve recipient")
			}
		}
		if math.MaxUint64-sum < n {
			return errors.New("full sum overflow")
		}
		sum += n
	}
	if e = it.Error(); e != nil {
		return e
	}
	total, e := r.ReadTotal()
	if e != nil {
		return e
	}
	if total != sum {
		return errors.New("full row sum mismatch")
	}
	return nil
}

type AppModule struct{ keeper Keeper }

func NewAppModule(k Keeper) AppModule                                         { return AppModule{k} }
func (AppModule) Name() string                                                { return Name }
func (AppModule) IsAppModule()                                                {}
func (AppModule) IsOnePerModuleType()                                         {}
func (AppModule) RegisterLegacyAminoCodec(*codec.LegacyAmino)                 {}
func (AppModule) RegisterInterfaces(r codectypes.InterfaceRegistry)           { t.RegisterInterfaces(r) }
func (AppModule) RegisterGRPCGatewayRoutes(client.Context, *runtime.ServeMux) {}
func (m AppModule) RegisterServices(cfg module.Configurator) {
	t.RegisterMsgServer(cfg.MsgServer(), m.keeper)
	t.RegisterQueryServer(cfg.QueryServer(), m.keeper)
}
func (AppModule) ConsensusVersion() uint64 { return 2 }
