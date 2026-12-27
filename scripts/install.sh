#!/bin/sh
# Download the native installer for the current OS and CPU. Read before running.
set -eu
umask 077
# The release builder updates the Linux tag. Keep macOS on its compatible release.
tag=v0.1.0-alpha.4
mac_tag=v0.1.0-alpha.2
repo=mvplab-ai/boxmyagent

# Parse the entire function before doing work, including when read from a pipe.
install_boxmyagent() {
    if [ "$(id -u)" = 0 ]; then
        echo 'Run as an ordinary user, without sudo.' >&2
        exit 1
    fi
    case "$(uname -s)" in
        Darwin) os=darwin; version=$mac_tag ;;
        Linux) os=linux; version=$tag ;;
        *) echo 'Supported systems are macOS and Linux.' >&2; exit 1 ;;
    esac
    case "$(uname -m)" in
        arm64|aarch64) arch=arm64 ;;
        x86_64|amd64) arch=amd64 ;;
        *) echo 'Supported CPUs are arm64 and amd64.' >&2; exit 1 ;;
    esac
    asset="boxmyagent-install-$os-$arch"
    work=$(mktemp -d /tmp/boxmyagent.XXXXXXXX)
    trap 'rm -f "$work/$asset" "$work/SHA256SUMS" "$work/selected.sha256"; rmdir "$work"' EXIT
    trap 'exit 1' HUP INT TERM
    base="https://github.com/$repo/releases/download/$version"
    for name in "$asset" SHA256SUMS; do
        curl -qfsSL --proto '=https' --proto-redir '=https' --retry 2 \
            --output "$work/$name" "$base/$name"
    done
    (
        cd "$work"
        awk -v name="$asset" '
            $2 == name {
                count++
                if (NF != 2 || length($1) != 64 || $1 ~ /[^0-9a-f]/) bad = 1
                print $1 "  " name
            }
            END { if (bad || count != 1) exit 1 }
        ' SHA256SUMS > selected.sha256
        if command -v sha256sum >/dev/null 2>&1; then
            sha256sum -c selected.sha256
        else
            shasum -a 256 -c selected.sha256
        fi
    )
    chmod 700 "$work/$asset"
    "$work/$asset" "$@"
}
install_boxmyagent "$@"
