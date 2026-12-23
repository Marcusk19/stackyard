#!/usr/bin/env bash
# Second view of the truth, straight from the container engine.
# engine.sh RUN ps NAME                    containers of stack NAME
# engine.sh RUN inspect NAME SERVICE [JQ]  one container as JSON, optionally filtered
. "$(dirname "$0")/lib.sh"; load "${1:-}"
what="${2:-}"; project="$RUN-${3:?stack name}"
filter=(--filter "label=com.docker.compose.project=$project")
case "$what" in
  ps) "$CLI" ps -a "${filter[@]}" --format '{{.Names}}	{{.Status}}	{{.Image}}' ;;
  inspect)
    id=$("$CLI" ps -aq "${filter[@]}" --filter "label=com.docker.compose.service=${4:?service}" | head -1)
    [ -n "$id" ] || { echo "no container for ${4} in $project" >&2; exit 1; }
    "$CLI" inspect "$id" | jq ".[0] | ${5:-.}" ;;
  *) die "use ps or inspect" ;;
esac
