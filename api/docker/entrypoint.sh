#!/bin/sh
set -eu
cd /floqex/api
export PATH="$PATH:/floqex/api"
mkdir -p storage/logs

if [ "${SLEEP:-false}" = true ]; then
  exec sleep infinity
fi

# go build reuses its cache and also handles a clean checkout or stale host binary.
if [ "${REBUILD:-false}" = true ]; then
  go mod download
fi
go build -o ./server .
./server migrate up

if [ "${USE_AIR:-false}" = true ]; then
  if ! command -v air >/dev/null 2>&1; then
    go install github.com/air-verse/air@latest
  fi
  exec air -c .air.toml
fi

exec ./server
