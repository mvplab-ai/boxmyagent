#!/bin/sh
# Supplemental test of the real guest on the existing developer Linux VM.
# An unavailable physical runtime is reported separately from test failures.
set -eu
cd "$(dirname "$0")/.."
case "$PWD" in *"'"*) echo "Require a checkout path without apostrophes" >&2; exit 1;; esac
arch=$(go env GOARCH)
export CGO_ENABLED=0 GOOS=linux GOARCH="$arch"
mkdir -p bin/linux
go build -o bin/linux/boxmyagent-guest ./cmd/guest
go build -o bin/linux/boxmyagent-gpu-check ./proof/gpu
GOARCH=amd64 go build -buildvcs=false -trimpath -o bin/linux/phase1-init.amd64 ./proof/guest
GOARCH=amd64 go build -buildvcs=false -trimpath -o bin/linux/boxmyagent-vmguest.amd64 ./cmd/vmguest
GOARCH=amd64 go vet ./cmd/vmguest ./internal/microvm
for package in gpu bridge runtime; do
    go test -c -o "bin/linux/$package.test" "./internal/$package"
done
podman machine ssh "cd '$PWD' && set -e
uname -smr
python3 -B -c 'import tempfile,subprocess,os
with tempfile.TemporaryDirectory() as work:
    out=work+\"/guest.ext4\"
    subprocess.run([\"proof/build-guest.sh\",out,os.path.abspath(\"bin/linux/phase1-init.amd64\")],check=True)
    subprocess.run([\"debugfs\",\"-R\",\"dump /sbin/init \"+work+\"/init\",out],check=True)
    subprocess.run([\"cmp\",\"bin/linux/phase1-init.amd64\",work+\"/init\"],check=True)
    print(\"PASS ext4 holds the exact static x86-64 test guest\")'
bin/linux/gpu.test -test.v
BOXMYAGENT_BRIDGE_SCALE=1 bin/linux/bridge.test -test.v
BOXMYAGENT_BRIDGE_GUEST='$PWD/bin/linux/boxmyagent-guest' BOXMYAGENT_TEST_BACKEND=local bin/linux/runtime.test -test.v
timeout 30 python3 -B images/check-guest.py '$PWD/bin/linux/boxmyagent-guest'
if bin/linux/boxmyagent-gpu-check --check; then
    echo 'Preflight only. Run the physical GPU qualification separately.'
else
    echo 'GPU release remains disabled'
fi
if python3 -B proof/fork.py --check; then
    echo 'Preflight only. Run the Firecracker trials separately.'
else
    echo 'Full VM fork remains disabled'
fi"
if [ -n "${RUNSC_RELEASE:-}" ] || [ -n "${REVIEWED_LOCAL_IMAGE_ID:-}" ]; then
    case "${RUNSC_RELEASE:-}" in /*) ;; *) echo 'Absolute RUNSC_RELEASE required' >&2; exit 1;; esac
    case "$RUNSC_RELEASE" in *"'"*) exit 1;; esac
    case "${REVIEWED_LOCAL_IMAGE_ID:-}" in ''|*[!a-f0-9]*) exit 1;; esac
    test "${#REVIEWED_LOCAL_IMAGE_ID}" = 64
    podman machine ssh "cd '$PWD' && timeout 70 python3 -B proof/gpu/runsc_cpu.py --release '$RUNSC_RELEASE' --image '$REVIEWED_LOCAL_IMAGE_ID' --guest '$PWD/bin/linux/boxmyagent-guest'"
fi
