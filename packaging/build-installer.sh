#!/usr/bin/env bash
set -euo pipefail
mkdir -p dist
work=$(mktemp -d dist/.build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -mod=readonly \
    -tags tea -trimpath -ldflags='-s -w' -o "$work/clankbox" .
digest=$(sha256sum "$work/clankbox")
asset=clankbox-linux-amd64.gz
base_url=${CLANKBOX_DIST_URL:-https://github.com/sperm/clankbox/releases/latest/download}
gzip -n -9 -c "$work/clankbox" >"$work/$asset"
{
    cat packaging/install.sh.in
    printf '\ninstall_clankbox %q %q %q\n' "${digest%% *}" "$asset" "${base_url%/}"
} >"$work/install.sh"
chmod 755 "$work/install.sh"
mv -fT "$work/$asset" "dist/$asset"
mv -fT "$work/install.sh" dist/install.sh
printf 'Built dist/install.sh and dist/%s for Arch Linux x86_64\n' "$asset"
