#!/usr/bin/env python3
"""Isolated test only; no real mainnet or user data touched."""
import os, time, json, hashlib, subprocess, tempfile, shutil, urllib.request, re, sys, pathlib
from pathlib import Path
ROOT=Path(__file__).resolve().parent
BIN=Path(sys.argv[1]).resolve()
EXPECTED=sys.argv[3] if len(sys.argv)>3 else 'a5e099a24b197b8984ab27b8f18e483e22371d3303a246689ecc81565c293470'
assert hashlib.file_digest(open(BIN,'rb'),'sha256').hexdigest()==EXPECTED
CHAIN='tevra-archive-lab-1'
DENOM='utev'; UNIT=1000000; INIT=1000*UNIT; STAGE=100*UNIT; TOPUP=900*UNIT
D=ROOT/'lab-result.json'
report={'chain':CHAIN,'scope':'four local processes; HTTP replicas serve each real RPC history with simulated partition/corruption; not independent operators','node_binary_sha256':EXPECTED,'restore_sha256':hashlib.file_digest(open(sys.argv[4],'rb'),'sha256').hexdigest(),'verifier_sha256':hashlib.file_digest(open(sys.argv[2],'rb'),'sha256').hexdigest(),'checks':[]}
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
   edit(n.home/'config/app.toml','','min-retain-blocks','0')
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
  transfer=b.tx('bank','send',b.addr,ns[1].addr,'3000000utev')
  log('real signed bank payment confirmed',tx=transfer,amount_tev=3)
  h=max(h,transfer['height'])

  # Capture independently served canonical history from the four live local RPCs.
  import http.server, threading, urllib.parse, base64, copy
  wait(lambda:min(n.height() for n in ns)>=h+5,45)
  end=min(n.height() for n in ns)-1
  first=1
  assert end>=12 and end<256, end
  pin_start=same_block(ns,first);pin_end=same_block(ns,end)
  captured={}
  for n in ns:
   for k in range(first,end+1):
    for typ in ('commit','validators','block'):
     path=f'{typ}?height={k}'+('&per_page=100' if typ=='validators' else '')
     captured[n.i,k,typ]=n.api(path)
  log('four live RPC archives captured',first=first,last=end,anchors=[pin_start,pin_end],transaction_bodies=sum(len(captured[0,k,'block']['block']['data']['txs'] or []) for k in range(first,end+1)))
  restore_height=end-1
  def query(n,*cmd):
   return json.loads(n.run('query',*cmd,'--node',f'tcp://127.0.0.1:{n.rpc}','--height',str(restore_height),'--output','json'))
  def balances(n):
   return {x.addr:query(n,'bank','balance',x.addr,'utev')['balance']['amount'] for x in ns}
  expected_balances=balances(b)
  expected_supply=query(b,'bank','total-supply-of','utev')['amount']['amount']
  expected_validators=validators(b,restore_height)
  expected_app_hash=captured[0,end,'block']['block']['header']['app_hash']
  expected_block_hash=captured[0,restore_height,'block']['block_id']['hash']
  log('pinned original account and supply query',height=restore_height,balances=expected_balances,supply=expected_supply,app_hash=expected_app_hash,block_hash=expected_block_hash)
  for n in ns:n.stop()
  # Each HTTP replica serves a distinct local node's real historical data.
  # Replica 0 corrupts signatures; replica 1 only first segment;
  # replica 2 only middle segment; replica 3 only tail.
  split1=end//3;split2=end*2//3
  mode={'all_bad':False,'gap':False,'tamper_body':False,'tamper_set':False}
  servers=[]
  def serve(i):
   class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self,*_):pass
    def do_GET(self):
     url=urllib.parse.urlparse(self.path);q=urllib.parse.parse_qs(url.query);k=int(q['height'][0]);typ=url.path[1:]
     if (mode['gap'] and k==split1+1) or i==1 and k>split1 or i==2 and not split1<k<=split2 or i==3 and k<=split2:
      self.send_error(404);return
     obj=copy.deepcopy(captured[i,k,typ])
     if (i==0 or mode['all_bad']) and typ=='commit':
      for sig in obj['signed_header']['commit']['signatures']:
       if sig.get('signature'):
        b=bytearray(base64.b64decode(sig['signature']));b[0]^=1;sig['signature']=base64.b64encode(b).decode()
     if mode['tamper_body'] and typ=='block':
      obj['block']['data']['txs']=['YWJj']
     if mode['tamper_set'] and typ=='validators':
      obj['validators'][0]['voting_power']=str(int(obj['validators'][0]['voting_power'])+1)
     data=json.dumps({'result':obj}).encode()
     self.send_response(200);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(data)));self.end_headers();self.wfile.write(data)
   server=http.server.ThreadingHTTPServer(('127.0.0.1',0),Handler)
   threading.Thread(target=server.serve_forever,daemon=True).start()
   servers.append(server)
  for i in range(4):serve(i)
  urls=[f'http://127.0.0.1:{s.server_port}' for s in servers]
  verifier=Path(sys.argv[2]).resolve()
  def verify(name,replicas,good=True,ending=pin_end,starting=pin_start):
   out=root/name
   p=subprocess.run([str(verifier),'-first',str(first),'-last',str(end),'-start-hash',starting,'-end-hash',ending,'-replicas',','.join(replicas),'-out',str(out)],capture_output=True,text=True,timeout=120)
   if good:
    assert p.returncode==0,p.stderr
    result=json.loads(p.stdout);assert result['verified_blocks']==end and (out/'manifest.json').exists()
    assert len(list(out.glob('*.json')))==end*3+1
    log(name,result=result)
    return result
   assert p.returncode!=0 and not out.exists(),p.stdout
   assert not list(root.glob('.tevra-verified-staging-*'))
   log(name,rejected=True,reason=p.stderr.strip().splitlines()[-1])
  try:
   result=verify('distributed-recovery',urls)
   assert len(result['source_blocks'])==3 and result['rejected_attempts']['replica-0']==end
   servers[0].shutdown();servers[0].server_close()
   result=verify('corrupt-replica-offline-recovery',urls)
   assert len(result['source_blocks'])==3

   restore_bin=Path(sys.argv[4]).resolve()
   gene=hashlib.sha256(g.read_bytes()).hexdigest()
   def restoration(name,archive,good=True,gh=gene,z=pin_end):
    out=root/name
    p=subprocess.run([str(restore_bin),'-archive',str(archive),'-genesis',str(g),'-genesis-sha256',gh,'-first-hash',pin_start,'-checkpoint',str(end),'-checkpoint-hash',z,'-out',str(out)],capture_output=True,text=True,timeout=120)
    if not good:
     assert p.returncode!=0 and not out.exists(),p.stdout
     assert not list(root.glob('.tevra-restore-stage-*'))
     log(name,rejected=True,reason=p.stderr.strip().splitlines()[-1])
     return None
    assert p.returncode==0,p.stderr
    result=json.loads(p.stdout)
    assert result['restored_height']==restore_height and result['verified_app_hash']==expected_app_hash
    assert result['executed_transactions']>=7
    assert all(c==0 for h in result['history'] for c in h['tx_codes'])
    assert result['validator_count']==4
    assert (out/'data/application.db').is_dir() and (out/'data/state.db').is_dir() and (out/'data/blockstore.db').is_dir()
    assert sorted(x.name for x in (out/'config').iterdir())==['genesis.json']
    log(name,result=result)
    return out
   archive=root/'distributed-recovery'
   restored=restoration('restored-from-genesis',archive)
   # Restart an actual non-voting observer from restored databases. No copy of
   # signing keys from any original node; fresh unrelated local key only.
   observer=Node(root,4)
   observer.run('init','restored-observer','--chain-id',CHAIN,'--consensus-key-algo','ml_dsa_65')
   assert json.loads(observer.run('comet','show-validator')) not in [n.pk for n in ns]
   shutil.copyfile(g,observer.home/'config/genesis.json')
   shutil.copytree(restored/'data',observer.home/'data',dirs_exist_ok=True)
   c=observer.home/'config/config.toml';r=observer.home/'config/app.toml'
   for section,key,value in [('rpc','laddr',f'"tcp://127.0.0.1:{observer.rpc}"'),('rpc','pprof_laddr','""'),('rpc','unsafe','false'),('p2p','laddr',f'"tcp://127.0.0.1:{observer.p2p}"'),('p2p','external_address','""'),('p2p','persistent_peers','""'),('p2p','seeds','""'),('p2p','pex','false'),('instrumentation','prometheus','false'),('consensus','timeout_commit','"1s"')]:edit(c,section,key,value)
   for section,key,value in [('grpc','enable','false'),('grpc','address',f'"127.0.0.1:{observer.grpc}"'),('api','enable','false'),('','minimum-gas-prices','"0.001utev"')]:edit(r,section,key,value)
   try:
    observer.start()
    wait(lambda:observer.height()==restore_height,30)
    assert observer.api(f'block?height={restore_height}')['block_id']['hash']==expected_block_hash
    assert observer.api('status')['sync_info']['latest_app_hash']==captured[0,restore_height,'block']['block']['header']['app_hash']
    info=observer.api('abci_info')['response']; assert int(info['last_block_height'])==restore_height
    assert base64.b64decode(info['last_block_app_hash']).hex().upper()==expected_app_hash
    assert int(observer.api('status')['validator_info']['voting_power'])==0
    assert balances(observer)==expected_balances
    assert query(observer,'bank','total-supply-of','utev')['amount']['amount']==expected_supply
    assert sorted(validators(observer,restore_height),key=lambda x:x['address'])==sorted(expected_validators,key=lambda x:x['address'])
    time.sleep(3);assert observer.height()==restore_height
    log('isolated restored native observer restarted and queried',height=restore_height,app_hash=expected_app_hash,block_hash=expected_block_hash,balances=expected_balances,supply=expected_supply,validator_count=len(expected_validators),original_nodes_stopped=True)
   finally: observer.stop()
   # Fail closed: archive body, signature, missing height, wrong genesis or pin.
   broken=root/'broken';shutil.copytree(archive,broken)
   p=broken/f'{restore_height:06d}-block.json';original=p.read_bytes()
   obj=json.loads(original);obj['result']['block']['data']['txs']=['YWJj'];p.write_text(json.dumps(obj))
   restoration('tampered-body-rejected',broken,False);p.write_bytes(original)
   p=broken/'000001-commit.json';original=p.read_bytes();obj=json.loads(original)
   for sig in obj['result']['signed_header']['commit']['signatures']:
    if sig.get('signature'):
     bb=bytearray(base64.b64decode(sig['signature']));bb[0]^=1;sig['signature']=base64.b64encode(bb).decode()
   p.write_text(json.dumps(obj));restoration('forged-signature-rejected',broken,False);p.write_bytes(original)
   p=broken/'000002-block.json';p.unlink();restoration('missing-block-rejected',broken,False)
   restoration('wrong-genesis-rejected',archive,False,gh='00'*32)
   restoration('wrong-final-checkpoint-rejected',archive,False,z='00'*32)
  finally:
   for s in servers[1:]:s.shutdown();s.server_close()
  report['result']='PASS';D.write_text(json.dumps(report,indent=2)+'\n')
 finally:
  for n in ns:n.stop()
