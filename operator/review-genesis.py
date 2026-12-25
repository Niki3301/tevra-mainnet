#!/usr/bin/env python3
"""Build a NEW four-operator review-testnet genesis; never starts a node."""
import argparse, base64, hashlib, json, os, re, shutil, subprocess, tempfile
from pathlib import Path
if not __debug__: raise RuntimeError("Run without Python -O")
CHAIN="tevra-open-review-1"
DENOM="utev"
UNIT=1000000
STAKE=1000*UNIT
BALANCE=1200*UNIT
SUPPLY=4*BALANCE
PQ="/cosmos.crypto.mldsa65.PubKey"
BINARY_SHA="0f267e76774a41771f5f587cb2a125ceebba76dc3ae931865e68953dc9fe1809"
CHARS="qpzry9x8gf2tvdw0s3jn54khce6mua7l"
def digest(p):
    with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
def decode(addr,hrp):
    assert isinstance(addr,str) and addr.startswith(hrp+'1') and len(addr)==len(hrp)+39, "bad address format"
    d=[CHARS.index(x) for x in addr[len(hrp)+1:]]
    return d[:-6] if polymod([ord(x)>>5 for x in hrp]+[0]+[ord(x)&31 for x in hrp]+d)==1 else (_ for _ in ()).throw(ValueError('bad checksum'))
def polymod(values):
    chk=1
    for v in values:
        top=chk>>25;chk=((chk&0x1ffffff)<<5)^v
        for i,k in enumerate((0x3b6a57b2,0x26508e6d,0x1ea119fa,0x3d4233dd,0x2a1462b3)):
            if (top>>i)&1:chk^=k
    return chk
def read(p):
    if p.stat().st_size>2_000_000:raise ValueError('input too large')
    return json.loads(p.read_bytes())
def write(p, data):
    with p.open('xb') as f:f.write(data)
def run(b,home,*args):
    p=subprocess.run([str(b),*args,'--home',str(home)],capture_output=True,timeout=60)
    if p.returncode:raise RuntimeError('tevrad command failed: '+str(args[:2])+' '+p.stderr.decode()[-800:])
def configure(g):
    assert g["chain_id"]==CHAIN
    p=g["consensus"]["params"]
    p["validator"]["pub_key_types"]=["ml_dsa_65"]
    p["block"]={"max_bytes":"524288","max_gas":"18000000"}
    p["evidence"].update(max_age_duration="2419200000000000",max_age_num_blocks="806400",max_bytes="65536")
    app=g["app_state"]
    app["staking"]["params"].update(bond_denom=DENOM,unbonding_time="1814400s")
    app["mint"]["params"].update(mint_denom=DENOM,inflation_min="0.000000000000000000",inflation_max="0.000000000000000000",inflation_rate_change="0.000000000000000000",max_supply=str(SUPPLY))
    app["mint"]["minter"]["inflation"]="0.000000000000000000"
    app["transfer"]["params"]={"send_enabled":False,"receive_enabled":False}
    app["interchainaccounts"]["controller_genesis_state"]["params"]["controller_enabled"]=False
    app["interchainaccounts"]["host_genesis_state"]["params"]={"host_enabled":False,"allow_messages":[]}
    app["bank"]["denom_metadata"]=[{"description":"TEVRA OPEN REVIEW TEST COINS — NO monetary value","denom_units":[{"denom":DENOM,"exponent":0,"aliases":[]},{"denom":"tev","exponent":6,"aliases":[]}],"base":DENOM,"display":"tev","name":"TEVRA REVIEW","symbol":"TEV","uri":"","uri_hash":""}]
    for k in ("min_deposit","expedited_min_deposit"):
        for c in app.get("gov",{}).get("params",{}).get(k,[]):c["denom"]=DENOM
    if app.get("consensus") and app["consensus"].get("params") and app["consensus"]["params"].get("validator"):
        app["consensus"]["params"]["validator"]["pub_key_types"]=["ml_dsa_65"]
def validate_base(g,wallets):
    assert g["chain_id"]==CHAIN and str(g.get("initial_height","1"))=="1"
    app=g["app_state"];p=g["consensus"]["params"]
    assert not g.get("validators") and not app["staking"].get("validators"), "imported state prohibited"
    assert p["validator"]["pub_key_types"]==["ml_dsa_65"]
    assert p["evidence"]["max_age_duration"]=="2419200000000000"
    assert p["evidence"]["max_age_num_blocks"]=="806400"
    assert app["staking"]["params"]["unbonding_time"]=="1814400s"
    assert app["staking"]["params"]["bond_denom"]==DENOM
    assert app["bank"]["supply"]==[{"denom":DENOM,"amount":str(SUPPLY)}]
    assert {a["address"]:a["coins"] for a in app["bank"]["balances"]}=={w:[{"denom":DENOM,"amount":str(BALANCE)}] for w in wallets}
    assert int(app["mint"]["params"]["max_supply"])==SUPPLY
    assert app["transfer"]["params"]=={"send_enabled":False,"receive_enabled":False}
