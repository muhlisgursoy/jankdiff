"""Build portable release archives and checksums locally. Does not publish."""
import hashlib
import os
from pathlib import Path
import subprocess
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


if __name__ == "__main__":
    DIST.mkdir(exist_ok=True)
    go("mod", "download")
    notices = licenses()
    with tempfile.TemporaryDirectory() as tmp:
        paths = [build(Path(tmp), system, arch, notices)
                 for system in ("windows", "darwin", "linux") for arch in ("amd64", "arm64")]
    replay = DIST / "jankdiff-demo.html"
    replay.write_bytes((ROOT / "docs/index.html").read_bytes())
    paths.append(replay)
    sums = [hashlib.sha256(p.read_bytes()).hexdigest() + "  " + p.name for p in paths]
    (DIST / "SHA256SUMS").write_bytes(("\n".join(sums) + "\n").encode())
