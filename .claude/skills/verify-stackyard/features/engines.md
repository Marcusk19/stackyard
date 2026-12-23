# Engines

Stackyard finds the installed compose tools when it starts, and each stack picks the one it runs with.

## Sub-features

- `engine-detect` lists the tools that answered at start: Docker, Podman, nerdctl. Podman is left out when `podman compose` would run `podman-compose`.
- `engine-switch` changes a stack's engine with **Run with** on the stack page.
- `engine-lock` disables **Run with** while a job runs.
- `engine-unreachable` says so on the page when an engine does not answer, while stacks on other engines keep working.
- `engine-back` updates the page by itself when the engine answers again.
- `engine-missing` keeps a stack whose engine was not found at start, and shows it as `(missing)`.
- `engine-docker-host` keeps `DOCKER_HOST` and `DOCKER_CONTEXT` for Docker only, so they never redirect a Podman stack.
- `engine-podman-compose` refuses to act on containers that `podman-compose` made, and says how to move the stack over.

## How to get to it (user POV)

- **Run with** at the right of the tabs on a stack page. It is there when Stackyard found more than one engine, or when the stack's own engine is missing.
- The **Engine** column of the **All stacks** table.
- The terminal Stackyard was started in prints `Engines: …`.
- The **Add stack** dialog also asks for an engine.

## Driving it with playwright-cli

Preconditions: Docker and Podman are installed and run. The last steps also need `podman-compose`. Without it they are inconclusive. Run from the repository root in one shell.

Never stop an engine to test this. Give Stackyard a socket link of your own to Podman, and remove the link instead. The engine and everything else on the machine stay up.

```sh
S=.claude/skills/verify-stackyard/scripts
LINK=$(mktemp -u "${TMPDIR:-/tmp}/syv-XXXXXX")
SOCKET=$(podman machine inspect --format '{{.ConnectionInfo.PodmanSocket.Path}}')
ln -s "$SOCKET" "$LINK"
RUN=$(CONTAINER_HOST=unix://$LINK $S/start.sh --engine podman)
. "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"   # sets URL, WORK
E=~/.local/state/stackyard-verify/evidence/$RUN
ID=$($S/seed.sh $RUN demo)
DOCK=$($S/seed.sh $RUN dock docker)
DIR="$WORK/stacks/demo/$RUN-demo"
title() { echo "locator('.console header strong', { hasText: /^$1/ })"; }
status() { echo "locator('.page-head').getByText('$1', { exact: true })"; }
go() { $S/ui.sh $RUN click "getByRole('navigation').getByRole('link', { name: '$RUN-$1' })"; $S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-$1' })"; }
deploy() { $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; $S/ui.sh $RUN wait "$(title 'Deployed: the whole stack')" 60; }
```

- **See what was detected.** The server log, the API and the picker agree. The options are `Docker` and `Podman`.

  ```sh
  grep Engines "$E/server.log"
  curl -s "$URL/api/stacks" | jq -c .engines
  $S/ui.sh $RUN open "#/stack/$ID/services"
  $S/ui.sh $RUN wait "getByLabel('Run with')"
  $S/ui.sh $RUN --raw eval "() => [...document.querySelectorAll('.engine option')].map(o => o.text)"
  ```

- **Compare the command lines.** Deploy one stack with each engine. The first line in the panel is `podman compose --project-directory … up -d` or `docker compose --project-directory … up -d`.

  ```sh
  for name in demo dock; do
    go $name; deploy
    $S/ui.sh $RUN --raw eval "() => document.querySelector('.console pre').innerText.split('\n')[0]"
    $S/ui.sh $RUN wait "$(status Running)"
  done
  podman ps --filter label=com.docker.compose.project=$RUN-demo --format '{{.Names}}'
  docker ps --filter label=com.docker.compose.project=$RUN-dock --format '{{.Names}}'
  ```

- **Compare change detection.** Edit the file outside the app. With `Podman` only the edited service gets a badge, `Config changed`.

  ```sh
  go demo
  sed -i.bak 's/hello/bonjour/' "$DIR/compose.yaml"
  $S/ui.sh $RUN reload
  $S/ui.sh $RUN wait "getByText('Config changed')"
  $S/ui.sh $RUN --raw eval "() => [...document.querySelectorAll('.service-head')].map(h => h.innerText.split('\n').slice(0, 3).join(' | '))"
  ```

