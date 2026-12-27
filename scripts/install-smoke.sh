#!/bin/bash
# Opt-in proof on a new disposable Linux machine. Discard the machine after this test.
set -euo pipefail
umask 077
[[ $EUID == 0 && $# == 2 && $1 =~ ^sha256:[a-f0-9]{64}$ && $2 == /* ]] || {
    echo 'Use root on a disposable machine with an image ID and empty scratch directory.' >&2
    exit 2
}
[[ -f /run/boxmyagent-install-trial && ! -L /run/boxmyagent-install-trial &&
   $(stat -c '%u:%a' /run/boxmyagent-install-trial) == 0:600 &&
   $(cat /run/boxmyagent-install-trial) == disposable ]] || {
    echo 'Missing root-owned disposable test marker.' >&2
    exit 2
}
cd "$(dirname "$0")/.."
repo=$PWD
image=$1
src=$2
dst=/var/lib/boxmyagentd/data/boxes
[[ -d $src && $(realpath "$src") == "$src" && -z $(ls -A -- "$src") &&
   $(stat -c '%a' "$src") == 700 && $(stat -c '%d' "$src") != "$(stat -c '%d' /var/lib)" ]]
for name in /etc/boxmyagentd /var/lib/boxmyagentd /usr/local/bin/boxmyagentd /etc/systemd/system/boxmyagentd.service; do
    [[ ! -e $name && ! -L $name ]]
done
if getent passwd boxmyagentd >/dev/null || systemctl is-active --quiet boxmyagentd; then
    echo 'Require a clean host.' >&2
    exit 2
fi
[[ -x bin/boxmyagent && -z $(docker ps -aq --filter name=boxmyagent-) ]]
work=$(mktemp -d /run/boxmyagent-check.XXXXXXXX)
echo "Private test state $work"
python3 -I -B scripts/install.py server
usermod -aG docker boxmyagentd
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=boxmyagent-test -addext 'subjectAltName=IP:127.0.0.1' \
    -keyout "$work/tls.key" -out "$work/tls.pem" 2>"$work/keygen.log"
printf '{"python-tests":"%s"}\n' "$image" > "$work/images.json"
install -o root -g boxmyagentd -m 0640 "$work/tls.pem" "$work/tls.key" "$work/images.json" /etc/boxmyagentd/
runuser -u boxmyagentd -- /usr/local/bin/boxmyagentd init --project demo --data /var/lib/boxmyagentd/data \
    --master-key /var/lib/boxmyagentd/master > "$work/admin.key"
orig=$(stat -c '%u:%g' "$src")
mount --bind "$src" "$dst"
finish() {
    systemctl stop boxmyagentd
    if [[ -z $(docker ps -aq --filter name=boxmyagent-) && -z $(ls -A -- "$dst") ]]; then
        umount "$dst"
        chown "$orig" "$src"
    else
        echo "Unconfirmed cleanup. Preserve $dst and review before reuse." >&2
        return 1
    fi
}
trap finish EXIT
chown boxmyagentd:boxmyagentd "$dst"
systemd-analyze verify /etc/systemd/system/boxmyagentd.service
python3 -I -B scripts/install.py server --check
key=$(cat "$work/admin.key")
cli() {
    HOME=$work XDG_CONFIG_HOME="$work/config" BOXMYAGENT_API_KEY=$key BOXMYAGENT_URL=https://127.0.0.1:8787 \
        SSL_CERT_FILE="$work/tls.pem" "$repo/bin/boxmyagent" "$@"
}
mkdir "$work/fixture"
cd "$work/fixture"
for cycle in 1 2; do
    if [[ $cycle == 2 ]]; then
        python3 -I -B "$repo/scripts/install.py" server
    fi
    systemctl restart boxmyagentd
    for _ in {1..60}; do
        if cli doctor >/dev/null 2>&1; then break; fi
        sleep 0.5
    done
    cli doctor >/dev/null
    cli create --name "test-$cycle" >/dev/null
    # Expand these only inside the sandbox.
    # shellcheck disable=SC2016
    cli exec "test-$cycle" -- sh -ec 'test "$(id -u)" -ne 0; test -z "${BOXMYAGENT_API_KEY:-}"; echo verified' | grep -Fx verified
    cli rm "test-$cycle" >/dev/null
    cli --json list | python3 -I -B -c 'import json,sys; sys.exit(json.load(sys.stdin)["items"]!=[])'
    echo "PASS installed HTTPS service cycle $cycle, authenticated sandbox command and cleanup"
done
trap - EXIT
finish
echo 'PASS stopped the service and returned the empty volume. Discard this test host.'
