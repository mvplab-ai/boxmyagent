#!/usr/bin/bash
# Run once as an ordinary user on a disposable Linux x86-64 or ARM64 host.
set -euo pipefail
umask 077
test "$(uname -s)" = Linux
case "$(uname -m)" in x86_64|aarch64) ;; *) echo "Unsupported architecture" >&2; exit 1;; esac
test "$(id -u)" != 0
test "$(id -g)" != 0
test -x /usr/bin/socat
test -x /usr/bin/bwrap
test -x /usr/bin/python3
node=$(command -v node)
npm=$(command -v npm)
rg=$(command -v rg)
"$node" -e 'let [m,n] = process.versions.node.split(".").map(Number); if (m<22 || (m===22 && n<12)) process.exit(1)'
src=$(cd "$(dirname "$0")" && pwd -P)
base=$(mktemp -d /var/tmp/srt-check.XXXXXXXX)
printf 'Private scratch directory %s\n' "$base" >&2
mkdir -m 700 "$base"/{node,node/bin,rg,tools,home,work,tmp}
ln -s "$node" "$base/node/bin/node"
ln -s "$rg" "$base/rg/rg"
install -m 600 "$src/manifest.json" "$base/tools/package.json"
install -m 600 "$src/lock.json" "$base/tools/package-lock.json"
install -m 600 "$src/settings.json" "$base/"
install -m 600 "$src/probe.py" "$base/work/"
install -m 700 "$src/run-srt" "$base/"
cd "$base/tools"
env -i PATH="$base/node/bin:/usr/bin:/bin" HOME="$base/home" TMPDIR="$base/tmp" \
    npm_config_cache="$base/npm-cache" npm_config_update_notifier=false \
    "$npm" ci --registry=https://registry.npmjs.org/ --ignore-scripts --no-audit --no-fund >&2
"$base/run-srt" /usr/bin/python3 -I -B probe.py >&2
printf '%s\n' "$base/run-srt"
