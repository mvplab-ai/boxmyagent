#!/bin/sh
# Build a Linux controller offline from the same dependencies as the Mac CLI.
set -eu
mkdir -p bin/linux
image=${GO_BUILD_IMAGE:-docker.io/library/golang:1.26.12}
podman run --rm --pull=never --network none --cap-drop=all \
  --security-opt=no-new-privileges --user "$(id -u):$(id -g)" \
  -e HOME=/tmp -e GOCACHE=/out/gocache -e GOPROXY=off \
  -v "$PWD:/src:ro" -v "$(go env GOMODCACHE):/go/pkg/mod:ro" \
  -v "$PWD/bin/linux:/out" -w /src "$image" sh -ec '
    go build -buildvcs=false -o /out/boxmyagentd ./cmd/boxmyagentd
    go build -buildvcs=false -trimpath -o /out/forkctl ./proof/forkctl
    go test -count=1 -short ./internal/server
  '
