#!/usr/bin/env python3
"""Read-only local RPC evidence history preflight. Never prunes, writes or signs."""
import argparse, base64, calendar, datetime, json, re, sys, tomllib
import urllib.parse, urllib.request

DAY_NS = 86400 * 10**9
def timestamp_ns(s):
    m = re.fullmatch(r'(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d{1,9}))?Z', s)
    if not m:
        raise ValueError("RPC must provide UTC RFC3339 timestamps")
    d = datetime.datetime.strptime(m[1], "%Y-%m-%dT%H:%M:%S")
    return calendar.timegm(d.timetuple())*10**9 + int((m[2] or "").ljust(9,"0"))

def required_height(head, initial, oldest, max_blocks, max_ns, get_time):
    """Both thresholds expire: retain older of time and block boundaries.
    Unknown pruned timestamps fail closed. No returned height authorizes pruning."""
    if not initial <= oldest <= head or max_blocks <= 0 or max_ns <= 0:
        raise ValueError("invalid height or evidence parameters")
    cutoff = get_time(head) - max_ns
    block_floor=max(initial, head-max_blocks)
    if oldest > block_floor:
        raise ValueError("block-window history already missing")
    if oldest>initial and get_time(oldest)>=cutoff:
        raise ValueError("time-window coverage cannot be proved from retained history")
    # Inclusive threshold: an infraction at exactly cutoff is still valid.
    lo,hi=oldest,head
    if get_time(lo)>=cutoff:
        time_floor=lo
    else:
        while lo<hi:
            mid=(lo+hi)//2
            if get_time(mid)<cutoff:lo=mid+1
            else:hi=mid
        time_floor=lo
    return min(block_floor,time_floor)

def signature_budget(count, seconds, days=28, window=806400):
    if count<1 or seconds<=0:raise ValueError("positive count and interval required")
    # Fixed cadence scenario. Actual node disk will exceed raw commit signatures.
    import math
    n=max(window, math.ceil(days*86400/seconds))
    return {"validators":count,"block_seconds":seconds,"retained_blocks":n,
            "raw_signature_bytes":n*count*3309,"raw_signature_GB":round(n*count*3309/1e9,3)}

class RPC:
    def __init__(self,url):
        p=urllib.parse.urlsplit(url)
        if p.scheme!="http" or p.hostname not in ("127.0.0.1","::1") or p.username or p.password or p.query or p.fragment or p.path not in ("","/"):
            raise ValueError("Only plain loopback RPC accepted")
        self.base=url.rstrip("/")
        # Direct loopback, no proxy, redirects disabled.
        class NoRedirect(urllib.request.HTTPRedirectHandler):
            def redirect_request(self,*a,**k): raise ValueError("redirect refused")
        self.client=urllib.request.build_opener(urllib.request.ProxyHandler({}),NoRedirect())
    def __call__(self,path,**query):
        q=urllib.parse.urlencode(query)
        with self.client.open(self.base+"/"+path+("?" + q if q else ""),timeout=5) as r:
            data=json.loads(r.read(16*1024*1024+1))
        if "error" in data: raise ValueError("RPC error on "+path+": "+str(data["error"])[:200])
        return data["result"]

def inspect(rpc, chain, initial, retain_config):
    first=rpc("status")
    sync=first["sync_info"]
    if first["node_info"]["network"]!=chain or sync["catching_up"] is not False:
        raise ValueError("wrong network or node catching up")
    head=int(sync["latest_block_height"]);oldest=int(sync["earliest_block_height"])
    cache={}
    def block(h):
        if h not in cache:
            obj=rpc("block",height=h);hdr=obj["block"]["header"]
            if int(hdr["height"])!=h or hdr["chain_id"]!=chain:
                raise ValueError("wrong historical header")
            cache[h]=obj
        return cache[h]
    def tm(h):return timestamp_ns(block(h)["block"]["header"]["time"])
    anchor=block(head)["block_id"]["hash"]
    if anchor!=sync["latest_block_hash"]:raise ValueError("status/block hash mismatch")
    params=rpc("consensus_params",height=head)["consensus_params"]["evidence"]
    max_ns=int(params["max_age_duration"]);max_blocks=int(params["max_age_num_blocks"])
    floor=required_height(head,initial,oldest,max_blocks,max_ns,tm)
    # Check actual historical headers and validator set at oldest required boundary.
    # This samples availability; it does not exhaustively verify every historical block.
    for h in sorted({floor,head}):
        _=block(h)
        v=rpc("validators",height=h,per_page=1)
        if int(v["block_height"])!=h or int(v["total"])<1 or not v["validators"]:
            raise ValueError("required historical validator set missing")
    if tm(floor)>tm(head):raise ValueError("nonmonotonic timestamps")
    if floor>oldest:
        prior=floor-1
        if not (head-prior>max_blocks and tm(head)-tm(prior)>max_ns):
            raise ValueError("floor not conservative")
    last=rpc("status")
    if last["node_info"]["network"]!=chain or last["sync_info"]["catching_up"] is not False:
        raise ValueError("node changed during check")
    if int(last["sync_info"]["earliest_block_height"])>oldest:
        raise ValueError("history pruned while checking")
    fresh=rpc("block",height=head)
    if fresh["block_id"]["hash"]!=anchor:raise ValueError("anchor changed")
    result={"chain":chain,"height":head,"anchor":anchor,"earliest":oldest,
            "required_from":floor,"blocks_minimum_at_anchor":head-floor+1,
            "evidence_duration_days":max_ns/DAY_NS,"evidence_block_window":max_blocks,
            "min_retain_blocks":retain_config,"history_sample":"pass",
            "policy":"PASS_NO_SDK_PRUNING" if retain_config==0 else "HOLD_UNSAFE_OR_UNKNOWN_PRUNING",
            "note":"Sample check only, no pruning authorization; check storage, external pruning, and all history separately."}
    return result

def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--rpc",default="http://127.0.0.1:37857")
    p.add_argument("--chain",required=True)
    p.add_argument("--initial-height",type=int,required=True)
    p.add_argument("--app-toml",required=True,help="Local node app.toml, read only")
    a=p.parse_args()
    try:
        # Only read the expected local configuration; never print any other setting.
        with open(a.app_toml,"rb") as f: cfg=tomllib.load(f)
        retain=cfg.get("min-retain-blocks")
        if type(retain) is not int or retain<0:raise ValueError("min-retain-blocks missing/invalid")
        out=inspect(RPC(a.rpc),a.chain,a.initial_height,retain)
        print(json.dumps(out,indent=2))
        return 0 if out["policy"]=="PASS_NO_SDK_PRUNING" else 2
    except Exception as e:
        print(json.dumps({"policy":"HOLD","reason":str(e)}),file=sys.stderr)
        return 2
if __name__=="__main__":sys.exit(main())
