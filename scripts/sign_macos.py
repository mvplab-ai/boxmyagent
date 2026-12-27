#!/usr/bin/env python3
"""Optional macOS promotion. Never publishes or modifies the input release.

Use a clean checkout of --commit with the required Go toolchain on PATH and
cached modules. Supply an independently trusted release directory, an empty
private --work directory and a new --out directory. Set BOXMYAGENT_TEAM_ID,
BOXMYAGENT_SIGN_IDENTITY (Developer ID Application), BOXMYAGENT_NOTARY_PROFILE
and optionally BOXMYAGENT_KEYCHAIN. The signing command submits one archive
to Apple's notary service. Rerun with the same paths to resume polling.

Use --verify --input SIGNED_DIRECTORY with only BOXMYAGENT_TEAM_ID for a
read-only signature and online ticket check. Apple issues online tickets
for standalone executables, which cannot be stapled.
https://developer.apple.com/documentation/security/customizing-the-notarization-workflow
"""

import argparse
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import zipfile
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import release

ARCHES = {"arm64": ("arm64", 183), "amd64": ("x86_64", 62)}
MAC = {arch: f"boxmyagent-install-darwin-{arch}" for arch in ARCHES}
LINUX = {arch: f"boxmyagent-install-linux-{arch}" for arch in ARCHES}
REQUIRED = {"install.sh", *LINUX.values()}
ALLOWED = REQUIRED | {"boxmyagent-docs.zip", *MAC.values()}
CODESIGN = "/usr/bin/codesign"


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()


def verified_files(folder):
    manifest = folder / "SHA256SUMS"
    require(not manifest.is_symlink(), "Expected a local checksum list")
    files = {}
    for line in manifest.read_text().splitlines():
        checksum, name = line.split()
        require(name in ALLOWED and name not in files, "Unexpected or duplicate release asset")
        path = folder / name
        require(not path.is_symlink() and path.is_file() and digest(path) == checksum, f"Check {name}")
        files[name] = path
    require(REQUIRED <= files.keys(), "Missing Linux installers or download helper")
    return files


def apple(*args):
    result = subprocess.run(args, capture_output=True, text=True, check=False, env=dict(os.environ, LC_ALL="C"))
    if result.returncode:
        raise RuntimeError(f"{Path(args[0]).name} {args[1]} failed with exit {result.returncode}")
    return result.stdout if args[0] != CODESIGN else result.stdout + result.stderr


def verify_binary(path, program, arch, team, ticket):
    require(apple("/usr/bin/lipo", "-archs", path).strip() == ARCHES[arch][0], f"Wrong CPU for {path.name}")
    apple(CODESIGN, "--verify", "--strict", *(["--check-notarization"] if ticket else []), path)
    details = apple(CODESIGN, "--display", "--verbose=4", path)
    lines = details.splitlines()
    require(f"TeamIdentifier={team}" in lines and f"Identifier=com.boxmyagent.{program}" in lines
            and "Authority=Developer ID Application:" in details and "Timestamp=" in details
            and "(runtime)" in details, f"Expected timestamped Developer ID and hardened runtime on {path.name}")
    cdhash = re.search(r"(?m)^CDHash=([0-9a-f]{40})$", details)
    if not cdhash:
        raise ValueError(f"Missing code identity for {path.name}")
    return cdhash[1]


def verify_kits(files, team, *, ticket=True, submission=None):
    hashes = set()
    with tempfile.TemporaryDirectory() as scratch:
        for arch, installer in MAC.items():
            require(installer in files, f"Missing {installer}")
            path = files[installer]
            nested = release.embedded(path, ["bin/linux/boxmyagentd", *("bin/" + tool for tool in release.TOOLS)])
            controller = release.embedded(files[LINUX[arch]], ["bin/boxmyagentd"])["bin/boxmyagentd"]
            require(nested["bin/linux/boxmyagentd"] == controller, "Embedded Linux controller differs")
            hashes.add(verify_binary(path, "boxmyagent-install", arch, team, ticket))
            for tool in release.TOOLS:
                body = nested["bin/" + tool]
                if submission:
                    require(submission.read(f"{arch}/{tool}") == body, "Embedded tool differs from submission")
                child = Path(scratch) / f"{arch}-{tool}"
                child.write_bytes(body)
                child.chmod(0o755)
                hashes.add(verify_binary(child, tool, arch, team, ticket))
    require(len(hashes) == 6, "Expected six distinct signed executables")
    return hashes


def prepare(files, archive, version, commit, keychain):
    identity = os.environ["BOXMYAGENT_SIGN_IDENTITY"]
    require(identity and identity != "-", "Developer ID Application identity required")
    require(f"tag={version}" in files["install.sh"].read_text().splitlines(), "Release version mismatch")

    def sign(path, program):
        apple(CODESIGN, "--force", "--sign", identity, *keychain, "--timestamp", "--options", "runtime",
              "--identifier", f"com.boxmyagent.{program}", path)

    with tempfile.TemporaryDirectory(dir=archive.parent) as raw:
        root = Path(raw)
        source = root / "src"
        require(release.checkout(source) == commit, "Release commit differs from checkout")
        staged = root / "submission.zip"
        with zipfile.ZipFile(staged, "x", zipfile.ZIP_DEFLATED) as package:
            for arch, name in LINUX.items():
                folder = root / arch
                folder.mkdir()
                server = folder / "boxmyagentd"
                body = release.embedded(files[name], ["bin/boxmyagentd"])["bin/boxmyagentd"]
                require(body.startswith(b"\x7fELF\x02\x01") and int.from_bytes(body[18:20], "little") == ARCHES[arch][1]
                        and version.encode() in body and commit.encode() in body, f"Wrong controller in {name}")
                server.write_bytes(body)
                kit = release.build_kit(source, folder, "darwin", arch, server, version, commit, sign)
                for exe in (kit, *(folder / t for t in release.TOOLS)):
                    package.write(exe, f"{arch}/{exe.name}")
        staged.rename(archive)


