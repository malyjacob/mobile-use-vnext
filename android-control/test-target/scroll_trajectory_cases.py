"""Physical scroll trajectory probe. Output contains only redacted numeric fixture facts."""
import json,os,re,subprocess,sys,time,uuid,urllib.request,urllib.error
from pathlib import Path
VERSIONS=json.loads((Path(__file__).resolve().parents[2]/"release/versions.json").read_text())
SERIAL=os.environ["PROBE_SERIAL"]; TOKEN=os.environ.pop("MU_LAYERS_TEMP"); PKG="com.mobileuse.probe"
SCENES=["feed_a","feed_b","dense","dense_point","amount_960","amount_961","wheel","wheel_edge","nested","unknown","risk_swap","reselect","new_cover","drawer","window_point","window_pass"]
def adb(*a):
 return subprocess.check_output(["adb","-s",SERIAL,*a],timeout=15).decode()
def rest(tool,**data):
 h={"Authorization":"Bearer "+TOKEN,"X-Mobile-Use-Contract":str(VERSIONS["contract_version"]),"Content-Type":"application/json"}
 if tool!="status":h["X-Mobile-Use-Operation"]="Pprobe"+uuid.uuid4().hex
 req=urllib.request.Request("http://127.0.0.1:18881/api/"+tool,json.dumps(data).encode(),headers=h)
 try:
  with urllib.request.urlopen(req,timeout=60) as r:return json.load(r)
 except urllib.error.HTTPError as e:return json.load(e)
def call(tool,**data):
 r=rest(tool,**data)
 if r.get("error") and tool!="act":raise RuntimeError(tool,r["error"]["code"])
 return r
def fact(instance,generation,advance=False):
 a=["shell","am","broadcast","-a",PKG+".TRAJECTORY","-p",PKG,"--ei","instance",str(instance),"--ei","generation",str(generation)]
 if advance:a+=["--ez","advance","true"]
 out=adb(*a);return {k:int(v) for k,v in re.findall(r"([a-z_]+)=(-?\d+);",out)}
def launch(scene,display,generation):
 cmd=["shell","am","start","--display",str(display),"-f","0x10008000","-n",PKG+"/.ScrollTrajectoryActivity","--ei","scene",str(SCENES.index(scene)),"--ei","generation",str(generation)]
 call("shell",reference=origin,command=" ".join(cmd))
 for _ in range(30):
  time.sleep(.2);f=fact(instance,generation)
  if f.get("ready")==1:return f
  if f.get("ready")==-1:raise RuntimeError("fixture_geometry")
 raise RuntimeError("fixture_ready")
def walk(n):
 yield n
 for c in n.get("children",[]):yield from walk(c)
def observe():
 r=call("observe",reference=origin,full=True);o=r["observation"]
 if o.get("foreground",{}).get("package")!=PKG:raise RuntimeError("foreground")
 return o
def node(o,pred,small=False):
 xs=[n for n in walk(o["tree"]["root"]) if pred(n)]
 if not xs: raise RuntimeError("target_missing")
 key=lambda n:(n["bounds"][2]-n["bounds"][0])*(n["bounds"][3]-n["bounds"][1])
 return (min if small else max)(xs,key=key)

def choose_target(o,scene):
 return node(o,lambda n:"swipe" in n.get("actions",[]) and
   (scene not in ("wheel","wheel_edge") or n["bounds"][3]-n["bounds"][1]<100),
   scene in ("dense_point","window_point"))
def result(r):
 if "error" in r:return {"outcome":"not_executed","code":r["error"].get("code"),"reason":r["error"].get("details",{}).get("reason")}
 return {"outcome":r.get("outcome"),"warnings":len(r.get("warnings",[])),"effect":(r.get("effect")or{}).get("state")}
def mcp_call(tool,**data):
 h={"Authorization":"Bearer "+TOKEN,"Origin":"http://127.0.0.1:18883","MCP-Protocol-Version":"2026-07-28","X-Mobile-Use-Result-Mode":"structured","Content-Type":"application/json"}
 body={"jsonrpc":"2.0","id":int(uuid.uuid4().int%1000000),"method":"tools/call","params":{"name":tool,"arguments":data}}
 req=urllib.request.Request("http://127.0.0.1:18883/mcp",json.dumps(body).encode(),headers=h)
 try:
  with urllib.request.urlopen(req,timeout=60) as r: outer=json.load(r)
 except urllib.error.HTTPError as e: outer=json.load(e)
 if outer.get("error"): raise RuntimeError("mcp",outer["error"].get("code"))
 r=outer.get("result",{})
 if r.get("isError"): return r.get("structuredContent") or {"error":{"code":"mcp_tool_error"}}
 return r.get("structuredContent",r)

