#!/bin/sh
set -eu
cd -- "$(dirname -- "$0")"
if ! command -v node >/dev/null 2>&1; then
  printf '%s\n' 'Please make a maintained Node.js 22.13+ available on PATH.' >&2
  exit 1
fi
if ! node -e 'const [major, minor] = process.versions.node.split(".").map(Number); if (process.arch !== "x64" || major < 22 || (major === 22 && minor < 13) || !require("node:sqlite").DatabaseSync) process.exit(1)' >/dev/null 2>&1; then
  printf '%s\n' 'This archive needs x64 Node.js 22.13+ with node:sqlite available.' >&2
  exit 1
fi
umask 077
export DESKPING_USER_ROOT="$HOME/.config/deskping"
exec node dist/src/index.js
