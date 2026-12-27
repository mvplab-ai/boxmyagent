#!/bin/sh
# Build step only. Keep APT signatures, peer and hostname checks enabled.
set -eu
# shellcheck disable=SC1091
. /etc/os-release
case "$ID:$VERSION_CODENAME" in
  debian:bookworm|debian:trixie)
    base=https://deb.debian.org/debian
    security=https://deb.debian.org/debian-security
    components=main
    ;;
  ubuntu:noble)
    case "$(dpkg --print-architecture)" in
      amd64) base=https://archive.ubuntu.com/ubuntu; security=https://security.ubuntu.com/ubuntu ;;
      arm64) base=https://ports.ubuntu.com/ubuntu-ports; security=$base ;;
      *) exit 1 ;;
    esac
    components='main universe'
    ;;
  *) echo "Unsupported distribution or release" >&2; exit 1 ;;
esac
archive=/usr/share/keyrings/$ID-archive-keyring.gpg
test -s "$archive"
rm -f /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources
cat > /etc/apt/sources.list.d/boxmyagent.sources <<SOURCES
Types: deb
URIs: $base
Suites: $VERSION_CODENAME $VERSION_CODENAME-updates
Components: $components
Signed-By: $archive

Types: deb
URIs: $security
Suites: $VERSION_CODENAME-security
Components: $components
Signed-By: $archive
SOURCES
cat > /etc/apt/apt.conf.d/99-boxmyagent <<'CONF'
Acquire::https::CaInfo "/etc/ssl/certs/ca-certificates.crt";
Acquire::https::Verify-Peer "true";
Acquire::https::Verify-Host "true";
Acquire::https::AllowRedirect "false";
Acquire::AllowInsecureRepositories "false";
APT::Update::Error-Mode "any";
CONF
rm -rf /var/lib/apt/lists/*
apt-get update
DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends ca-certificates git python3 python3-pip python3-pytest
ln -sf /usr/bin/python3 /usr/local/bin/python
python -m pytest --version
for source in /etc/apt/sources.list /etc/apt/sources.list.d/*.list /etc/apt/sources.list.d/*.sources; do
  test -e "$source" || continue
  test "$source" = /etc/apt/sources.list.d/boxmyagent.sources || { echo "Unexpected APT source $source" >&2; exit 1; }
  if grep -i 'http:' "$source"; then exit 1; fi
done
cat >> /etc/apt/apt.conf.d/99-boxmyagent <<'CONF'
Acquire::https::CaInfo "/run/boxmyagent/ca.crt";
Acquire::https::Proxy "http://127.0.0.1:18080";
Acquire::http::Proxy "http://127.0.0.1:18080";
CONF
