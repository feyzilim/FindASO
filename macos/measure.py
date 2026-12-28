"""Isolated 15-minute comparison. Does not activate the Finder or use a saved account."""
import base64
import json
import os
from pathlib import Path
import secrets
import select
import statistics
import subprocess as sp
import tempfile
import time
import urllib.request
import sys

def read(process):
    if not select.select([process.stdout],[],[],100)[0]:
        raise RuntimeError("No readiness response")
    data=process.stdout.readline()
    if not data:
        raise RuntimeError("Failed readiness")
    return data.decode().strip()

def disk(path):
    return int(sp.check_output(["du","-sk",path]).split()[0])

def snapshot(roots):
    # Never collect process arguments, environment, names or usernames.
    tree = [line.split() for line in sp.check_output(["ps","-axo","pid=,ppid=,rss=,%cpu="],text=True).splitlines()]
    descendants=set(roots)
    while True:
        old=len(descendants)
        descendants.update(int(pid) for pid,parent,_,_ in tree if int(parent) in descendants)
        if len(descendants)==old: break
    rows=[(int(mem),float(cpu)) for pid,_,mem,cpu in tree if int(pid) in descendants]
    return sum(m for m,_ in rows)/1024,sum(c for _,c in rows)

def run(directory):
    path=Path(directory)
    main=path/"main.swift"
    main.write_bytes(Path("macos/bench.swift.in").read_bytes())
    ui=path/"PanelTest"
    sp.run(["xcrun","swiftc","-swift-version","5","-target","arm64-apple-macos14.0","-O","macos/Panel.swift",main,"-o",ui],check=True)
    env={"PATH":"/usr/bin:/bin","LANG":"C"}
    instances=[]
    processes=[]
    opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        for mode in ["attached","hidden"]:
            home=path/mode
            home.mkdir()
            opts=dict(stdin=sp.PIPE,stdout=sp.PIPE,bufsize=0)
            db=sp.Popen([Path(sys.argv[1]).resolve()/"Contents/MacOS/findaso-core","desktop"],env=dict(env,HOME=str(home)),**opts)
            processes.append(db)
            if read(db)!="NEW": raise RuntimeError("Expected empty database")
            db.stdin.write((secrets.token_hex(64)+"\n").encode())
            for step in ["DATABASE","VERIFY","PANEL"]:
                if read(db)!=step: raise RuntimeError(step)
            ready,pid,port,key=read(db).split()
            if ready!="READY" or int(pid)!=db.pid: raise RuntimeError("identity")
            view=sp.Popen([ui,port,mode],**opts)
            processes.append(view)
            view.stdin.write((key+"\n").encode())
            if read(view)!="ready":raise RuntimeError("React")
            req=urllib.request.Request("http://127.0.0.1:"+port+"/api/v1/status")
            req.add_header("Authorization","Basic "+base64.b64encode(("findaso:"+key).encode()).decode())
            instances.append((home,(db.pid,view.pid),req,disk(home),[]))
        start=time.monotonic()
        for i in range(61):
            time.sleep(max(0,start+15*i-time.monotonic()))
            for home,roots,req,baseline,samples in instances:
                rss,cpu=snapshot(roots)
                then=time.monotonic()
                with opener.open(req,timeout=5) as response:
                    if not json.load(response)["workers"]["ready"]:raise RuntimeError("workers offline")
                samples.append((rss,cpu,(time.monotonic()-then)*1000))
            if i%10==0: print("elapsed seconds",round(time.monotonic()-start),flush=True)
        for home,roots,req,baseline,samples in instances:
            mem,cpu,ms=zip(*samples)
            print(home.name,json.dumps(dict(samples=len(samples),mean_rss_MiB=round(statistics.mean(mem),1),mean_cpu=round(statistics.mean(cpu),2),p95_status_ms=round(sorted(ms)[57],1),disk_change_KiB=disk(home)-baseline)))
    finally:
        for proc in reversed(processes):
            proc.stdin.close()
            proc.wait(100)

with tempfile.TemporaryDirectory() as root:
    run(root)
