#!/bin/sh
# Run on a disposable non-root Linux host. Unpack only your own reviewed images.
set -eu
image=${1:?provide the local image reference}
binary=${2:?provide a Linux go test -c ./internal/runtime binary}
engine=${ENGINE:-podman}
dir=$(mktemp -d)
container=$("$engine" create --pull=never --network=none --entrypoint /bin/true "$image")
trap '"$engine" rm "$container" >/dev/null; rm -rf "$dir"' EXIT
"$engine" export -o "$dir/fs.tar" "$container"
mkdir "$dir/root"
tar --no-same-owner --exclude=dev -xf "$dir/fs.tar" -C "$dir/root"
mkdir -p "$dir/root/dev" "$dir/root/workspace" "$dir/root/run/boxmyagent" "$dir/root/tmp" "$dir/root/proc"
BOXMYAGENT_ROOTFS="$dir/root" "$binary" -test.v -test.run '^TestGuestImage$' -test.timeout 140s
