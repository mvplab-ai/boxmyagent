"""Smoke-test four builder outputs, then stage a Linux-only release in a new directory."""
import argparse
import json
import os
from pathlib import Path
import platform
import re
import shutil
import sqlite3
import struct
import subprocess
import sys
import tempfile
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import release

ROOT = release.ROOT
INSTALLER = "boxmyagent-install"
ARCHES = {"amd64": ("x86_64", 0x01000007), "arm64": ("aarch64", 0x0100000C)}
TOOLS = release.TOOLS
LINUX = [f"{INSTALLER}-linux-{arch}" for arch in ARCHES]
MAC = [f"{INSTALLER}-darwin-{arch}" for arch in ARCHES]
DOCS = "boxmyagent-docs.zip"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def manifest(directory, names):
    paths = [directory / name for name in names]
    for path in paths:
        require(path.is_file() and not path.is_symlink(), f"missing or unsafe asset {path.name}")
    return release.checksums(paths).encode("ascii")


def archive_docs(source, archive):
    for name in ("index.html", "docs/index.html", "openapi.json", "docs.json"):
        require((source / name).is_file(), f"missing documentation {name}")
    with zipfile.ZipFile(archive, "x") as z:
        for path in sorted(source.rglob("*")):
            require(not path.is_symlink(), "unexpected link in documentation")
            if path.is_file():
                name = path.relative_to(source).as_posix()
                z.writestr(zipfile.ZipInfo(name), path.read_bytes(), zipfile.ZIP_DEFLATED)
    with zipfile.ZipFile(archive) as z:
        require(z.testzip() is None, "damaged documentation archive")


def mac_kit(installer, arch, controller):
    header = struct.pack("<4I", 0xFEEDFACF, ARCHES[arch][1], 3 if arch == "amd64" else 0, 2)
    with installer.open("rb") as stream:
        require(stream.read(len(header)) == header, "wrong macOS installer architecture")
    tools = ["bin/" + name for name in TOOLS]
    kit = release.embedded(installer, [*tools, "bin/linux/boxmyagentd"])
    for name in tools:
        require(kit[name].startswith(header), f"wrong architecture for {name}")
    require(kit["bin/linux/boxmyagentd"] == controller, "Linux controller mismatch")


def smoke(source, arch, version, commit, work, sysroot):
    machine, _ = ARCHES[arch]
    runner = []
    if machine != platform.machine():
        emulator = shutil.which("qemu-" + machine) or shutil.which("qemu-" + machine + "-static")
        require(emulator and sysroot.is_dir(), f"missing emulator or sysroot for {machine}")
        runner = [emulator, "-L", sysroot]
    env = dict(HOME=str(work), PATH="/usr/bin:/bin", TMPDIR=str(work), GOMAXPROCS="2")

    def run(*cmd):
        # Only the CGO controller needs the cross sysroot. Applying -L to the
        # static installer would redirect os.OpenRoot("/") into the sysroot.
        launch = runner if cmd[0].name == "boxmyagentd" else runner[:1]
        return subprocess.check_output([*launch, *cmd], env=env, cwd=work,
                                       stdin=subprocess.DEVNULL, timeout=90)

    def version_of(program, name):
        identity = json.loads(run(program, "--version", "--json"))
        require(identity == dict(name=name, version=version, platform=f"linux/{arch}", commit=commit),
                f"incorrect identity for {name}")

    installer = source / f"{INSTALLER}-linux-{arch}"
    version_of(installer, INSTALLER)
    prefix = work / "client"
    run(installer, "--prefix", prefix)
    run(installer, "--prefix", prefix, "--check")
    kit = work / "kit"
    run(installer, "--unpack", kit)
    for tool in TOOLS:
        executable = prefix / "bin" / tool
        require(executable.read_bytes() == (kit / "bin" / tool).read_bytes(), "client mismatch")
        version_of(executable, tool)
    controller = kit / "bin/boxmyagentd"
    version_of(controller, "boxmyagentd")
    options = ["--master-key", work / "master", "--data", work / "data"]
    run(controller, "init", *options, "--project", "sample")
    run(controller, "backup", *options, "--backup", work / "copy")
    run(controller, "restore", "--master-key", work / "master", "--data", work / "restored",
        "--backup", work / "copy")
    db = sqlite3.connect((work / "restored/controller.sqlite").as_uri() + "?mode=ro", uri=True)
    try:
        require(db.execute("PRAGMA integrity_check").fetchall() == [("ok",)], "invalid SQLite data")
        require(db.execute("SELECT id FROM projects").fetchall() == [("sample",)], "restore failed")
    finally:
        db.close()
    print(f"PASS Linux {arch} installer, CLI, MCP, controller and SQLite restore", flush=True)
    mac_kit(source / f"{INSTALLER}-darwin-{arch}", arch, controller.read_bytes())
    print(f"PASS Darwin {arch} Mach-O headers, ZIP and matching Linux controller", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", required=True)
    parser.add_argument("--commit", required=True)
    parser.add_argument("--input", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--sysroot", type=Path, default=Path("/usr/aarch64-linux-gnu"))
    args = parser.parse_args()
    require(platform.system() == "Linux" and os.geteuid() != 0, "use an unprivileged Linux builder")
    require(re.fullmatch(r"v\d+\.\d+\.\d+(?:-[a-z0-9]+(?:[.-][a-z0-9]+)*)?", args.version)
            and re.fullmatch(r"[0-9a-f]{40}", args.commit), "invalid release identity")
    source = args.input.resolve()
    require(manifest(source, [*LINUX, *MAC, "install.sh"]) == (source / "SHA256SUMS").read_bytes(),
            "candidate checksum mismatch")
    helper = (source / "install.sh").read_text()
    require(re.findall(r"^tag=(.*)$", helper, re.M) == [args.version], "incorrect helper tag")
    for arch in ARCHES:
        with tempfile.TemporaryDirectory() as tmp:
            smoke(source, arch, args.version, args.commit, Path(tmp), args.sysroot)

    args.output.mkdir(exist_ok=False)
    for name in [*LINUX, "install.sh"]:
        shutil.copy(source / name, args.output / name)
    archive_docs(ROOT / "bin/docs", args.output / DOCS)
    sums = manifest(args.output, [DOCS, *LINUX, "install.sh"])
    (args.output / "SHA256SUMS").write_bytes(sums)
    print("PASS Linux assets, helper, offline docs and checksums staged")


if __name__ == "__main__":
    main()
