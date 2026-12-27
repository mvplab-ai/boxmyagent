#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
base=${1:?pass a reviewed repository@sha256 digest}
tag=${2:?pass a local image tag}
certs=${3:-/etc/ssl/certs/ca-certificates.crt}
printf '%s\n' "$base" | grep -Eq '^[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}$' || exit 1
test -s "$certs"
if grep -q 'PRIVATE KEY' "$certs"; then exit 1; fi
context=$(mktemp -d)
trap 'rm -rf "$context"' EXIT
cp images/Dockerfile images/install.sh "$context/"
cp "$certs" "$context/ca-certificates.crt"
CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -o "$context/boxmyagent-guest" ./cmd/guest
# COPY preserves the build user's umask. Keep the directory private but
# allow the image's non-root user to run the binary and read public CAs.
chmod 0755 "$context/boxmyagent-guest" "$context/install.sh"
chmod 0644 "$context/ca-certificates.crt"
set -- --pull=false --build-arg "BASE=$base" -t "$tag"
if [ -n "${IMAGE_VERSION:-}" ]; then
  set -- "$@" \
    --label "org.opencontainers.image.version=$IMAGE_VERSION" \
    --label "org.opencontainers.image.revision=${IMAGE_REVISION:?provide the source revision}" \
    --label "org.opencontainers.image.source=https://github.com/mvplab-ai/boxmyagent" \
    --label "org.opencontainers.image.description=Non-root Python test guest for BoxMyAgent"
fi
"${ENGINE:-docker}" build "$@" "$context"
