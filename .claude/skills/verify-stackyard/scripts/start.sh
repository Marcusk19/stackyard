#!/usr/bin/env bash
# start.sh [--engine docker|podman|nerdctl] [--password PW] [--limit]
# --limit sets -stacks to the folder where stack.sh writes its stacks.
# Builds the current tree in a scratch folder and starts it on a free port.
. "$(dirname "$0")/lib.sh"
ENGINE=""; PASSWORD=""; LIMIT=""
while [ $# -gt 0 ]; do case "$1" in
  --engine) ENGINE="${2:?}"; shift 2 ;;
  --password) PASSWORD="${2:?}"; shift 2 ;;
  --limit) LIMIT=1; shift ;;
  *) die "unknown argument $1" ;;
esac; done

if [ -z "$ENGINE" ]; then
  if command -v docker >/dev/null && reachable docker; then ENGINE=docker
  elif command -v podman >/dev/null && reachable podman; then ENGINE=podman
  else die "no container engine is running. Start one, for example: podman machine start"; fi
fi
CLI=$(cli_for "$ENGINE")
command -v "$CLI" >/dev/null || die "$CLI is not installed"
reachable "$CLI" || die "$CLI is installed but does not answer. Start its engine first."

RUN="syv-$(openssl rand -hex 3)"
WORK="$SCRATCH_ROOT/$RUN"; EVIDENCE="$EVIDENCE_ROOT/$RUN"
mkdir -p "$WORK/src" "$WORK/stacks" "$EVIDENCE"
WORK=$(cd "$WORK" && pwd -P)

# Build a copy, so the repository is never touched and the browser app always
# matches web/src even when the committed web/dist is out of date.
FINGERPRINT=$(fingerprint)
(cd "$REPO" && git ls-files -co --exclude-standard -- '*.go' go.mod go.sum web | while IFS= read -r f; do [ -f "$f" ] && printf '%s\n' "$f"; done | tar -cf - -T -) | tar -xf - -C "$WORK/src"
if [ -d "$REPO/web/node_modules" ]; then ln -s "$REPO/web/node_modules" "$WORK/src/web/node_modules"
else (cd "$WORK/src/web" && npm ci --silent </dev/null); fi
(cd "$WORK/src/web" && npm run build --silent </dev/null) || die "the browser app does not build"
diff -rq "$REPO/web/dist" "$WORK/src/web/dist" >/dev/null 2>&1 || echo "warning: committed web/dist is out of date. Run npm run build in web/ and commit it." >&2
(cd "$WORK/src" && go build -o "$WORK/stackyard" .) || die "the server does not build"

PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
STACKYARD_PASSWORD="$PASSWORD" nohup "$WORK/stackyard" -listen "127.0.0.1:$PORT" -data "$WORK/stacks.json" ${LIMIT:+-stacks "$WORK/stacks"} >"$EVIDENCE/server.log" 2>&1 </dev/null &
PID=$!
URL="http://localhost:$PORT"
{
  for v in RUN WORK EVIDENCE ENGINE CLI PORT PID URL PASSWORD FINGERPRINT; do printf '%s=%q\n' "$v" "${!v}"; done
  printf 'PID_START=%q\n' "$(proc_start "$PID")"
} > "$WORK/instance.env"
chmod 600 "$WORK/instance.env"

for _ in $(seq 1 60); do
  kill -0 "$PID" 2>/dev/null || { cat "$EVIDENCE/server.log" >&2; die "the server exited"; }
  curl -fsS ${PASSWORD:+-u "x:$PASSWORD"} "$URL/api/stacks" >/dev/null 2>&1 && break
  sleep 0.25
done
"$SKILL_DIR/scripts/doctor.sh" "$RUN" >&2
echo "$RUN"
