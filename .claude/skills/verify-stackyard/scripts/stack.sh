#!/usr/bin/env bash
# stack.sh RUN NAME [PORT]: writes a sample stack and prints its folder.
# The project is called RUN-NAME, which is how stop.sh finds what to remove.
. "$(dirname "$0")/lib.sh"; load "${1:-}"
NAME="${2:?name}"; HOST_PORT="${3:-}"
[[ "$NAME" =~ ^[a-z0-9-]+$ ]] || die "use lowercase letters, digits and dashes"
DIR="$WORK/stacks/$NAME/$RUN-$NAME"
[ ! -e "$DIR" ] || die "$DIR exists"
mkdir -p "$DIR"
[ -n "$HOST_PORT" ] || HOST_PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("",0)); print(s.getsockname()[1])')
cat > "$DIR/compose.yaml" <<Y
# Sample stack. This comment must survive every edit.
services:
  web:
    image: docker.io/library/busybox:1.36   # pinned
    command: httpd -f -p 80
    stop_grace_period: 0s

    ports:
      - "$HOST_PORT:80"  # public
    environment:
      GREETING: 'hello'
      # tuned by hand
      LEVEL: \${LEVEL:-3}
  worker:
    image: docker.io/library/busybox:1.36
    command: sh -c "while true; do echo tick; sleep 1; done"
    stop_grace_period: 0s
Y
echo "$DIR"
