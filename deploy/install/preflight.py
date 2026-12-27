"""Common checks run under the actual service identity, including on every reboot."""
import grp
import http.client
import json
import os
from pathlib import Path
import pwd
import re
import socket
import ssl
import stat
import subprocess
import sys


def require(ok, why):
    if not ok:
        raise ValueError(why)


def service_account(name):
    user = pwd.getpwnam(name)
    group = grp.getgrnam(name)
    require(user.pw_uid > 0 and user.pw_gid == group.gr_gid > 0 and
            user.pw_dir == "/var/lib/" + name and user.pw_shell == "/usr/sbin/nologin" and
            not set(group.gr_mem).difference({name}), f"unsafe existing {name} account or group")
    # gr_mem omits other users who have the service group as their primary GID.
    require(all(p.pw_name == name or (p.pw_uid != user.pw_uid and p.pw_gid != user.pw_gid)
                for p in pwd.getpwall()), f"shared UID or primary group for {name}")
    return user


def check_groups(user, extra_groups):
    gids = set(os.getgroups()).union(os.getgrouplist(user.pw_name, user.pw_gid))
    require(all(g != 0 and grp.getgrgid(g).gr_name in extra_groups
                for g in gids.difference({user.pw_gid})), "unexpected supplementary service groups")


def protected(path, private=False):
    st = path.lstat()
    modes = (0o400, 0o600) if private else (0o400, 0o600, 0o440, 0o640)
    require(stat.S_ISREG(st.st_mode) and st.st_nlink == 1 and st.st_size > 0 and
            st.st_uid in {0, os.geteuid()} and stat.S_IMODE(st.st_mode) in modes
            and (not st.st_mode & 0o040 or st.st_gid == os.getegid())
            and os.access(path, os.R_OK), f"missing or unsafe file {path}")
    return str(path)


def config(path):
    def unique(pairs):
        result = dict(pairs)
        require(len(result) == len(pairs), f"duplicate fields in {path}")
        return result
    protected(path)
    return json.loads(path.read_text(), object_pairs_hook=unique)


def pair(etc, stem, purpose="sslserver", ca=None):
    cert, key = protected(etc / (stem + ".pem")), protected(etc / (stem + ".key"))
    ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER).load_cert_chain(cert, key, password=b"")
    if ca:
        trust = ["-trusted", str(ca)]
    else:
        issuer = etc / "tls-ca.pem"
        if issuer.exists() or issuer.is_symlink():
            trust = ["-trusted", protected(issuer), "-untrusted", cert]
        else:
            # Existing installations can pin the exact leaf at the client.
            trust = ["-partial_chain", "-trusted", cert]
        trust.extend(["-verify_ip", "127.0.0.1"])
    subprocess.run(["openssl", "verify", "-purpose", purpose, *trust, cert], check=True,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=10)
    return ["--tls-cert", cert, "--tls-key", key]


def engine(image):
    require(isinstance(image, str) and re.fullmatch("sha256:[a-f0-9]{64}", image), "pin a local image ID")
    def read(route):
        with socket.socket(socket.AF_UNIX) as sock:
            sock.settimeout(8)
            sock.connect("/var/run/docker.sock")
            conn = http.client.HTTPConnection("localhost")
            conn.sock = sock
            conn.request("GET", "/v1.48/" + route)
            response = conn.getresponse()
            require(response.status == 200, "check Docker and the reviewed local image")
            return json.loads(response.read(4 << 20))
    info = read("info")
    require(info.get("OSType") == "linux" and "runsc" in info.get("Runtimes", {}) and
            all(info.get(k) for k in ("MemoryLimit", "PidsLimit", "CpuCfsQuota")), "runsc or limits unavailable")
    require(read("images/" + image + "/json").get("Id") == image, "Docker returned a different image")


def volume(directory, state, low_mb, high_mb):
    st = directory.lstat()
    require(stat.S_ISDIR(st.st_mode) and st.st_uid == os.geteuid() and not st.st_mode & 0o077 and
            directory.resolve() == directory and os.access(directory, os.W_OK) and
            st.st_dev != state.stat().st_dev, f"separate private workspace filesystem required at {directory}")
    fs = os.statvfs(directory)
    require(low_mb << 20 <= fs.f_blocks * fs.f_frsize <= high_mb << 20, "unexpected workspace disk size")
    return st.st_dev


def launch(name, configure, extra_groups=()):
    try:
        require(sys.argv[1:] in ([], ["--check"]), "invalid startup options")
        user = service_account(name)
        require(os.geteuid() == user.pw_uid > 0 and os.getegid() == user.pw_gid > 0,
                f"run as {name}")
        check_groups(user, extra_groups)
        os.umask(0o077)
        etc, state = Path("/etc") / name, Path("/var/lib") / name
        os.environ.clear()
        os.environ.update(PATH="/usr/local/bin:/usr/bin:/bin", HOME=str(state), LC_ALL="C")
        for path, uid, mode in ((etc, 0, 0o750), (state, user.pw_uid, 0o700)):
            st = path.lstat()
            require(stat.S_ISDIR(st.st_mode) and st.st_uid == uid and st.st_gid == user.pw_gid and
                    stat.S_IMODE(st.st_mode) == mode, f"unsafe service directory {path}")
        args = configure(etc, state)
        if sys.argv[1:]:
            print("PASS private service preflight", name)
            return
        binary = "/usr/local/bin/" + name
        os.execv(binary, [binary, *args])
    except (KeyError, OSError, ValueError, TypeError, subprocess.SubprocessError, http.client.HTTPException) as exc:
        sys.exit(f"{name} preflight failed: {exc}")
