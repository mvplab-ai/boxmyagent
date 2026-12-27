from pathlib import Path
import os, sys, socket, errno
from urllib.parse import urlsplit, unquote
from base64 import b64encode
import http.client

target = Path("sandbox-proof.txt")
target.write_text(str(6 * 7))
assert target.read_text() == "42"
print("PASS python wrote and read", target.read_text(), "in workspace", flush=True)
status = dict(row.split(":",1) for row in Path("/proc/self/status").read_text().splitlines() if ":" in row)
assert status["Seccomp"].strip() == "2"
print("PASS seccomp mode", status["Seccomp"].strip())
try:
    sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
except OSError as e:
    assert e.errno in (errno.EPERM, errno.EACCES), e
else:
    sock.close()
    raise RuntimeError("AF_UNIX was unexpectedly enabled")
print("PASS AF_UNIX creation denied")
interfaces = [name for index, name in socket.if_nameindex()]
assert interfaces == ["lo"], interfaces
print("PASS only loopback visible")
proxy = urlsplit(os.environ["HTTP_PROXY"])
assert proxy.hostname in ("127.0.0.1","localhost")
con = http.client.HTTPConnection(proxy.hostname, proxy.port, timeout=3)
try:
    headers = {"Host":"127.0.0.1:65535"}
    if proxy.username is not None:
        auth = (unquote(proxy.username) + ":" + unquote(proxy.password or "")).encode()
        headers["Proxy-Authorization"] = "Basic " + b64encode(auth).decode()
    con.request("GET", "http://127.0.0.1:65535/local-check", headers=headers)
    response = con.getresponse()
    print("HTTP proxy decision",response.status)
    assert response.status == 403, response.status
finally:
    con.close()
print("PASS proxy denied empty-allowlist request to local test address")
target.unlink()
