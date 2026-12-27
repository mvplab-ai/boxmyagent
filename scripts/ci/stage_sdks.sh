#!/bin/bash
# Build only the two public clients. Run with an unprivileged account, from a clean release checkout.
set -euo pipefail
version=${1:?expected a v-prefixed release tag}
out=$(cd "${2:?expected the staged Linux release directory}" && pwd)
cd "$(dirname "$0")/../.."
[[ "$version" =~ ^v([0-9]+\.[0-9]+\.[0-9]+)(-(alpha|beta|rc)\.([0-9]+))?$ ]] || { echo "Unsupported package version" >&2; exit 1; }
pyversion=${BASH_REMATCH[1]}
case "${BASH_REMATCH[3]:-}" in
  alpha) pyversion+=a${BASH_REMATCH[4]} ;;
  beta) pyversion+=b${BASH_REMATCH[4]} ;;
  rc) pyversion+=rc${BASH_REMATCH[4]} ;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
python3 -m venv "$work/builder"
"$work/builder/bin/python" -m pip install --disable-pip-version-check 'build==1.6.1'
"$work/builder/bin/python" -m build --outdir "$work/python" sdk/python
python3 -I -B scripts/ci/check_python_package.py "$work/python" --version "$pyversion"
python3 -m venv "$work/client"
"$work/client/bin/python" -m pip install --no-index --no-deps "$work/python/"*.whl
"$work/client/bin/python" -I -B -c 'from boxmyagent import Client; from boxmyagent_rl import SandboxEnv'
npm ci --ignore-scripts --no-fund --no-audit --prefix sdk/typescript
npm --prefix sdk/typescript run typecheck
node scripts/ci/check_npm_package.mjs "$work/node" "$version"
cp "$work/python/boxmyagent-$pyversion-py3-none-any.whl" "$work/python/boxmyagent-$pyversion.tar.gz" \
   "$work/node/boxmyagent-${version#v}.tgz" "$out/"
(
  cd "$out"
  sha256sum --strict --check SHA256SUMS
  LC_ALL=C
  files=(boxmyagent-*.whl boxmyagent-*.tar.gz boxmyagent-*.tgz boxmyagent-docs.zip boxmyagent-install-linux-amd64 boxmyagent-install-linux-arm64 install.sh)
  test "${#files[@]}" -eq 7
  sha256sum "${files[@]}" > SHA256SUMS
  sha256sum --strict --check SHA256SUMS
)