- **Switch to an engine that does not share containers.** With `Docker` the stack says `Not deployed`. The Podman containers keep running. The choice is saved at once.

  ```sh
  $S/ui.sh $RUN select "getByLabel('Run with')" docker
  $S/ui.sh $RUN wait "$(status 'Not deployed')"
  $S/ui.sh $RUN shot switched-docker
  jq -r --arg id $ID '.[] | select(.id == $id) | .engine' "$WORK/stacks.json"     # docker
  podman ps --filter label=com.docker.compose.project=$RUN-demo --format '{{.Names}} {{.Status}}'
  $S/ui.sh $RUN select "getByLabel('Run with')" podman
  $S/ui.sh $RUN wait "$(status Running)"
  ```

- **Try to switch during a job.** The picker is disabled until the job ends.

  ```sh
  sed -i.bak '$ s/0s/15s/' "$DIR/compose.yaml"
  deploy
  $S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Stop', exact: true })"
  $S/ui.sh $RUN wait "locator('.engine select:disabled')" 5
  $S/ui.sh $RUN wait "$(title Stopped)" 40
  $S/ui.sh $RUN wait "locator('.engine select:enabled')" 5
  deploy
  ```

- **Lose the engine.** Remove the link. Without a reload the stack says `Engine unreachable`, not `Config error`, although `podman compose` cannot even read the file now. No services are listed.

  ```sh
  go demo
  rm "$LINK"
  $S/ui.sh $RUN wait "$(status 'Engine unreachable')" 20
  $S/ui.sh $RUN wait "getByText('The container engine did not answer.')"
  $S/ui.sh $RUN gone "getByText('The compose tool rejects these files.')" 1
  $S/ui.sh $RUN shot unreachable-podman
  ```

- **Use the rest of the app meanwhile.** The Docker stack redeploys as usual.

  ```sh
  go dock
  $S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
  $S/ui.sh $RUN wait "$(title 'Redeployed: the whole stack')" 60
  docker ps --filter label=com.docker.compose.project=$RUN-dock --format '{{.Names}} {{.Status}}'
  ```

- **Get the engine back.** Put the link back. The page returns to `Running` within seconds, without a reload.

  ```sh
  go demo
  ln -s "$SOCKET" "$LINK"
  $S/ui.sh $RUN wait "$(status Running)" 20
  ```

- **Start while the engine is down.** Run a second copy of the same build on the same data while the link is gone. It lists no `Podman`. The stack shows `podman (missing)` in **Run with** and says `podman did not answer when Stackyard started. Install or start it, then restart Stackyard.` Putting the link back and reloading does not help. Only a restart of Stackyard does.

  ```sh
  rm "$LINK"
  PORT2=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  CONTAINER_HOST=unix://$LINK "$WORK/stackyard" -listen 127.0.0.1:$PORT2 -data "$WORK/stacks.json" >"$E/second.log" 2>&1 &
  SECOND=$!
  curl -s -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "http://localhost:$PORT2/"
  grep Engines "$E/second.log"     # Docker
  $S/ui.sh $RUN goto "http://localhost:$PORT2/#/stack/$ID/services"
  $S/ui.sh $RUN wait "getByText('podman did not answer when Stackyard started.')"
  $S/ui.sh $RUN shot engine-missing
  ln -s "$SOCKET" "$LINK"
  $S/ui.sh $RUN reload
  $S/ui.sh $RUN wait "getByText('podman did not answer when Stackyard started.')"
  kill $SECOND
  ```

- **Come back to the first server.** Through all of this the engine kept every container of the `demo` stack. The page says `Running` and Podman lists both containers.

  ```sh
  $S/ui.sh $RUN goto "$URL/#/stack/$ID/services"
  $S/ui.sh $RUN wait "$(status Running)" 20
  $S/ui.sh $RUN shot kept-containers
  $S/engine.sh $RUN ps demo
  $S/stop.sh $RUN
  rm "$LINK"
  ```

- **Lose Docker instead.** Start with a `DOCKER_HOST` that leads nowhere. The Docker stack says `Engine unreachable` and `State unknown.` The Podman stack deploys as usual.

  ```sh
  RUN=$(DOCKER_HOST=unix:///nonexistent.sock $S/start.sh --engine podman)
  . "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"
  $S/seed.sh $RUN demo; DOCK=$($S/seed.sh $RUN dock docker)
  $S/ui.sh $RUN open "#/stack/$DOCK/services"
  $S/ui.sh $RUN wait "$(status 'Engine unreachable')"
  $S/ui.sh $RUN wait "getByText('State unknown.')"
  $S/ui.sh $RUN shot unreachable-docker
  go demo; deploy
  $S/engine.sh $RUN ps demo
  $S/stop.sh $RUN
  ```

