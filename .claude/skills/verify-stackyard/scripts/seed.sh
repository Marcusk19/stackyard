#!/usr/bin/env bash
# seed.sh RUN NAME [ENGINE]: makes a sample stack, registers it through the API
# and prints its ID. A shortcut for features other than adding a stack.
. "$(dirname "$0")/lib.sh"; load "${1:-}"
DIR="$WORK/stacks/${2:?name}/$RUN-$2"
[ -d "$DIR" ] || DIR=$("$SKILL_DIR/scripts/stack.sh" "$RUN" "$2")
auth=(); [ -n "$PASSWORD" ] && auth=(-u "x:$PASSWORD")
jq -n --arg e "${3:-$ENGINE}" --arg d "$DIR" '{engine:$e,dir:$d}' |
  curl -fsS ${auth[@]+"${auth[@]}"} -H 'Content-Type: application/json' -d @- "$URL/api/stacks" | jq -r .id
