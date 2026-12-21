#!/usr/bin/env bash
set -euo pipefail
mkdir -p dist
work=$(mktemp -d dist/.build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOAMD64=v1 go build -mod=readonly \
    -tags tea -trimpath -ldflags='-s -w' -o "$work/clankbox" .
digest=$(sha256sum "$work/clankbox")
{
    cat packaging/install.sh.in
    printf "\ninstall_clankbox '%s' <<'CLANKBOX_PAYLOAD'\n" "${digest%% *}"
    gzip -n -9 -c "$work/clankbox" | base64
    printf 'CLANKBOX_PAYLOAD\n'
} >"$work/install.sh"
chmod 755 "$work/install.sh"
mv -fT "$work/install.sh" dist/install.sh
printf 'Built dist/install.sh for Arch Linux x86_64\n'
