#!/usr/bin/env bash
# doctor.sh RUN: read-only check that this instance is worth driving.
. "$(dirname "$0")/lib.sh"; load "${1:-}"
bad=0
check() { if [ "$2" = ok ]; then echo "ok    $1"; else echo "FAIL  $1: $2"; bad=1; fi; }
auth=(); [ -n "$PASSWORD" ] && auth=(-u "x:$PASSWORD")

if [ "$(proc_start "$PID")" = "$PID_START" ] && [ -n "$PID_START" ]; then r=ok; else r="process $PID is gone or is not ours"; fi
check "server process" "$r"
if lsof -nP -a -p "$PID" -iTCP:"$PORT" -sTCP:LISTEN >/dev/null 2>&1; then r=ok; else r="port $PORT is not held by $PID"; fi
check "port is ours" "$r"
if [ "$(fingerprint)" = "$FINGERPRINT" ]; then r=ok; else r="source changed since start. Stop this instance and start a new one"; fi
check "running the current source" "$r"
body=$(curl -fsS --max-time 20 ${auth[@]+"${auth[@]}"} "$URL/api/stacks" 2>&1) || body="error: $body"
case "$body" in *"\"id\":\"$ENGINE\""*) r=ok ;; *) r="API did not list the engine: ${body:0:200}" ;; esac
check "API lists $ENGINE" "$r"
if reachable "$CLI"; then r=ok; else r="$CLI does not answer"; fi
check "$CLI engine answers" "$r"
if command -v playwright-cli >/dev/null; then r=ok; else r="missing. Install with: npm install -g @playwright/cli"; fi
check "playwright-cli" "$r"
echo "run $RUN  url $URL  evidence $EVIDENCE"
[ $bad = 0 ] && echo HEALTHY || { echo UNHEALTHY; exit 1; }
