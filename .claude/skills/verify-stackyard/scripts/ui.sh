#!/usr/bin/env bash
# ui.sh RUN COMMAND...: playwright-cli in this run's own headless session.
# ui.sh RUN open        opens the app
# ui.sh RUN shot NAME   saves EVIDENCE/NAME.png
# ui.sh RUN wait LOCATOR [SECONDS]   waits until it is visible (default 15)
# ui.sh RUN gone LOCATOR [SECONDS]   waits until it is not
# Commands that take a getBy... or locator(...) target wait for it first,
# because playwright-cli itself does not.
. "$(dirname "$0")/lib.sh"; load "${1:-}"; shift
cd "$WORK"
for a in "$@"; do [ "$a" != --headed ] || die "never use --headed: it opens on the user's screen"; done
await_state() { # LOCATOR STATE SECONDS
  local out
  out=$(playwright-cli "-s=$RUN" run-code "async page => { await page.$1.first().waitFor({ state: '$2', timeout: $(($3 * 1000)) }) }") && return 0
  echo "not $2 after $3 s: $1" >&2; printf '%s\n' "$out" | grep -v '^$' | head -5 >&2
  local shot; shot="$EVIDENCE/failed-$(date +%H%M%S).png"
  playwright-cli "-s=$RUN" screenshot "--filename=$shot" >/dev/null 2>&1 && echo "page at that moment: $shot" >&2
  exit 1
}
case "${1:-}" in
  wait) await_state "${2:?locator}" visible "${3:-15}"; exit 0 ;;
  gone) await_state "${2:?locator}" hidden "${3:-15}"; exit 0 ;;
  click|dblclick|fill|select|check|uncheck|hover)
    case "${2:-}" in getBy*|locator\(*) await_state "$2" visible 15 ;; esac ;;
esac
case "${1:-}" in
  open)
    url="$URL"; [ -z "$PASSWORD" ] || url="http://x:$PASSWORD@localhost:$PORT"
    playwright-cli "-s=$RUN" open "$url/${2:-}" ;;
  shot) playwright-cli "-s=$RUN" screenshot "--filename=$EVIDENCE/${2:?name}.png" ;;
  *) playwright-cli "-s=$RUN" "$@" ;;
esac
