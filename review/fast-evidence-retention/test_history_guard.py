import unittest
from history_guard import *
class HistoryPolicy(unittest.TestCase):
 def test_fast_blocks(self):
  h=3000000
  self.assertEqual(required_height(h,1,1,806400,28*DAY_NS,lambda n:n*10**9),580800)
 def test_slow_blocks(self):
  h=1000000
  self.assertEqual(required_height(h,1,1,806400,28*DAY_NS,lambda n:n*6*10**9),193600)
 def test_young_network(self):
  self.assertEqual(required_height(1000,1,1,806400,28*DAY_NS,lambda n:n*10**9),1)
 def test_non_one_initial(self):
  self.assertEqual(required_height(1000,900,900,806400,28*DAY_NS,lambda n:n*10**9),900)
 def test_pruned_time_window_fails(self):
  with self.assertRaisesRegex(ValueError,"time-window"):
   required_height(3000000,1,2193600,806400,28*DAY_NS,lambda n:n*10**9)
 def test_pruned_block_window_fails(self):
  with self.assertRaisesRegex(ValueError,"block-window"):
   required_height(1000000,1,200000,806400,28*DAY_NS,lambda n:n*6*10**9)
 def test_block_time_boundary_is_inclusive(self):
  self.assertEqual(required_height(100,1,1,10,20*10**9,lambda n:n*10**9),80)
 def test_known_older_history_passes(self):
  self.assertEqual(required_height(3000000,1,500000,806400,28*DAY_NS,lambda n:n*10**9),580800)
 def test_nanosecond_timestamp(self):
  self.assertEqual(timestamp_ns("1970-01-01T00:00:00.000000001Z"),1)
 def test_budget(self):
  self.assertEqual(signature_budget(4,1)["raw_signature_bytes"],32020531200)
 def test_reject_remote_rpc(self):
  for url in ("http://example.org:37857","https://127.0.0.1","http://127.0.0.1@example.org","http://127.0.0.1/somepath"):
   with self.assertRaises(ValueError):RPC(url)

class LocalRPCFixture(unittest.TestCase):
 def setUp(self):
  import http.server, threading
  self.head=3000000;self.oldest=500000;self.chain="tevra-history-fixture"
  self.missing_validators=False;self.changed=False;self.status_reads=0
  fixture=self
  class Handler(http.server.BaseHTTPRequestHandler):
   def do_GET(self):
    from urllib.parse import urlsplit,parse_qs
    from datetime import datetime,timezone
    import hashlib
    u=urlsplit(self.path);q=parse_qs(u.query)
    def hash_at(h):return hashlib.sha256(str(h).encode()).hexdigest().upper()
    if u.path=="/status":
     fixture.status_reads+=1
     oldest=fixture.oldest+(1 if fixture.changed and fixture.status_reads>=2 else 0)
     result={"node_info":{"network":fixture.chain},"sync_info":{"catching_up":False,"latest_block_height":str(fixture.head),"earliest_block_height":str(oldest),"latest_block_hash":hash_at(fixture.head)}}
    elif u.path=="/block":
     h=int(q["height"][0])
     if h<fixture.oldest:
      self.send_error(404);return
     result={"block_id":{"hash":hash_at(h)},"block":{"header":{"chain_id":fixture.chain,"height":str(h),"time":datetime.fromtimestamp(h,tz=timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")}}}
    elif u.path=="/consensus_params":
     result={"consensus_params":{"evidence":{"max_age_duration":str(28*DAY_NS),"max_age_num_blocks":"806400"}}}
    elif u.path=="/validators":
     result={"block_height":q["height"][0],"total":"0" if fixture.missing_validators else "4","validators":[] if fixture.missing_validators else [{"address":"synthetic"}]}
    else:
     self.send_error(404);return
    body=json.dumps({"result":result}).encode()
    self.send_response(200);self.send_header("Content-Length",str(len(body)));self.end_headers();self.wfile.write(body)
   def log_message(self,*a):pass
  self.http=http.server.ThreadingHTTPServer(("127.0.0.1",0),Handler)
  self.worker=threading.Thread(target=self.http.serve_forever,daemon=True);self.worker.start()
  self.rpc=RPC("http://127.0.0.1:"+str(self.http.server_port))
 def tearDown(self):
  self.http.shutdown();self.http.server_close();self.worker.join()
 def test_full_rpc_guard(self):
  result=inspect(self.rpc,self.chain,1,0)
  self.assertEqual(result["required_from"],580800)
  self.assertEqual(result["policy"],"PASS_NO_SDK_PRUNING")
 def test_positive_pruning_holds(self):
  self.assertEqual(inspect(self.rpc,self.chain,1,806400)["policy"],"HOLD_UNSAFE_OR_UNKNOWN_PRUNING")
 def test_missing_validator_history_holds(self):
  self.missing_validators=True
  with self.assertRaisesRegex(ValueError,"validator set missing"):inspect(self.rpc,self.chain,1,0)
 def test_history_changed_while_checking(self):
  self.changed=True
  with self.assertRaisesRegex(ValueError,"history pruned while checking"):inspect(self.rpc,self.chain,1,0)
 def test_wrong_chain_holds(self):
  with self.assertRaisesRegex(ValueError,"wrong network"):inspect(self.rpc,"other",1,0)
if __name__=="__main__":unittest.main()