def act_operation(scene,target):
 op={"type":"scroll","direction":"down","amount":"page","container":{"use_ref":True,"ref":target["ref"]}}
 if scene in ("dense_point","window_point"):op["container"]={"x":target["bounds"][0]+5,"y":target["bounds"][1]+5}
 return op

def check_trace(scene,after,out):
 if out["outcome"]=="executed" and (after.get("down")!=1 or after.get("up")!=1 or after.get("move",0)<1): raise RuntimeError("gesture_trace")
 if out["outcome"]=="not_executed" and any(after.get(k,0) for k in ("down","up","move","cancel","click","mask")): raise RuntimeError("rejection_dispatched")
 if scene=="window_point" and out["outcome"]!="not_executed": raise RuntimeError("window_not_blocked")
 if scene=="drawer" and out["outcome"]!="not_executed": raise RuntimeError("drawer_not_blocked")

def package_result(scene,r,after,before_revision):
 out=result(r)
 return {"scene":scene,"result":out,"travel":after.get("travel"),"main_delta":after.get("dy0"),"child_delta":after.get("other"),"cross":after.get("cross"),"click":after.get("click"),"down":after.get("down"),"up":after.get("up"),"cancel":after.get("cancel"),"revision":after.get("revision"),"revision_changed":after.get("revision")!=before_revision}

def run(scene):
 global instance
 f=launch(scene,display,generation);o=observe()
 target=choose_target(o,scene)
 op=act_operation(scene,target); before_revision=f.get("revision",0)
 if scene in ("risk_swap","reselect","new_cover"):
  changed=fact(instance,generation,True)
  for _ in range(20):
   time.sleep(.2); changed=fact(instance,generation)
   if changed.get("ready")==1 and changed.get("revision")==1: break
  if changed.get("revision")!=1: raise RuntimeError("dynamic_fixture")
 r=call("act",reference=o["id"],operation=op)
 time.sleep(.7);after=fact(instance,generation);out=result(r);check_trace(scene,after,out)
 if scene=="reselect" and out["outcome"]!="executed": raise RuntimeError("reselect_not_executed")
 if scene in ("risk_swap","new_cover") and out["outcome"]!="not_executed": raise RuntimeError("dynamic_not_rejected")
 return package_result(scene,r,after,before_revision)

def run_mcp(scene):
 global instance
 f=launch(scene,display,generation)
 s=mcp_call("start");morign=s["operation_id"]
 try:
  if s.get("session",{}).get("mode")!="virtual": raise RuntimeError("mcp_mode")
  o=mcp_call("observe",reference=morign,full=True)["observation"]
  target=choose_target(o,scene)
  r=mcp_call("act",reference=o["id"],operation=act_operation(scene,target))
  time.sleep(.7);after=fact(instance,generation);out=result(r);check_trace(scene,after,out)
  return package_result("mcp_"+scene,r,after,f.get("revision",0))
 finally: mcp_call("end",reference=morign)
def main():
 global origin,display,generation,instance
 if adb("shell","getprop","ro.product.brand").strip()!="OnePlus":raise RuntimeError("device")
 if SERIAL+" tcp:18881 tcp:18880" not in adb("forward","--list").splitlines():raise RuntimeError("forward")
 if call("status").get("can_start") is not True:raise RuntimeError("busy")
 s=call("start");origin=s["operation_id"];display=s["observation"]["screen"]["display_id"];generation=s["observation"]["screen"].get("generation")
 try:
  out=[]
  for scene in SCENES: 
   if scene not in ("risk_swap","reselect","new_cover"):out.append(run(scene))
  for scene in ("dense_point","unknown"):out.append(run_mcp(scene))
  print(json.dumps({"pass":True,"cases":out},ensure_ascii=False))
 finally:call("end",reference=origin)
if __name__=="__main__":main()
