"""Collect the texts from exactly the dependency trees used for the build."""
import json
import os
from pathlib import Path
import subprocess
import sys

web, pg, destination = map(Path, sys.argv[1:])
parts = ["FindASO — third-party software and data",
         "Third-party licenses remain in force. FindASO's terms do not override them.",
         "River is used unmodified. MPL-covered source is available at the versioned Go module links below.",
         "Storefront reference: https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/"]
def add(name, path):
    parts.extend([name, path.read_text()])

def collect(name, root):
    files = [f for f in root.iterdir() if f.is_file() and f.stem.lower() in
             ("licence", "license", "notice", "ofl", "copying", "copyright", "license-mit", "license-apache")]
    if not files:
        raise RuntimeError("Missing license for "+name)
    for f in sorted(files):
        add(name, f)

def go(*args):
    return subprocess.check_output(["go",*args], text=True).strip()

add("PostgreSQL 16.16", pg/"PostgreSQL.txt")
add("Unicode ICU 77.1", pg/"ICU.txt")
add("ICU dictionaries", Path("internal/search/worddata/LICENSE"))
add(go("version"), Path(go("env","GOROOT"))/"LICENSE")
modules = go("list","-deps","-f", '{{if .Module}}{{if not .Module.Main}}{{.Module.Path}} {{.Module.Version}} {{.Module.Dir}}{{end}}{{end}}',"./cmd/findaso")
for line in sorted(set(modules.splitlines())):
    if not line: continue
    name, version, root = line.split(" ",2)
    url = "https://proxy.golang.org/"+name+"/@v/"+version+".zip"
    collect(name+" "+version+"\n"+url, Path(root))
for directory,meta in sorted(json.loads((web/"package-lock.json").read_text())["packages"].items()):
    if directory and not meta.get("dev") and (web/directory).is_dir():
        collect(directory.split("node_modules/")[-1]+" "+meta["version"],web/directory)
destination.write_text("\n\n".join(parts))
