"""Build portable release archives and checksums locally. Does not publish."""
import argparse
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
DIST = ROOT / "dist"


def go(*args):
    return subprocess.check_output(["go", *args], text=True, cwd=ROOT).strip()


def licenses():
    modules = go("list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}} {{.Dir}}{{end}}", ".")
    notices = ["Go standard library", (Path(go("env", "GOROOT")) / "LICENSE").read_text("utf-8")]
    for line in sorted(set(modules.splitlines())):
        if not line or line.startswith("github.com/muhlisgursoy/jankdiff "):
            continue
        name, version, folder = line.split(" ", 2)
        license_file = Path(folder) / "LICENSE"
        if not license_file.is_file():
            raise RuntimeError(f"Missing license for {name}")
        notices.extend([f"{name} {version}", license_file.read_text("utf-8")])
        if name == "golang.org/x/image":
            notices.append((Path(folder) / "font/gofont/ttfs/README").read_text("utf-8"))
    return "\n\n".join(notices)


def build(folder, system, arch, notices):
    name = "jankdiff.exe" if system == "windows" else "jankdiff"
    binary = folder / name
    subprocess.run(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                    "-o", str(binary), "."], cwd=ROOT, check=True,
                   env={**os.environ, "GOOS": system, "GOARCH": arch, "CGO_ENABLED": "0"})
    path = DIST / f"jankdiff-{system}-{arch}.zip"
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        for file, data in [(name, binary.read_bytes()), ("LICENSE", (ROOT / "LICENSE").read_bytes()),
                           ("THIRD_PARTY_NOTICES.txt", notices.encode())]:
            info = zipfile.ZipInfo(file)
            info.create_system = 3
            info.external_attr = (0o100755 if file == name else 0o100644) << 16
            z.writestr(info, data, compress_type=zipfile.ZIP_DEFLATED)
    print(path.name, flush=True)
    return path


def npm_pack(archives, notices):
    # npm pack on Windows strips the Unix execute bit from nested binaries.
    # Set modes explicitly so a cross-built package also works on Unix.
    source = ROOT / "npm"
    manifest = json.loads((source / "package.json").read_text(encoding="utf-8"))
    if f'const version = "{manifest["version"]}"' not in (ROOT / "main.go").read_text("utf-8"):
        raise RuntimeError("npm package and CLI versions differ")
    path = DIST / f'jankdiff-{manifest["version"]}.tgz'
    with path.open("wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as compressed:
        with tarfile.open(mode="w|", fileobj=compressed) as package:
            def add(name, data, mode=0o644):
                entry = tarfile.TarInfo("package/" + name)
                entry.mode, entry.size = mode, len(data)
                package.addfile(entry, io.BytesIO(data))

            for name in ("package.json", "README.md"):
                add(name, (source / name).read_bytes())
            add("cli.cjs", (source / "cli.cjs").read_bytes(), 0o755)
            add("LICENSE", (ROOT / "LICENSE").read_bytes())
            add("THIRD_PARTY_NOTICES.txt", notices.encode())
            for archive in archives:
                ext = ".exe" if "-windows-" in archive.name else ""
                with zipfile.ZipFile(archive) as z:
                    add("native/" + archive.stem + ext, z.read("jankdiff" + ext), 0o755)
    with tarfile.open(path) as package:
        for member in package.getmembers():
            if member.name.startswith("package/native/") or member.name == "package/cli.cjs":
                if member.mode & 0o111 != 0o111:
                    raise RuntimeError(f"Missing execute permission for {member.name}")
    print(path.name, flush=True)
    return path


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--npm", action="store_true", help="also pack a self-contained npm tarball")
    options = parser.parse_args()
    DIST.mkdir(exist_ok=True)
    go("mod", "download")
    notices = licenses()
    with tempfile.TemporaryDirectory() as tmp:
        paths = [build(Path(tmp), system, arch, notices)
                 for system in ("windows", "darwin", "linux") for arch in ("amd64", "arm64")]
        if options.npm:
            paths.append(npm_pack(paths, notices))
    replay = DIST / "jankdiff-demo.html"
    replay.write_bytes((ROOT / "docs/index.html").read_bytes())
    paths.append(replay)
    sums = [hashlib.sha256(p.read_bytes()).hexdigest() + "  " + p.name for p in paths]
    (DIST / "SHA256SUMS").write_bytes(("\n".join(sums) + "\n").encode())
