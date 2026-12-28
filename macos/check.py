"""Reject external runtime libraries and unintended bundle inputs."""
from pathlib import Path
import re
import subprocess
import sys

base = Path(sys.argv[1]).resolve()
def output(*args):
    return subprocess.check_output(args,text=True)
def require(condition, path):
    if not condition:
        raise SystemExit("Invalid Mac package entry: "+str(path))

for f in base.rglob("*"):
    require(not f.is_symlink(), f)
    require(f.name not in {".env",".claude","backups","reports","node_modules","PG_VERSION",".git"} and
            f.suffix.lower() not in {".dump",".p8",".p12",".pem",".key",".log",".mobileprovision",".map"}, f)
    if not f.is_file(): continue
    if f.parent.name in ("MacOS","Frameworks"):
        require(output("lipo","-archs",f).strip()=="arm64",f)
        version=re.search(r"minos\s+(\d+)\.(\d+)",output("xcrun","vtool","-show-build",f))
        require(version and tuple(map(int,version.groups())) <= (14,0), f)
        for line in output("otool","-L",f).splitlines()[1:]:
            lib=line.strip().split(" (compatibility")[0]
            if lib.startswith(("/usr/lib/","/System/Library/")): continue
            if re.fullmatch(r"@rpath/libswift[A-Za-z0-9_]+\.dylib", lib):
                paths = re.findall(r"\bpath (.+?) \(offset", output("otool","-l",f))
                require(paths and all(path == "/usr/lib/swift" for path in paths),f)
                continue
            resolved=(f.parent/lib.removeprefix("@loader_path/")).resolve()
            require(lib.startswith("@loader_path/") and resolved.parent==base/"Frameworks" and resolved.is_file(),lib)
    elif "Resources" in f.parts:
        require(not (f.stat().st_mode & 0o111),f)
        with f.open("rb") as stream:
            require(stream.read(4) not in [b"\xcf\xfa\xed\xfe",b"\xca\xfe\xba\xbe"], f)
print("arm64, minimum OS, dependencies and resources checked")
