#!/usr/bin/env bash
# smoke-image.sh IMAGE: runs the image from compose.yaml and deploys a stack through it.
set -euo pipefail
IMAGE="${1:?image}"; REPO=$(cd "$(dirname "$0")/.." && pwd)
command -v jq >/dev/null || { echo "needs jq" >&2; exit 2; }
ID="sy-smoke-$$"; ROOT=$(mktemp -d); ROOT=$(cd "$ROOT" && pwd -P)
SIDE="$ROOT/$ID-side"; APP="$ROOT/$ID-app"
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("",0)); print(s.getsockname()[1])'; }
PORT=$(free_port)

finish() {
  code=$?
  [ $code = 0 ] || docker logs "$ID-side-stackyard-1" 2>&1 | tail -20 || true
  docker compose --project-directory "$APP" down >/dev/null 2>&1 || true
  docker compose --project-directory "$SIDE" down -v >/dev/null 2>&1 || true
  rm -r -- "$ROOT"
  exit $code
}
trap finish EXIT

mkdir -p "$SIDE" "$APP/html"; echo from-host > "$APP/html/index.html"
sed "s#image: .*#image: $IMAGE#" "$REPO/compose.yaml" > "$SIDE/compose.yaml"
printf 'STACKS_DIR=%s\nSTACKYARD_PASSWORD=pw\nSTACKYARD_PORT=%s\n' "$ROOT" "$PORT" > "$SIDE/.env"
cat > "$APP/compose.yaml" <<'Y'
services:
  web:
    image: busybox:1.36  # keep me
    command: httpd -f -p 80 -h /www
    stop_grace_period: 0s
    volumes: ["./html:/www"]
Y
is() { if [ "$2" = "$3" ]; then echo "ok    $1"; else echo "FAIL  $1: got '$2', want '$3'"; exit 1; fi; }
U="http://localhost:$PORT/api"
api() { curl -sS -u x:pw -H 'Content-Type: application/json' "$@"; }
owner() { ls -ln "$APP/compose.yaml" | awk '{print $3}'; }

docker compose --project-directory "$SIDE" up -d --wait
is "password is required" "$(curl -s -o /dev/null -w '%{http_code}' "$U/stacks")" 401
app=$(api -d "{\"engine\":\"docker\",\"dir\":\"$APP\"}" "$U/stacks" | jq -r .id)
side=$(api -d "{\"engine\":\"docker\",\"dir\":\"$SIDE\"}" "$U/stacks" | jq -r .id)

api -d '{"action":"redeploy"}' "$U/stacks/$app/job" >/dev/null
for _ in $(seq 120); do state=$(api "$U/stacks/$app" | jq -r .stack.job.state); [ "$state" = running ] || break; sleep 0.5; done
is "redeploy job" "$state" succeeded
is "relative mount is the host folder" "$(docker exec "$ID-app-web-1" cat /www/index.html)" from-host

web=$(docker inspect -f '{{.Id}}' "$ID-app-web-1")
is "lists folders in the app's container" "$(api "$U/stacks/$app/folders/$web?dir=/" | jq '[.dirs[].name] | index("www") != null')" true
ln -s /data "$APP/out"
is "stack folder is the host's" "$(api "$U/browse?dir=$APP" | jq .unseen)" false
is "own folders are not the host's" "$(api "$U/browse?dir=/data" | jq .unseen) $(api "$U/browse?dir=$APP/out" | jq .unseen)" "true true"
is "form stays in the stacks folder" "$(api "$U/stacks/$app" | jq -r .stack.visible)" "$ROOT"

before=$(owner)
api "$U/stacks/$app" | jq '.files[0] | {name, revision, content: (.content + "# saved\n")}' | api -X PUT -d @- "$U/stacks/$app/file" >/dev/null
is "save reached the host" "$(tail -1 "$APP/compose.yaml")" "# saved"
is "saved file keeps its owner" "$(owner)" "$before"
is "refuses to stop itself" "$(api -o /dev/null -w '%{http_code}' -d '{"action":"down"}' "$U/stacks/$side/job")" 409
echo "image ok"