def check_gentx(tx,wallets):
    msgs=tx["body"]["messages"];assert len(msgs)==1
    m=msgs[0];assert m["@type"]=="/cosmos.staking.v1beta1.MsgCreateValidator"
    assert m["value"]=={"denom":DENOM,"amount":str(STAKE)}
    assert m["pubkey"]["@type"]==PQ and len(base64.b64decode(m["pubkey"]["key"],validate=True))==1952
    vc=decode(m["validator_address"],"tevvaloper")
    addr=[w for w in wallets if decode(w,"tev")==vc];assert len(addr)==1
    sig=tx["signatures"];assert len(sig)==1 and len(base64.b64decode(sig[0],validate=True))==3309
    si=tx["auth_info"]["signer_infos"];assert len(si)==1 and si[0]["public_key"]["@type"]==PQ
    pub=base64.b64decode(si[0]["public_key"]["key"],validate=True)
    assert len(pub)==1952
    # 20-byte account address derived from the exact account key.
    data=decode(addr[0],"tev");bits=0;acc=0;out=bytearray()
    for x in data:
        acc=(acc<<5)|x;bits+=5
        if bits>=8: bits-=8;out.append((acc>>bits)&255)
    assert bytes(out)==hashlib.sha256(pub).digest()[:20]
    return addr[0],m["pubkey"]["key"],tx["body"].get("memo","").split("@",1)[0]
def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--binary",required=True,type=Path);p.add_argument("--operators",required=True,type=Path)
    p.add_argument("--output",required=True,type=Path)
    p.add_argument("--base",type=Path);p.add_argument("--gentx",type=Path,nargs=4)
    a=p.parse_args()
    b=a.binary.resolve(strict=True);assert digest(b)==BINARY_SHA,"use verified v1.0.0-source-preview Linux AMD64 build"
    wallets=read(a.operators);assert isinstance(wallets,list) and len(wallets)==4 and len(set(wallets))==4
    for w in wallets:decode(w,"tev")
    os.umask(0o077)
    assert bool(a.base)==bool(a.gentx), "finalize requires --base and four --gentx files"
    with tempfile.TemporaryDirectory(prefix="tevra-review-coordinator-") as td:
        h=Path(td)/"coordinator"
        run(b,h,"init","review-coordinator","--chain-id",CHAIN,"--consensus-key-algo","ml_dsa_65")
        path=h/"config/genesis.json"
        if not a.base:
            for w in wallets:run(b,h,"genesis","add-genesis-account",w,str(BALANCE)+DENOM)
            g=read(path);configure(g);validate_base(g,wallets)
            assert not g["app_state"]["genutil"]["gen_txs"]
            write(a.output,(json.dumps(g,indent=2)+"\n").encode())
        else:
            g=read(a.base);validate_base(g,wallets);assert not g["app_state"]["genutil"]["gen_txs"]
            path.write_bytes(a.base.read_bytes())
            inputs=[read(x) for x in a.gentx];checked=[check_gentx(t,wallets) for t in inputs]
            assert {x[0] for x in checked}==set(wallets) and len({x[1] for x in checked})==4 and len({x[2] for x in checked})==4
            assert all(re.fullmatch(r"[a-f0-9]{40}",x[2]) for x in checked)
            gentxdir=Path(td)/"signed-gentxs";gentxdir.mkdir()
            for i,t in enumerate(inputs): (gentxdir/f"gentx-{i}.json").write_text(json.dumps(t))
            run(b,h,"genesis","collect-gentxs","--gentx-dir",str(gentxdir));run(b,h,"genesis","validate-genesis")
            final=read(path);validate_base(final,wallets)
            final_txs=final["app_state"]["genutil"]["gen_txs"]
            assert len(final_txs)==4
            assert {check_gentx(t,wallets) for t in final_txs}==set(checked)
            write(a.output,path.read_bytes())
    print(CHAIN, "TEST COINS ONLY", "genesis SHA256",digest(a.output))
    print("No private keys exported; no service started. Verify independently before coordinating launch.")
if __name__=="__main__":main()
