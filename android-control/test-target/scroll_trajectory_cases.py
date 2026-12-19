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
 out=adb(*a);return {k:int(v) for k,v in re.findall(r"([a-z_][a-z_0-9]*)=(-?\d+);",out)}
def launch(scene,display,generation):
 global instance
 adb("shell","am","force-stop",PKG)
 time.sleep(.3)
 cmd=["am","start","--display",str(display),"-f","0x10008000","-n",PKG+"/.ScrollTrajectoryActivity","--ei","scene",str(SCENES.index(scene)),"--ei","generation",str(generation)]
 call("shell",reference=origin,command=" ".join(cmd))
 return wait_fixture(generation)
def launch_mcp(scene,display,generation,reference):
 global instance
 adb("shell","am","force-stop",PKG)
 time.sleep(.3)
 cmd=["am","start","--display",str(display),"-f","0x10008000","-n",PKG+"/.ScrollTrajectoryActivity","--ei","scene",str(SCENES.index(scene)),"--ei","generation",str(generation)]
 mcp_call("shell",reference=reference,command=" ".join(cmd))
 return wait_fixture(generation)
def wait_fixture(generation):
 global instance
 for _ in range(30):
  time.sleep(.2);f=fact(instance,generation)
  if "instance" in f:instance=f["instance"]
  if f.get("ready")==1:
   time.sleep(.45);stable=fact(instance,generation)
   if "instance" in stable:instance=stable["instance"]
   if stable.get("ready")==1 and stable.get("idle")==1:return stable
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
 h={"Authorization":"Bearer "+TOKEN,"MCP-Protocol-Version":"2026-07-28","Mcp-Method":"tools/call","Mcp-Name":tool,"X-Mobile-Use-Result-Mode":"structured","Content-Type":"application/json","Accept":"application/json, text/event-stream"}
 body={"jsonrpc":"2.0","id":int(uuid.uuid4().int%1000000),"method":"tools/call","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}},"name":tool,"arguments":data}}
 req=urllib.request.Request("http://127.0.0.1:18883/mcp",json.dumps(body).encode(),headers=h)
 try:
  with urllib.request.urlopen(req,timeout=60) as r:
   raw=r.read().decode()
   if r.headers.get_content_type()=="text/event-stream":
    raw=next(line[5:] for line in raw.splitlines() if line.startswith("data:") and "result" in line)
   outer=json.loads(raw)
 except urllib.error.HTTPError as e:
  raw=e.read().decode()
  try: outer=json.loads(raw)
  except json.JSONDecodeError: raise RuntimeError("mcp_http",e.code)
 if outer.get("error"): raise RuntimeError("mcp",outer["error"].get("code"))
 r=outer.get("result",{})
 if r.get("isError"): return r.get("structuredContent") or {"error":{"code":"mcp_tool_error"}}
 return r.get("structuredContent",r)

def act_operation(scene,target):
 op={"type":"scroll","direction":"down","amount":"page","container":{"ref":target["ref"]}}
 if scene=="window_point":op["container"]={"x":5,"y":1005}
 elif scene=="dense_point":op["container"]={"x":target["bounds"][0]+5,"y":target["bounds"][1]+5}
 return op

def check_trace(scene,after,out):
 if out["outcome"]=="executed" and (after.get("down")!=1 or after.get("up")!=1 or after.get("move",0)<1): raise RuntimeError("gesture_trace")
 if out["outcome"]=="not_executed" and any(after.get(k,0) for k in ("down","up","move","cancel","click","mask")): raise RuntimeError("rejection_dispatched")
 if scene=="window_point" and out["outcome"]!="not_executed": raise RuntimeError("window_not_blocked")
 if scene=="drawer" and out["outcome"]!="not_executed": raise RuntimeError("drawer_not_blocked")
 if scene=="nested" and (out["outcome"]!="executed" or after.get("cross")!=1 or after.get("other",0)!=0): raise RuntimeError("nested_scope")
 if scene=="window_pass" and (out["outcome"]!="executed" or after.get("cross")!=1 or after.get("popup",0)!=0): raise RuntimeError("window_pass")
 if scene=="amount_960" and after.get("travel")!=959: raise RuntimeError("amount_960")
 if scene=="amount_961" and after.get("travel")!=960: raise RuntimeError("amount_961")
 if scene=="wheel" and after.get("travel")!=48: raise RuntimeError("wheel_travel")
 if scene=="unknown" and out["outcome"]=="executed" and out.get("warnings")!=1: raise RuntimeError("unknown_warning")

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
 global display,generation,instance
 s=mcp_call("start");morign=s["operation_id"];display=s["observation"]["screen"]["display_id"]
 try:
  f=launch_mcp(scene,display,generation,morign)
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
 s=call("start");origin=s["operation_id"];display=s["observation"]["screen"]["display_id"]
 instance=0
 generation=uuid.uuid4().int & 0x7fffffff or 1
 adb("shell","am","force-stop",PKG)
 try:
  out=[]
  for scene in SCENES:out.append(run(scene))
  call("end",reference=origin);origin=None
  for scene in ("dense_point","unknown"):out.append(run_mcp(scene))
  print(json.dumps({"pass":True,"cases":out},ensure_ascii=False))
 finally:
  if origin:call("end",reference=origin)
if __name__=="__main__":main()
