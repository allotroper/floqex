chmod -R 777 storage

export PATH="$PATH:/floqex/api"
APP_ROOT="/floqex/api"

if [[ "$SLEEP" == "true" ]]; then
  sleep infinity
fi

go run "$APP_ROOT/main.go" migrate up

if [[ "$USE_AIR" == "true" ]]; then
  cd "$APP_ROOT" || exit 1
  if ! command -v air >/dev/null 2>&1; then
    go install github.com/air-verse/air@latest
  fi
  air -c .air.toml
  exit $?
fi

if [[ "$REBUILD" == "true" ]]; then
  go mod download
  go build -o "$APP_ROOT/server" "$APP_ROOT/main.go"
fi

"$APP_ROOT/server" | tee -a "$APP_ROOT/storage/logs/server.log"