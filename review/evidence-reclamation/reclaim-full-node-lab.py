#!/usr/bin/env python3
"""Isolated test only; no real mainnet or user data touched."""
import os, time, json, hashlib, subprocess, tempfile, shutil, urllib.request, re, sys, pathlib
from pathlib import Path
ROOT=Path(__file__).resolve().parent
BIN=Path(sys.argv[1]).resolve()
EXPECTED='a5e099a24b197b8984ab27b8f18e483e22371d3303a246689ecc81565c293470'
assert hashlib.file_digest(open(BIN,'rb'),'sha256').hexdigest()==EXPECTED
CHAIN='tevra-evidence-reclaim-scaled-lab-1'
DENOM='utev'; UNIT=1000000; INIT=1000*UNIT; STAGE=100*UNIT; TOPUP=900*UNIT
D=ROOT/'lab-result.json'
report={'chain':CHAIN,'scope':'four distinct local processes; synthetic funds; not independent operators','checks':[]}
def log(msg,**kv):
 print(msg,kv,flush=True);report['checks'].append({'step':msg,**kv});D.write_text(json.dumps(report,indent=2)+'\n')
def edit(path,section,key,value):
 rows=path.read_text().splitlines();cur='';n=0
 for i,r in enumerate(rows):
  if r.startswith('['): cur=r.strip('[]')
  if cur==section and re.match(r'^\s*'+re.escape(key)+r'\s*=',r):
   rows[i]=f'{key} = {value}';n+=1
 if n!=1: raise RuntimeError(f'{path.name}:{section}:{key} occurrences {n}')
 path.write_text('\n'.join(rows)+'\n')
class Node:
 def __init__(self,root,i):
  self.i=i;self.home=root/f'node-{i}';self.p2p=48556+i*10;self.rpc=48557+i*10; self.grpc=48590+i*10;self.proc=None
 def run(self,*a):
  e=os.environ.copy(); e.update(GOMAXPROCS='2',GOMEMLIMIT='500MiB')
  p=subprocess.run([str(BIN),*a,'--home',str(self.home)],capture_output=True,text=True,timeout=60,env=e)
  if p.returncode:
   # Don't expose output of key creation.
   err='' if a[:2]==('keys','add') else p.stderr[-1300:]
   raise RuntimeError(f'{self.i}: {a[:3]} failed {err}')
  return p.stdout
 def api(self,path):
  with urllib.request.urlopen(f'http://127.0.0.1:{self.rpc}/{path}',timeout=2) as r:
   o=json.load(r)
  if 'error' in o:raise RuntimeError('RPC '+str(o['error']))
  return o['result']
 def height(self):
  return int(self.api('status')['sync_info']['latest_block_height'])
 def start(self):
  e=os.environ.copy();e.update(GOMAXPROCS='2',GOMEMLIMIT='450MiB')
  self.log=open(self.home.parent/f'node-{self.i}.log','ab')
  self.proc=subprocess.Popen([str(BIN),'start','--home',str(self.home)],stdout=self.log,stderr=self.log,env=e)
 def stop(self):
  if self.proc:
   self.proc.terminate()
   try:self.proc.wait(timeout=12)
   except subprocess.TimeoutExpired:self.proc.kill();self.proc.wait()
   self.proc=None
   self.log.close()
 def tx(self,*cmd):
  out=self.run('tx',*cmd,'--chain-id',CHAIN,'--from','operator','--keyring-backend','test','--node',f'tcp://127.0.0.1:{self.rpc}','--fees','3000utev','--gas','1000000','--broadcast-mode','sync','-y','--output','json')
  j=json.loads(out)
  if int(j.get('code',0))!=0:raise RuntimeError('CheckTx failed '+str(j.get('raw_log',''))[:1000])
  th=j['txhash']
  def waittx():
   a=self.api('tx?hash=0x'+th);assert int(a['tx_result'].get('code',0))==0,a['tx_result'].get('log');return a
  result=wait(waittx,30)
  return {'txhash':th,'height':int(result['height'])}
def wait(fn,timeout=40):
 end=time.monotonic()+timeout;last=None
 while time.monotonic()<end:
  try:
   a=fn()
   if a is not False:return a
  except Exception as e:last=e
  time.sleep(.45)
 raise RuntimeError('timeout '+str(last))
