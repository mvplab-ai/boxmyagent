#!/bin/sh
# Build as an ordinary user. No downloaded binaries or distribution packages.
set -eu
umask 077
cd "$(dirname "$0")/.."
out=${1:?usage: proof/build-guest.sh /absolute/path/to/fresh.ext4 [/absolute/path/to/amd64-init]}
case "$out" in /*) ;; *) echo "absolute output path required" >&2; exit 2 ;; esac
test ! -e "$out" && test ! -L "$out" || { echo "refusing to overwrite existing file" >&2; exit 2; }
tmp=$(mktemp -d "$(dirname "$out")/.fixture-XXXXXXXX")
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/root/sbin" "$tmp/root/workspace" "$tmp/root/proc" "$tmp/root/dev" "$tmp/root/sys"
chmod 755 "$tmp/root" "$tmp/root/sbin"
if [ "$#" = 1 ]; then
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -o "$tmp/root/sbin/init" ./proof/guest
elif [ "$#" = 2 ]; then
    case "$2" in /*) ;; *) echo "absolute init path required" >&2; exit 2;; esac
    test -f "$2" && test ! -L "$2" || exit 2
    cp "$2" "$tmp/root/sbin/init"
    LC_ALL=C file -b "$tmp/root/sbin/init" | grep -Eq 'ELF 64-bit LSB .*x86-64.*statically linked' ||
        { echo "expected static linux/amd64 init" >&2; exit 2; }
else
    exit 2
fi
chmod 755 "$tmp/root/sbin/init"
mkfs.ext4 -q -F -d "$tmp/root" "$tmp/root.ext4" 64M
e2fsck -fn "$tmp/root.ext4" >&2
ln "$tmp/root.ext4" "$out"
sha256sum "$out"
