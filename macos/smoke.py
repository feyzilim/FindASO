"""Exercise a relocated, signed application on a new, disposable profile."""
import base64
import json
import os
from pathlib import Path
import secrets
import select
import subprocess
import sys
import tempfile
import time
import urllib.request
import urllib.error

bundle = Path(sys.argv[1]).resolve()
exe = bundle/"Contents/MacOS/findaso-core"
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def check(condition, label):
    if not condition:
        raise RuntimeError(label)

def read(p, timeout=90):
    check(select.select([p.stdout],[],[],timeout)[0],"startup timed out")
    line=p.stdout.readline()
    check(line,"unexpected process exit")
    return line.decode().strip()

def client(env):
    p=subprocess.Popen([exe,"desktop-mcp"],env=env,stdin=subprocess.PIPE,stdout=subprocess.PIPE,bufsize=0)
    def send(msg):
        p.stdin.write((json.dumps(dict(jsonrpc="2.0",**msg))+"\n").encode())
    send(dict(id=1,method="initialize",params={"protocolVersion":"2025-06-18","clientInfo":{"name":"local-test","version":"1"},"capabilities":{}}))
    check("result" in json.loads(read(p)),"MCP initialize")
    send(dict(method="notifications/initialized"))
    send(dict(id=2,method="tools/list"))
    tools=json.loads(read(p))["result"]["tools"]
    check(any(t["name"]=="keyword_current" for t in tools),"MCP tools")
    send(dict(id=3,method="tools/call",params={"name":"system_status","arguments":{}}))
    result=json.loads(read(p))["result"]
    check(not result.get("isError") and "workers" in str(result),"MCP health")
    return p

with tempfile.TemporaryDirectory(prefix="FindASO QA ") as home:
    env={"PATH":"/usr/bin:/bin","HOME":home,"PGHOST":"/invalid","PGUSER":"invalid","FINDASO_HTTP_ADDR":"0.0.0.0:8080"}
    keys=secrets.token_hex(64)
    previous=None
    for index,expected in enumerate(("NEW","EXISTING","EXISTING")):
        started=time.monotonic()
        p=subprocess.Popen([exe,"desktop"],env=env,stdin=subprocess.PIPE,stdout=subprocess.PIPE,bufsize=0)
        sessions=[]
        try:
            check(read(p)==expected,"profile state")
            p.stdin.write((keys+"\n").encode())
            for stage in ("DATABASE","VERIFY","PANEL"):
                check(read(p)==stage,stage)
            ready,pid,port,token=read(p).split()
            check(ready=="READY" and int(pid)==p.pid and token!=previous,"process identity")
            print("Ready",index+1,round(time.monotonic()-started,2),"seconds",flush=True)
            endpoint="http://127.0.0.1:"+port
            def get(path,value):
                req=urllib.request.Request(endpoint+path)
                if value:
                    req.add_header("Authorization","Basic "+base64.b64encode(("findaso:"+value).encode()).decode())
                try:
                    return opener.open(req,timeout=5)
                except urllib.error.HTTPError as error:
                    return error
            for path in ("/","/api/v1/status"):
                check(get(path,previous).code==401,"anonymous/stale credential")
                check(get(path,token).code==200,"authorized UI")
            check(json.load(get("/api/v1/status",token))["workers"]["ready"],"worker health")
            previous=token
            attempt=subprocess.run([exe,"desktop"],env=env,input=b"",capture_output=True,timeout=5)
            check(attempt.returncode!=0 and not attempt.stdout,"second instance")
            for _ in range(2):
                sessions.append(client(env))
            p.stdin.write(b"wake\n")
        finally:
            if index==1:
                p.kill()
                p.wait(10)
                for _ in range(200):
                    if not list(Path(home).rglob("postmaster.pid")): break
                    time.sleep(0.1)
            p.stdin.close()
            if index!=1: check(p.wait(120)==0,"graceful shutdown")
            for session in sessions:
                session.wait(10)
        check(not list(Path(home).rglob("postmaster.pid")),"orphan postgres")
        check(len(list(Path(home).rglob("*.dump")))==1,"backup frequency")
        if index == 0:
            # Exercise the upgrade path using only this disposable profile.
            support = Path(home)/"Library"/"Application Support"
            profile, = support.glob("FindASO*")
            profile.rename(support/profile.name.replace("FindASO", "OpenASO", 1))
    check(subprocess.run([exe,"desktop-mcp"],env=env,input=b"",capture_output=True,timeout=5).returncode!=0,"MCP started database")
print("Fresh and legacy profile, two MCP clients, auth, lock, wake and shutdown passed",flush=True)
subprocess.run([exe.parent/"FindASO","--smoke"],timeout=240,check=True)
print("Offscreen WKWebView verified React and workers")