def same_block(nodes,n):
 blocks=[a.api('block?height='+str(n))['block_id']['hash'] for a in nodes];assert len(set(blocks))==1,blocks;return blocks[0]
def validators(n,height=None):
 p='validators?per_page=100'+('&height='+str(height) if height else '')
 return [{'address':v['address'],'power':int(v['voting_power'])} for v in n.api(p)['validators']]
def await_vset(n,powers):
 def check():
  v=validators(n)
  return v if sorted(x['power'] for x in v)==sorted(powers) else False
 return wait(check,40)
def assert_all_ready(ns,behind=3):
 heights=[n.height() for n in ns]
 assert min(heights)>0 and max(heights)-min(heights)<=behind,heights
 assert all(n.api('status')['node_info']['network']==CHAIN for n in ns)
 return heights
with tempfile.TemporaryDirectory(prefix='tevra-onboarding-local-',dir=ROOT) as td:
 root=Path(td);ns=[Node(root,i) for i in range(4)]
 try:
  for n in ns:
   n.run('init',f'lab-node-{n.i}','--chain-id',CHAIN,'--consensus-key-algo','ml_dsa_65')
   n.run('keys','add','operator','--keyring-backend','test','--key-type','ml_dsa_65','--output','json')
   n.addr=n.run('keys','show','operator','-a','--keyring-backend','test').strip()
   n.op=n.run('keys','show','operator','-a','--bech','val','--keyring-backend','test').strip()
   n.pk=json.loads(n.run('comet','show-validator'))
   assert n.pk['@type']=='/cosmos.crypto.mldsa65.PubKey'
   n.id=n.run('comet','show-node-id').strip()
   assert n.addr.startswith('tev1') and n.op.startswith('tevvaloper1')
  assert len({n.id for n in ns})==len({n.addr for n in ns})==4
  b=ns[0]; g=b.home/'config/genesis.json'
  for n in ns:b.run('genesis','add-genesis-account',n.addr,str(INIT+200*UNIT)+DENOM)
  a=json.loads(g.read_text());assert a['chain_id']==CHAIN
  p=a['consensus']['params'];p['validator']['pub_key_types']=['ml_dsa_65']
  p['block']={'max_bytes':'524288','max_gas':'18000000'}
  p['evidence'].update(max_age_duration='2419200000000000',max_age_num_blocks='20',max_bytes='65536')
  app=a['app_state'];app['staking']['params'].update(bond_denom=DENOM,unbonding_time='1814400s')
  app['mint']['params'].update(mint_denom=DENOM,inflation_min='0.000000000000000000',inflation_max='0.000000000000000000',inflation_rate_change='0.000000000000000000',max_supply=str(4*(INIT+200*UNIT)))
  app['mint']['minter']['inflation']='0.000000000000000000'
  app['transfer']['params']={'send_enabled':False,'receive_enabled':False}
  app['interchainaccounts']['controller_genesis_state']['params']['controller_enabled']=False
  app['interchainaccounts']['host_genesis_state']['params']={'host_enabled':False,'allow_messages':[]}
  for k in ('min_deposit','expedited_min_deposit'):
   for c in app.get('gov',{}).get('params',{}).get(k,[]):c['denom']=DENOM
  if app.get('consensus') and app['consensus'].get('params') and app['consensus']['params'].get('validator'):
   app['consensus']['params']['validator']['pub_key_types']=['ml_dsa_65']
  g.write_text(json.dumps(a,indent=2))
  b.run('genesis','gentx','operator',str(INIT)+DENOM,'--chain-id',CHAIN,'--keyring-backend','test','--ip','127.0.0.1','--p2p-port',str(b.p2p))
  b.run('genesis','collect-gentxs');b.run('genesis','validate-genesis')
  for n in ns:
   if n.i:shutil.copyfile(g,n.home/'config/genesis.json')
   n.run('genesis','validate-genesis')
   c=n.home/'config/config.toml';r=n.home/'config/app.toml'
   peers=','.join(f'{o.id}@127.0.0.1:{o.p2p}' for o in ns if o.i!=n.i)
   for section,key,value in [('rpc','laddr',f'"tcp://127.0.0.1:{n.rpc}"'),('rpc','pprof_laddr','""'),('rpc','unsafe','false'),('p2p','laddr',f'"tcp://127.0.0.1:{n.p2p}"'),('p2p','external_address','""'),('p2p','persistent_peers',json.dumps(peers)),('p2p','pex','false'),('p2p','addr_book_strict','false'),('p2p','allow_duplicate_ip','true'),('instrumentation','prometheus','false'),('consensus','timeout_commit','"1s"')]:edit(c,section,key,value)
   for section,key,value in [('grpc','enable','false'),('grpc','address',f'"127.0.0.1:{n.grpc}"'),('api','enable','false'),('','minimum-gas-prices','"0.001utev"')]:edit(r,section,key,value)
  log('fresh isolated genesis validated',nodes=4,initial_stake_tev=1000,unbonding_days=21,evidence_days=28,genesis_sha256=hashlib.sha256(g.read_bytes()).hexdigest())
  for n in ns:
   edit(n.home/'config/app.toml','','min-retain-blocks','1')
   n.start()
  heights=wait(lambda:assert_all_ready(ns),60);h=min(heights)
  log('all four running and same block',height=h,hash=same_block(ns,h),initial_powers=validators(b))
  assert len(validators(b))==1
  for i,n in enumerate(ns[1:],1):
   wait(lambda:assert_all_ready(ns),20)
   req={'pubkey':n.pk,'amount':str(STAGE)+DENOM,'moniker':f'local-lab-{i}','commission-rate':'0.10','commission-max-rate':'0.20','commission-max-change-rate':'0.01','min-self-delegation':'100000000'}
   vf=n.home/'validator-lab.json';vf.write_text(json.dumps(req))
   tx=n.tx('staking','create-validator',str(vf))
   powers=[1000]+[100]*i
   vs=await_vset(b,powers)
   log('new validator consent and activation',node=i,tx=tx,powers=[v['power'] for v in vs])
  for i,n in enumerate(ns[1:],1):
   wait(lambda:assert_all_ready(ns),20)
   tx=n.tx('staking','delegate',n.op,str(TOPUP)+DENOM)
   vs=await_vset(b,[1000]*(i+1)+[100]*(3-i))
   log('separate operator self-delegation topup',node=i,tx=tx,powers=[v['power'] for v in vs])
  h=min(wait(lambda:assert_all_ready(ns),20))
  log('four equal validators verified',height=h,hash=same_block(ns,h),powers=[v['power'] for v in validators(b)])
  # take bootstrap validator offline after admission; all remaining must advance.
  before=ns[1].height();b.stop()
  after=wait(lambda: ns[1].height() if ns[1].height()>=before+3 else False,30)
  assert_all_ready(ns[1:],5)
  log('bootstrap disconnected: other three finalized',before=before,after=after,hash=same_block(ns[1:],before+2))
  # Restore stopped node, verify same history.
  b.start();heights=wait(lambda:assert_all_ready(ns),60);h=min(heights);log('bootstrap recovered and matched',height=h,hash=same_block(ns,h))
  # Two offline => no >2/3 votes; consensus must safely stall.
  ns[2].stop();ns[3].stop();time.sleep(5);h=b.height();time.sleep(8);h2=b.height();assert h2==h,(h,h2)
  log('two of four offline: chain safely stopped',height=h)
  ns[2].start();ns[3].start()
  h3=wait(lambda:b.height() if b.height()>h+2 else False,45)
  hs=wait(lambda:assert_all_ready(ns),60);n=min(hs)
  log('recovered quorum without history reset',height=n,hash=same_block(ns,n))
  wait(lambda:min(n.height() for n in ns)>=35,60)
  h4=min(n.height() for n in ns)
  starts=[int(n.api('status')['sync_info']['earliest_block_height']) for n in ns]
  assert min(starts)>1,starts
  log('live body pruning reached every node',height=h4,earliest=starts,hash=same_block(ns,h4))
  for n in ns:n.stop()
  inspector=ROOT.parent/'inspect-lab-history'
  for n in ns:
   result=subprocess.run([str(inspector),str(n.home)],capture_output=True,text=True,timeout=20)
   assert result.returncode==0,result.stderr
   check=json.loads(result.stdout)
   assert check['old_header_retained'] and check['old_commit_retained'] and check['cursor_not_advanced']
   log('stopped real node blockstore verified',node=n.i,check=check)
   logs=(root/f'node-{n.i}.log').read_text()
   assert 'retired evidence reclamation held' not in logs, 'Unexpected reclaim hold'
  report['result']='PASS';D.write_text(json.dumps(report,indent=2)+'\n')
 finally:
  for n in ns:n.stop()
