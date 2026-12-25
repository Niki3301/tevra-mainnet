#!/usr/bin/env python3
"""Configure a non-voting observer. No root, no wallet or validator funds."""
import argparse, hashlib, json, os, re, shutil, subprocess
from pathlib import Path
ROOT=Path(__file__).resolve().parent
CHAIN='tevra-mainnet-1'
GENESIS='736a968a56cab67d98e3fdda0a9f33d066cd019af692962c566cbfd9d6f6bb2c'
PEER='277b7a46c44aed0b33ab99da05fc73722eb33e66@148.253.209.166:37856'
def digest(path):
    with open(path,'rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
def patch(p,section,key,value):
    raw=p.read_text().splitlines();cur='';count=0;rows=[]
    for row in raw:
        if row.startswith('['):cur=row.strip('[]')
        if cur==section and re.match(r'^\s*'+re.escape(key)+r'\s*=',row):
            row=f'{key} = {value}';count+=1
        rows.append(row)
    if count!=1:raise RuntimeError('Expected config key: '+section+'.'+key)
    p.write_text('\n'.join(rows)+'\n')
def main():
    if os.getuid()==0:raise SystemExit('Run as an ordinary user.')
    p=argparse.ArgumentParser()
    p.add_argument('--binary',type=Path,default=ROOT/'build/tevrad',help='Source-built executable')
    p.add_argument('--home',type=Path,default=Path.home()/'.tevra-mainnet-source-observer')
    p.add_argument('--inbound',action='store_true',help='Listen publicly on P2P port 37856 (optional)')
    a=p.parse_args();home=a.home.expanduser().absolute()
    os.umask(0o077)
    if home.exists() or home.is_symlink():raise SystemExit('Refusing to overwrite an existing node home')
    if digest(ROOT/'genesis.json')!=GENESIS:raise RuntimeError('Genesis checksum mismatch')
    if json.loads((ROOT/'genesis.json').read_text())['chain_id']!=CHAIN:raise RuntimeError('Wrong chain')
    binary=a.binary.expanduser().resolve(strict=True)
    if not binary.is_file() or not os.access(binary,os.X_OK):raise SystemExit('Build tevrad first and provide the executable')
    print('Source-built binary SHA256:',digest(binary))
    home.mkdir(mode=0o700,parents=False)
    b=home/'tevrad'
    with binary.open('rb') as src, b.open('xb') as dst:shutil.copyfileobj(src,dst)
    if digest(b)!=digest(binary):raise RuntimeError('Executable copy checksum mismatch')
    b.chmod(0o700);node=home/'node'
    subprocess.run([str(b),'init','independent-observer','--chain-id',CHAIN,'--consensus-key-algo','ml_dsa_65','--home',str(node)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
    shutil.copyfile(ROOT/'genesis.json',node/'config/genesis.json')
    c=node/'config/config.toml';r=node/'config/app.toml'
    for sec,key,val in [('rpc','laddr','"tcp://127.0.0.1:37857"'),('rpc','pprof_laddr','""'),('rpc','unsafe','false'),('p2p','laddr','"tcp://'+('0.0.0.0' if a.inbound else '127.0.0.1')+':37856"'),('p2p','persistent_peers',json.dumps(PEER)),('p2p','pex','true'),('p2p','max_num_inbound_peers','8'),('p2p','max_num_outbound_peers','8'),('p2p','external_address','""'),('p2p','addr_book_strict','true'),('instrumentation','prometheus','false')]:patch(c,sec,key,val)
    for sec,key,val in [('grpc','enable','false'),('api','enable','false'),('','minimum-gas-prices','"0.001utev"')]:patch(r,sec,key,val)
    subprocess.run([str(b),'genesis','validate-genesis','--home',str(node)],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL,check=True)
    print('GENESIS_OK',GENESIS)
    print('Non-voting observer configured. No service started, no voting power assigned.')
    import shlex
    print('Start:',shlex.join([str(b),'start','--home',str(node)]))
if __name__=='__main__':main()
