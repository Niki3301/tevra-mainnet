#!/usr/bin/env python3
"""Isolated test only; no real mainnet or user data touched."""
import os, time, json, hashlib, subprocess, tempfile, shutil, urllib.request, re, sys, pathlib
from pathlib import Path
ROOT=Path(__file__).resolve().parent
BIN=Path(sys.argv[1]).resolve()
EXPECTED='0f267e76774a41771f5f587cb2a125ceebba76dc3ae931865e68953dc9fe1809'
assert hashlib.file_digest(open(BIN,'rb'),'sha256').hexdigest()==EXPECTED
NEW=Path(sys.argv[2]).resolve()
CHAIN='tevra-evidence-migration-lab-1'
DENOM='utev'; UNIT=1000000; INIT=1000*UNIT; STAGE=100*UNIT; TOPUP=900*UNIT
D=ROOT/'migration-result.json'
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
 def start(self, binary=None):
  e=os.environ.copy();e.update(GOMAXPROCS='2',GOMEMLIMIT='450MiB')
  self.log=open(self.home.parent/f'node-{self.i}.log','ab')
  self.proc=subprocess.Popen([str(binary or BIN),'start','--home',str(self.home)],stdout=self.log,stderr=self.log,env=e)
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
with tempfile.TemporaryDirectory(prefix='tevra-evidence-local-',dir=ROOT) as td:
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
  p['evidence'].update(max_age_duration='172800000000000',max_age_num_blocks='100000',max_bytes='65536')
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
  for n in ns:
   if n.i:shutil.copyfile(g,n.home/'config/genesis.json')
   n.run('genesis','gentx','operator',str(INIT)+DENOM,'--chain-id',CHAIN,'--keyring-backend','test','--ip','127.0.0.1','--p2p-port',str(n.p2p))
   if n.i:
    for gt in (n.home/'config/gentx').glob('*.json'):shutil.copyfile(gt,b.home/'config/gentx'/gt.name)
  b.run('genesis','collect-gentxs');b.run('genesis','validate-genesis')
  for n in ns:
   if n.i:shutil.copyfile(g,n.home/'config/genesis.json')
   n.run('genesis','validate-genesis')
   c=n.home/'config/config.toml';r=n.home/'config/app.toml'
   peers=','.join(f'{o.id}@127.0.0.1:{o.p2p}' for o in ns if o.i!=n.i)
   for section,key,value in [('rpc','laddr',f'"tcp://127.0.0.1:{n.rpc}"'),('rpc','pprof_laddr','""'),('rpc','unsafe','false'),('p2p','laddr',f'"tcp://127.0.0.1:{n.p2p}"'),('p2p','external_address','""'),('p2p','persistent_peers',json.dumps(peers)),('p2p','pex','false'),('p2p','addr_book_strict','false'),('p2p','allow_duplicate_ip','true'),('instrumentation','prometheus','false'),('consensus','timeout_commit','"1s"')]:edit(c,section,key,value)
   for section,key,value in [('grpc','enable','false'),('grpc','address',f'"127.0.0.1:{n.grpc}"'),('api','enable','false'),('','minimum-gas-prices','"0.001utev"')]:edit(r,section,key,value)

  genesis_hash=hashlib.sha256(g.read_bytes()).hexdigest()
  log('fresh original-parameter genesis validated',nodes=4,unbonding_days=21,evidence_days=2,genesis_sha256=genesis_hash)
  for n in ns:
   edit(n.home/'config/app.toml','','min-retain-blocks','0')
   n.start()
  heights=wait(lambda:assert_all_ready(ns),60);h=min(heights)
  log('four validators on original executable',height=h,hash=same_block(ns,h),initial_powers=validators(b))
  assert len(validators(b))==4
  def evidence_at(n,h):
   return n.api('consensus_params?height='+str(h))['consensus_params']['evidence']
  current=evidence_at(b,b.height())
  assert int(current['max_age_duration'])==172800000000000,current
  assert int(current['max_age_num_blocks'])==100000,current
  log('original consensus parameters confirmed from RPC',params=current)
  pay=b.tx('bank','send','operator',ns[1].addr,'3000000utev') 
  unbond=ns[2].tx('staking','unbond',ns[2].op,'10000000utev')
  log('pre-upgrade real committed transactions',payment=pay,unbond=unbond)
  def query(n,*a):
   return json.loads(n.run('query',*a,'--node',f'tcp://127.0.0.1:{n.rpc}','--output','json'))
  def balances(n):
   return [query(n,'bank','balances',x.addr)['balances'] for x in ns]
  def unbonding(n):
   return query(n,'staking','unbonding-delegation',ns[2].addr,ns[2].op)
  old_bal=balances(b);old_ub=unbonding(b)
  log('pre-upgrade balances and pending 21-day unbonding recorded',balances=old_bal,unbonding=old_ub)
  # Hold the last old block sufficiently before activation, then stop every process.
  h=min(wait(lambda:assert_all_ready(ns),20))
  assert h<20,h
  orig_hash=same_block(ns,h)
  for n in ns:n.stop()
  # Candidate is restricted to this synthetic chain and exact block 21.
  for n in ns:n.start(NEW)
  heights=wait(lambda:assert_all_ready(ns),60)
  wait(lambda:min(n.height() for n in ns)>=24,75)
  assert same_block(ns,h)==orig_hash
  for n in ns:
   assert hashlib.sha256((n.home/'config/genesis.json').read_bytes()).hexdigest()==genesis_hash
   before=evidence_at(n,20);after=evidence_at(n,22)
   assert int(before['max_age_duration'])==172800000000000,before
   assert int(after['max_age_duration'])==2419200000000000,after
   assert int(after['max_age_num_blocks'])==806400,after
   assert before['max_bytes']==after['max_bytes']
   assert balances(n)==old_bal
   assert unbonding(n)==old_ub
  log('all four preserved genesis, history, balances and unbonding',pre_height=h,pre_hash=orig_hash,old_params=before,new_params=after,activation_height=21)
  # Compare state commitment and block identity after the migration.
  h2=min(n.height() for n in ns)
  hashes=[n.api('block?height='+str(h2))['block']['header']['app_hash'] for n in ns]
  assert len(set(hashes))==1,hashes
  log('post-migration consensus agrees',height=h2,block_hash=same_block(ns,h2),app_hash=hashes[0])
  pay2=ns[1].tx('bank','send','operator',ns[0].addr,'1000000utev')
  log('post-upgrade payment committed',payment=pay2)
  # Restart one upgraded node and check no reset or repeated migration.
  b.stop();b.start(NEW)
  wait(lambda:b.height()>=pay2['height']+2,50)
  h3=min(n.height() for n in ns)
  assert int(evidence_at(b,h3)['max_age_duration'])==2419200000000000
  log('restarted upgraded node agrees',height=h3,hash=same_block(ns,h3))
  report['result']='PASS';report['candidate_sha256']=hashlib.file_digest(open(NEW,'rb'),'sha256').hexdigest()
  D.write_text(json.dumps(report,indent=2)+'\n')
 finally:
  for n in ns:n.stop()