def notarize(archive, hashes, keychain):
    auth = ["--keychain-profile", os.environ["BOXMYAGENT_NOTARY_PROFILE"], *keychain]
    tool = ["/usr/bin/xcrun", "notarytool"]
    receipt = archive.parent / "submission-id"
    if not receipt.exists():
        # Reserve before submission. If the connection drops before the ID
        # arrives, reconcile Apple's history rather than silently uploading twice.
        with receipt.open("x") as out:
            result = json.loads(apple(*tool, "submit", archive, *auth, "--no-wait", "--output-format", "json"))
            out.write(result["id"] + "\n")
    job = receipt.read_text().strip()
    require(re.fullmatch(r"[a-fA-F0-9-]{36}", job),
            "Submission ID unavailable. Check notarytool history before retrying")
    status = json.loads(apple(*tool, "wait", job, *auth, "--timeout", "20m", "--output-format", "json"))
    require(status["status"] == "Accepted", f"Apple did not accept submission {job}")
    report = json.loads(apple(*tool, "log", job, *auth))
    require(report["status"] == "Accepted" and report["sha256"].lower() == digest(archive)
            and hashes <= {item["cdhash"].lower() for item in report["ticketContents"]},
            "Apple ticket does not cover this archive and all six executables")


def promote(args, team):
    files = verified_files(args.input)
    if args.verify:
        verify_kits(files, team)
        return
    work, out = args.work, args.out
    roots = [path.resolve() for path in (args.input, work, out)]
    require(len(set(roots)) == 3 and not any(a in b.parents for a in roots for b in roots),
            "Keep the input, private workspace and release output separate")
    work.mkdir(mode=0o700, parents=True, exist_ok=True)
    require(not work.is_symlink() and work.stat().st_uid == os.geteuid() and work.stat().st_mode & 0o077 == 0,
            "Choose a private workspace with mode 0700")
    archive = work / "submission.zip"
    keychain = ["--keychain", os.environ["BOXMYAGENT_KEYCHAIN"]] if os.getenv("BOXMYAGENT_KEYCHAIN") else []
    request = {"version": args.version, "commit": args.commit, "team": team,
               "inputs": digest(args.input / "SHA256SUMS")}
    state = work / "release.json"
    if not state.exists():
        require(not any(work.iterdir()) and not out.exists(), "Use fresh --work and --out paths")
        prepare(files, archive, args.version, args.commit, keychain)
        state.write_text(json.dumps(dict(request, archive=digest(archive))))
    require(json.loads(state.read_text()) == dict(request, archive=digest(archive)), "Resume inputs changed")
    out.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=out.parent) as raw:
        candidate = Path(raw) / "release"
        candidate.mkdir(mode=0o700)
        for name, path in files.items():
            if name not in MAC.values():
                shutil.copy(path, candidate / name)
        with zipfile.ZipFile(archive) as package:
            expected = {f"{arch}/{name}" for arch in ARCHES for name in (MAC[arch], *release.TOOLS)}
            require(sorted(package.namelist()) == sorted(expected), "Unexpected notarization archive contents")
            for arch, name in MAC.items():
                binary = candidate / name
                binary.write_bytes(package.read(f"{arch}/{name}"))
                binary.chmod(0o755)
            signed = {path.name: path for path in candidate.iterdir()}
            hashes = verify_kits(signed, team, ticket=False, submission=package)
        if not out.exists():
            notarize(archive, hashes, keychain)
        verify_kits(signed, team)
        manifest = release.checksums(candidate.iterdir())
        if out.exists():
            require(release.checksums(verified_files(out).values()) == manifest, "Existing output differs")
            return
        (candidate / "SHA256SUMS").write_text(manifest)
        candidate.rename(out)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", required=True, type=Path)
    parser.add_argument("--verify", action="store_true", help="check signed output without a signing identity")
    parser.add_argument("--work", type=Path)
    parser.add_argument("--out", type=Path)
    parser.add_argument("--version")
    parser.add_argument("--commit")
    args = parser.parse_args()
    if sys.platform != "darwin":
        parser.error("run this optional step on macOS")
    team = os.getenv("BOXMYAGENT_TEAM_ID", "")
    if not re.fullmatch("[A-Z0-9]{10}", team):
        parser.error("set BOXMYAGENT_TEAM_ID to the signing team")
    if not args.verify and not (args.work and args.out and re.fullmatch(r"v\d+\.\d+\.\d+(-[a-z0-9.-]+)?", args.version or "")
                                and re.fullmatch("[0-9a-f]{40}", args.commit or "")):
        parser.error("signing requires --work, --out, --version and a full --commit")
    try:
        promote(args, team)
    except (OSError, ValueError, RuntimeError, KeyError, subprocess.CalledProcessError, zipfile.BadZipFile) as exc:
        parser.error(str(exc))
    print("Verified both macOS installers and all four embedded client tools.")


if __name__ == "__main__":
    main()
