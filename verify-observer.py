#!/usr/bin/env python3
import json,urllib.request,sys
PUBLIC='https://columbia-copal30387.my-vm.work:38446/api/health'
RPC='http://127.0.0.1:37857'
CHAIN='tevra-mainnet-1';GENESIS='736a968a56cab67d98e3fdda0a9f33d066cd019af692962c566cbfd9d6f6bb2c'
def get(url):
    with urllib.request.urlopen(url,timeout=10) as r:return json.load(r)
p=get(PUBLIC);s=get(RPC+'/status')['result']
if p['chain']!=CHAIN or p['genesis_sha256']!=GENESIS or s['node_info']['network']!=CHAIN:sys.exit('Wrong network; stop observer')
h=int(p['height']);local=int(s['sync_info']['latest_block_height'])
if local<h:sys.exit(f'Still syncing: local {local}, sampled public {h}')
b=get(RPC+'/block?height='+str(h))['result']['block_id']['hash']
if p['block_hash'].upper()!=b.upper():sys.exit('HASH MISMATCH: stop and report')
n=get(RPC+'/net_info')['result']['n_peers']
print(json.dumps({'chain':CHAIN,'verified_height':h,'block_hash':b,'local_height':local,'peers':int(n),'matches_bootstrap':True,'single_operator':True},indent=2))