- **Proof.** Point `DOCKER_HOST` and `DOCKER_CONTEXT` at the real Docker and deploy a Podman stack. The panel says `Deployed`, the page says `Running`, Podman lists two containers and Docker lists none.

  ```sh
  RUN=$(DOCKER_HOST=$(docker context inspect --format '{{.Endpoints.docker.Host}}') DOCKER_CONTEXT=$(docker context show) $S/start.sh --engine podman)
  . "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"
  ID=$($S/seed.sh $RUN demo)
  $S/ui.sh $RUN open "#/stack/$ID/services"
  deploy
  $S/ui.sh $RUN wait "$(status Running)"
  $S/ui.sh $RUN shot proof-docker-host
  podman ps --filter label=com.docker.compose.project=$RUN-demo --format '{{.Names}} {{.Status}}'
  docker ps -a --filter label=com.docker.compose.project=$RUN-demo --format '{{.Names}}' | wc -l     # 0
  $S/stop.sh $RUN
  ```

- **Bring a stack over from `podman-compose`.** The page shows the container it made. `Deploy` is refused with "This stack still has containers made by podman-compose", and `podman ps` still lists only `…_web_1` and `…_worker_1`. After `podman-compose down`, `Deploy` works and lists only `…-web-1` and `…-worker-1`.

  ```sh
  RUN=$($S/start.sh --engine podman)
  . "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"
  DIR=$($S/stack.sh $RUN old); ID=$($S/seed.sh $RUN old)
  (cd "$DIR" && podman-compose up -d)
  $S/ui.sh $RUN open "#/stack/$ID/services"
  $S/ui.sh $RUN wait "locator('.container-row', { hasText: '$RUN-old_web_1' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "getByText('This stack still has containers made by podman-compose')"
  $S/ui.sh $RUN shot podman-compose-refused
  $S/engine.sh $RUN ps old
  (cd "$DIR" && podman-compose down)
  deploy
  $S/engine.sh $RUN ps old
  ```

- **Proof that it is not used behind the scenes.** Run a second copy where `podman compose` would use `podman-compose`. Its log says "Podman is not offered" and lists no Podman. A stack that was saved with the old choice says "Stackyard no longer supports podman-compose" and gets a working page after choosing another engine.

  ```sh
  E=~/.local/state/stackyard-verify/evidence/$RUN
  jq 'map(.engine = "podman-compose")' "$WORK/stacks.json" > "$WORK/old-stacks.json"
  PORT2=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  PODMAN_COMPOSE_PROVIDER=podman-compose "$WORK/stackyard" -listen 127.0.0.1:$PORT2 -data "$WORK/old-stacks.json" >"$E/provider.log" 2>&1 &
  SECOND=$!
  curl -s -o /dev/null --retry 30 --retry-delay 1 --retry-connrefused "http://localhost:$PORT2/"
  cat "$E/provider.log"
  curl -s "http://localhost:$PORT2/api/stacks" | jq -c '[.engines[].id]'
  $S/ui.sh $RUN goto "http://localhost:$PORT2/#/stack/$ID/services"
  $S/ui.sh $RUN wait "getByText('Stackyard no longer supports podman-compose')"
  $S/ui.sh $RUN shot podman-compose-saved
  $S/ui.sh $RUN select "getByLabel('Run with')" docker
  $S/ui.sh $RUN wait "$(status 'Not deployed')"
  kill $SECOND
  $S/stop.sh $RUN
  ```

## Gotchas

- Set `DOCKER_HOST` only for `start.sh`, as above. `stop.sh` and `docker` in your shell need to reach the real Docker.
- Podman on a Mac is reached over SSH, which drops connections when many commands run at once. It shows as `ssh: handshake failed: EOF` in a red notice, or as a `Config error` that goes away by itself. Starting with `CONTAINER_HOST` on the socket, as above, avoids SSH. Do not run two Podman instances at the same time.
- Switching engines does not move anything. If you deploy with Docker after Podman, both copies run. Take the stack down first. `stop.sh` cleans up in every engine.
- `podman machine inspect` exists only where Podman runs in a virtual machine. On Linux, link to the socket of `podman system service` instead. That was not tried.
