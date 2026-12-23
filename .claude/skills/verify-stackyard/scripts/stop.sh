#!/usr/bin/env bash
# stop.sh RUN: removes what this run made. Evidence stays.
. "$(dirname "$0")/lib.sh"; load "${1:-}"
if command -v playwright-cli >/dev/null; then (cd "$WORK" && playwright-cli "-s=$RUN" close >/dev/null 2>&1) || true; fi
if [ -n "$PID_START" ] && [ "$(proc_start "$PID")" = "$PID_START" ]; then
  kill "$PID"
  for _ in $(seq 1 60); do kill -0 "$PID" 2>/dev/null || break; sleep 0.25; done
fi
cp "$WORK/stacks.json" "$EVIDENCE/" 2>/dev/null || true

# A run can switch engines, so look in each one that answers. Only projects
# named after this run are touched.
left=0
for cli in docker podman nerdctl; do
  command -v $cli >/dev/null && reachable $cli || continue
  mine() { "$cli" "$@" --format '{{.Label "com.docker.compose.project"}} {{.ID}}' 2>/dev/null | awk -v p="$RUN-" 'index($1,p)==1{print $2}'; }
  if [ $cli = podman ]; then
    ids=$(podman ps -a --format json | jq -r --arg p "$RUN-" '.[]|select((.Labels["com.docker.compose.project"]//"")|startswith($p))|.Id')
    nets=$(podman network ls --format json | jq -r --arg p "$RUN-" '.[]|select((.labels["com.docker.compose.project"]//"")|startswith($p))|.name')
  else ids=$(mine ps -a); nets=$(mine network ls); fi
  [ -z "$ids" ] || $cli rm -f $ids >/dev/null
  [ -z "$nets" ] || $cli network rm $nets >/dev/null || left=1
done

kill -0 "$PID" 2>/dev/null && [ "$(proc_start "$PID")" = "$PID_START" ] && { echo "server $PID is still running" >&2; left=1; }
case "$WORK" in */stackyard-verify/syv-??????) [ $left = 1 ] || rm -r -- "$WORK" ;; *) die "refusing to remove $WORK" ;; esac
echo "stopped $RUN. Evidence: $EVIDENCE"
exit $left
