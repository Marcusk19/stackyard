#!/usr/bin/env bash
# check-map.sh: every feature file has the four sections and is in the index.
. "$(dirname "$0")/lib.sh"
bad=0; want="Sub-features|How to get to it (user POV)|Driving it with playwright-cli|Gotchas"
for f in "$SKILL_DIR"/features/*.md; do
  n=$(basename "$f"); [ "$n" = README.md ] && continue
  got=$(grep '^## ' "$f" | sed 's/^## //' | paste -sd'|' -)
  [ "$got" = "$want" ] || { echo "$n: sections are '$got'"; bad=1; }
  grep -q "($n)" "$SKILL_DIR/features/README.md" || { echo "$n: missing from features/README.md"; bad=1; }
done
while IFS= read -r n; do [ -f "$SKILL_DIR/features/$n" ] || { echo "index lists $n, which does not exist"; bad=1; }; done < <(grep -oE '\([a-z-]+\.md\)' "$SKILL_DIR/features/README.md" | tr -d '()')
[ $bad = 0 ] && echo "feature map ok"; exit $bad
