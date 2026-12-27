#!/usr/bin/env python3
"""Build native installers from a clean commit on a Linux release builder. Never publish."""
import argparse
import hashlib
import io
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
COMMON = (
    "LICENSE", "THIRD_PARTY_NOTICES.md", "docs/install.md",
    "examples/first-run/README.md", "examples/first-run/.boxmyagentignore",
    "examples/first-run/run_tests.py", "examples/first-run/tests/test_total.py",
    "scripts/try-demo.py", "scripts/local.py", "sdk/python/boxmyagent.py",
    "sdk/python/boxmyagent_rl.py", "sdk/typescript/boxmyagent.ts",
)
SERVICE = (
    "scripts/install.py", "deploy/install/installation.py", "deploy/install/preflight.py",
    "deploy/install/server.py", "deploy/systemd/boxmyagentd.service",
)
TOOLS = ("boxmyagent", "boxmyagent-mcp")


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT)


def checkout(source):
    if git("status", "--porcelain", "--untracked-files=no").strip():
        raise ValueError("commit tracked changes before packaging")
    commit = git("rev-parse", "--verify", "HEAD").decode().strip()
    paths = ("go.mod", "go.sum", "cmd", "internal", "scripts/install.sh", *COMMON, *SERVICE, "scripts/release.py")
    content = git("archive", "--format=tar", commit, "--", *paths)
    with tarfile.open(fileobj=io.BytesIO(content)) as archive:
        for member in archive:
            if not member.isfile() and not member.isdir():
                raise ValueError(f"unexpected source member {member.name}")
        archive.extractall(source, filter="data")
    return commit


def build(source, target, arch, program, out, version, commit, cc=None):
    flags = f"-s -w -buildid= -X boxmyagent/internal/buildinfo.Version={version} "
    flags += f"-X boxmyagent/internal/buildinfo.Commit={commit}"
    env = dict(os.environ, GOOS=target, GOARCH=arch, CGO_ENABLED="1" if cc else "0",
               GOFLAGS="", GOWORK="off", GOPROXY="off", GOENV="off", GOTOOLCHAIN="local")
    args = ["go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly"]
    if cc:
        env["CC"] = cc
        args.append("-tags=netgo,osusergo,sqlite_omit_load_extension")
        flags += " -linkmode external -extldflags=-Wl,--build-id=none"
    subprocess.run([*args, "-ldflags", flags, "-o", out, "./cmd/" + program],
                   env=env, cwd=source, check=True)


def bundle(assets, files):
    # Fixed order and timestamps, no source tree, local configuration or previous bin directory.
    with zipfile.ZipFile(assets / "files.zip", "x") as z:
        for name, path in sorted(files.items()):
            if not path.is_file() or path.is_symlink():
                raise ValueError(f"missing release input {name}")
            z.writestr(zipfile.ZipInfo(name), path.read_bytes(), zipfile.ZIP_DEFLATED, compresslevel=6)


def package(source, work, out, arch, cc, version, commit):
    assets = source / "cmd/boxmyagent-install/assets"
    server = work / "boxmyagentd"
    build(source, "linux", arch, "boxmyagentd", server, version, commit, cc)
    dynamic = subprocess.check_output(["readelf", "-d", server], text=True)
    if re.findall(r"\(NEEDED\).*\[(.*?)\]", dynamic) != ["libc.so.6"]:
        raise ValueError("expected a Linux controller linked only to the system C library")
    symbols = subprocess.check_output(["readelf", "--version-info", server], text=True)
    glibc = max(tuple(map(int, v.split("."))) for v in re.findall(r"GLIBC_([0-9.]+)", symbols))
    print(f"Linux {arch} controller requires glibc {'.'.join(map(str, glibc))}", flush=True)
    for target in ("linux", "darwin"):
        files = {p: source / p for p in COMMON}
        files["README.txt"] = assets / "README.txt"
        if target == "linux":
            files.update({p: source / p for p in SERVICE})
            files["bin/boxmyagentd"] = server
        else:
            files["bin/linux/boxmyagentd"] = server
        for tool in TOOLS:
            build(source, target, arch, tool, work / tool, version, commit)
            files["bin/" + tool] = work / tool
        bundle(assets, files)
        name = f"boxmyagent-install-{target}-{arch}"
        build(source, target, arch, "boxmyagent-install", work / name, version, commit)
        (assets / "files.zip").unlink()
        with (out / name).open("xb") as dst:
            dst.write((work / name).read_bytes())
        (out / name).chmod(0o755)
        print(name, flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True)
    parser.add_argument("--out", type=Path, required=True, help="new output directory")
    parser.add_argument("--amd64-cc", default="x86_64-linux-gnu-gcc")
    parser.add_argument("--arm64-cc", default="aarch64-linux-gnu-gcc")
    args = parser.parse_args()
    if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9.-]+)?", args.version):
        parser.error("expected vMAJOR.MINOR.PATCH with optional prerelease")
    out = args.out.resolve()
    with tempfile.TemporaryDirectory(prefix="boxmyagent-build-") as tmp:
        work = Path(tmp)
        source = work / "src"
        commit = checkout(source)
        print("Source", commit, flush=True)
        subprocess.run(["go", "mod", "verify"], cwd=source, check=True,
                       env=dict(os.environ, GOWORK="off", GOPROXY="off", GOENV="off"))
        out.mkdir(parents=True, exist_ok=False)
        helper = (source / "scripts/install.sh").read_text()
        helper, n = re.subn(r"(?m)^tag=v[0-9a-z.-]+$", f"tag={args.version}", helper)
        if n != 1:
            raise ValueError("expected installer version assignment")
        (out / "install.sh").write_text(helper)
        for arch, cc in (("arm64", args.arm64_cc), ("amd64", args.amd64_cc)):
            package(source, work, out, arch, cc, args.version, commit)
        lines = [f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}\n"
                 for p in sorted(out.iterdir())]
        (out / "SHA256SUMS").write_text("".join(lines))


if __name__ == "__main__":
    main()
