# Shared by the other scripts. Not run directly.
set -euo pipefail
SKILL_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
REPO=$(cd "$SKILL_DIR/../../.." && pwd)
SCRATCH_ROOT="${TMPDIR:-/tmp}"; SCRATCH_ROOT="${SCRATCH_ROOT%/}/stackyard-verify"
EVIDENCE_ROOT="${STACKYARD_EVIDENCE_ROOT:-$HOME/.local/state/stackyard-verify/evidence}"

die() { echo "error: $*" >&2; exit 2; }

# load RUN: reads the run's instance.env.
load() {
  [[ "${1:-}" =~ ^syv-[0-9a-f]{6}$ ]] || die "expected a run ID such as syv-1a2b3c"
  local f="$SCRATCH_ROOT/$1/instance.env"
  [ -f "$f" ] || die "no instance $1 (looked for $f)"
  # shellcheck disable=SC1090
  . "$f"
}

cli_for() { case "$1" in docker) echo docker ;; podman|podman-compose) echo podman ;; nerdctl) echo nerdctl ;; *) die "unknown engine $1" ;; esac; }
reachable() { "$1" ps -q >/dev/null 2>&1; }
proc_start() { ps -o lstart= -p "$1" 2>/dev/null | sed 's/  */ /g;s/^ //;s/ $//'; }

# Everything the running build depends on, tracked or not.
source_files() { git -C "$REPO" ls-files -co --exclude-standard -- '*.go' go.mod go.sum web ':!web/dist'; }
fingerprint() { (cd "$REPO" && source_files | LC_ALL=C sort | while IFS= read -r f; do [ -f "$f" ] && shasum "$f"; done) | shasum | cut -c1-16; }
