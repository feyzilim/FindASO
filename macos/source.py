"""Digest the same source set and relative paths as the Docker build."""
import hashlib
from pathlib import Path

files = [Path("go.mod"),Path("go.sum")]
for directory in ["cmd","internal","migrations","web"]:
    files.extend(p for p in Path(directory).rglob("*") if not set(p.parts).intersection(
        {"node_modules","test-results","dist"}) and p.is_file())
digest=hashlib.sha256()
for file in sorted(files,key=lambda p:bytes(p)):
    if file.is_symlink() or file.name.startswith(".env") or file.name==".DS_Store":
        raise RuntimeError("Unexpected input: "+str(file))
    digest.update((hashlib.sha256(file.read_bytes()).hexdigest()+"  "+str(file)+"\n").encode())
print(digest.hexdigest())
