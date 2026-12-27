"""Stage built artifacts. Provision a locked Linux identity only on a live service install."""
import argparse
import os
from pathlib import Path
import platform
import pwd
import shutil
import stat
import subprocess
import tempfile

from preflight import service_account


def require(ok, message):
    if not ok:
        raise ValueError(message)


def account(name, home, check):
    try:
        pwd.getpwnam(name)
    except KeyError:
        require(not check, f"missing system account {name}")
        subprocess.run(["/usr/sbin/useradd", "--system", "--user-group", "--no-create-home",
                        "--shell", "/usr/sbin/nologin", "--home-dir", str(home), name], check=True)
    user = service_account(name)
    return user.pw_uid, user.pw_gid


def directory(root, path, check, owner=None, mode=0o755):
    """Reject redirected output paths, including earlier links beneath a staging root."""
    current = root
    for part in path.relative_to(root).parts:
        current /= part
        final = current == path and owner is not None
        try:
            info = current.lstat()
        except FileNotFoundError:
            require(not check, f"missing {current}")
            current.mkdir(mode=mode if final else 0o755)
            if final:
                os.chown(current, *owner)
            current.chmod(mode if final else 0o755)
            info = current.lstat()
        require(stat.S_ISDIR(info.st_mode), f"unsafe directory {current}")
        if final:
            require((info.st_uid, info.st_gid) == owner and stat.S_IMODE(info.st_mode) == mode,
                    f"check directory permissions on {current}")
        elif os.geteuid() == 0:
            require(info.st_uid == 0 and not info.st_mode & 0o022, f"unsafe install path {current}")


def replace(source, target, mode, check):
    if target.exists() or target.is_symlink():
        st = target.lstat()
        require(stat.S_ISREG(st.st_mode) and st.st_uid == os.geteuid() and
                not st.st_mode & 0o022 and st.st_nlink == 1, f"unsafe target {target}")
        if stat.S_IMODE(st.st_mode) == mode and target.read_bytes() == source.read_bytes():
            return
    require(not check, f"missing or changed {target}")
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(dir=target.parent, delete=False) as out:
            temporary = Path(out.name)
            with source.open("rb") as src:
                shutil.copyfileobj(src, out)
            os.fchmod(out.fileno(), mode)
            out.flush()
            os.fsync(out.fileno())
        os.replace(temporary, target)
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)
    print("Installed", target)


def main(repo, services, clients):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("role", choices=[*clients, *services])
    parser.add_argument("--destdir", type=Path, help="existing isolated staging root, no host changes")
    parser.add_argument("--prefix", type=Path, help="client tools only, default ~/.local")
    parser.add_argument("--check", action="store_true", help="verify installed files and live service prerequisites")
    args = parser.parse_args()
    try:
        install(repo, services, clients, args)
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Installation failed: {error}\n")


def install(repo, services, clients, args):
    stage = args.destdir is not None
    root = args.destdir.resolve(strict=True) if stage else Path("/")
    require(root.is_dir() and (not stage or root != Path("/")), "use an isolated staging directory")
    if stage:
        require(not args.destdir.is_symlink() and root.stat().st_uid == os.geteuid() and
                not root.stat().st_mode & 0o022, "unsafe staging directory")
    service = args.role in services
    artifacts = []
    if service:
        require(args.prefix is None, "--prefix applies only to client tools")
        require(stage or (platform.system() == "Linux" and os.geteuid() == 0),
                "service install requires root on Linux or --destdir")
        name, binary = services[args.role]
        launcher = root / "usr/local/libexec" / name
        artifacts.extend([
            (repo / "bin" / binary, root / "usr/local/bin" / name, 0o755),
            (repo / "deploy/systemd" / f"{name}.service",
             root / "etc/systemd/system" / f"{name}.service", 0o644),
            (Path(__file__).with_name("preflight.py"), launcher / "preflight.py", 0o644),
            (repo / "deploy/install" / f"{args.role}.py", launcher / "start.py", 0o644),
        ])
    else:
        prefix = args.prefix or (Path("/usr/local") if stage else Path.home() / ".local")
        require(prefix.is_absolute() and ".." not in prefix.parts, "supply an absolute prefix")
        for binary in clients[args.role]:
            artifacts.append((repo / "bin" / binary, root / prefix.relative_to("/") / "bin" / binary, 0o755))

    # Validate all sources before changing the target. Never invoke the compiler as root.
    for src, _, mode in artifacts:
        require(src.is_file() and not src.is_symlink() and src.stat().st_size > 0,
                f"missing regular file {src} (build first)")
        if mode == 0o755:
            require(os.access(src, os.X_OK), f"not executable: {src}")
            if service:
                with src.open("rb") as executable:
                    header = executable.read(20)
                require(header.startswith(b"\x7fELF\x02\x01") and
                        (stage or int.from_bytes(header[18:20], "little") ==
                         {"aarch64": 183, "x86_64": 62}.get(platform.machine())),
                        f"{src} must be built for the target Linux architecture")
    for _, target, _ in artifacts:
        directory(root, target.parent, args.check)
    if service:
        state = root / "var/lib" / name
        uid, gid = (os.geteuid(), os.getegid()) if stage else account(name, state, args.check)
        directory(root, state, args.check, (uid, gid), 0o700)
        directory(root, root / "etc" / name, args.check, (os.geteuid(), gid), 0o750)
    for src, dst, mode in artifacts:
        replace(src, dst, mode, args.check)
    if service and not stage:
        if args.check:
            subprocess.run(["/usr/sbin/runuser", "-u", name, "--", "/usr/bin/python3",
                            "-I", "-B", str(launcher / "start.py"), "--check"], check=True)
        else:
            subprocess.run(["/usr/bin/systemctl", "daemon-reload"], check=True)
            print(f"Configure /etc/{name}, run this command with --check, then enable {name}.service.")
    print("PASS", args.role, "staged files" if stage else "installation")
