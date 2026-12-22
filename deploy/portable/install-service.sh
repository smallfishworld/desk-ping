#!/usr/bin/env bash
set -euo pipefail
die() { echo "$*" >&2; exit 1; }
[[ $# == 0 || ( $# == 1 && $1 == --user ) ]] || die "Usage: $0 [--user]"
(( EUID != 0 )) || die "Run as the gateway user without sudo."
cd -P -- "$(dirname -- "$0")"
root=$PWD
dir=${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user
unit=$dir/deskping.service
ctl() { systemctl --user "$@"; }
ctl show-environment >/dev/null || die "Log in as the service user and check the systemd user bus."
marker='# Managed by DeskPing install-service.sh'
[[ ! -L $unit ]] || die "Refusing symlink: $unit"
legacy=false
if [[ -e $unit ]] && ! grep -Fxq "$marker" "$unit"; then
    cmp -s "$unit" deskping.service.example || die "Custom unit detected. Review and move $unit before proceeding."
    legacy=true
fi
if [[ ${0##*/} == uninstall-service.sh ]]; then
    if [[ -f $unit ]]; then
        ctl disable --now deskping.service
        rm -- "$unit"
    fi
    ctl daemon-reload
    echo "User service removed. Package, configuration and data retained."
    exit 0
fi
[[ -r dist/src/index.js ]] || die "Missing dist/src/index.js in $root"
node=$(type -P node) || die "Install Node.js 22.13+ first."
node=$(realpath -- "$node")
if ! "$node" -e 'const [major, minor] = process.versions.node.split(".").map(Number); if (process.arch !== "x64" || major < 22 || (major === 22 && minor < 13) || !require("node:sqlite").DatabaseSync) process.exit(1)' >/dev/null 2>&1; then
  printf '%s\n' 'This archive needs x64 Node.js 22.13+ with node:sqlite available.' >&2
  exit 1
fi

# systemd expands percent specifiers even inside quoted arguments.
for path in "$root" "$node"; do
    [[ ! $path =~ [[:cntrl:]] && $path != *\\* && $path != *\"* ]] || die "Unsupported path: $path"
done
(umask 077; mkdir -p -- "$HOME/.config/deskping/data")
mkdir -p -- "$dir"
tmp=$(mktemp "$dir/.deskping.XXXXXX")
trap 'rm -f -- "$tmp"' EXIT
cat > "$tmp" <<UNIT
$marker
[Unit]
Description=DeskPing Gateway
After=network.target

[Service]
Type=exec
UMask=0077
Environment="DESKPING_USER_ROOT=%h/.config/deskping"
WorkingDirectory=${root//%/%%}
ExecStart="${node//%/%%}" dist/src/index.js
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
UNIT
if $legacy; then
    backup=$(mktemp "$unit.backup.XXXXXX")
    cp -- "$unit" "$backup"
    echo "Old template saved to $backup"
fi
mv -f -- "$tmp" "$unit"
ctl daemon-reload
ctl enable deskping.service
ctl reset-failed deskping.service 2>/dev/null || true
if ctl restart deskping.service; then
    sleep 2
    if ctl is-active --quiet deskping.service; then
        echo "DeskPing running from $root"
        exit 0
    fi
fi
echo "Startup failed. Check journalctl --user -u deskping -n 50" >&2
exit 1
