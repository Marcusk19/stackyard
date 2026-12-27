# Run as a container

Stackyard runs from its own image beside the stacks it manages, using the host's Docker socket.

## Sub-features

- `image-start` starts from `compose.yaml` and becomes healthy.
- `same-path` relative mounts in managed stacks still point at host folders.
- `self-guard` refuses to stop or redeploy the stack it runs in.
- `data-kept` remembers its stacks across a restart.

## How to get to it (user POV)

- Copy `.env.example` to `.env`, set `STACKS_DIR` and `STACKYARD_PASSWORD`, run `docker compose up -d`, and open port 8420.

## Driving it with playwright-cli

Start a normal docker run first. It gives you `$RUN`, the scratch folder and cleanup.

```sh
RUN=$($S/start.sh --engine docker); . "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"
BOX="$WORK/box"; PORT2=$(python3 -c 'import socket; s=socket.socket(); s.bind(("",0)); print(s.getsockname()[1])')
mkdir -p "$BOX/$RUN-side" "$BOX/$RUN-app/html"; echo from-host > "$BOX/$RUN-app/html/index.html"
docker build -q -t "stackyard:$RUN" .
sed "s#image: .*#image: stackyard:$RUN#" compose.yaml > "$BOX/$RUN-side/compose.yaml"
printf 'STACKS_DIR=%s\nSTACKYARD_PASSWORD=pw\nSTACKYARD_PORT=%s\n' "$BOX" "$PORT2" > "$BOX/$RUN-side/.env"
cat > "$BOX/$RUN-app/compose.yaml" <<'Y'
services:
  web:
    image: busybox:1.36
    command: httpd -f -p 80 -h /www
    stop_grace_period: 0s
    volumes: ["./html:/www"]
Y
docker compose --project-directory "$BOX/$RUN-side" up -d --wait
```

- **Healthy.** The last command exits 0, which needs the health check to pass. `curl -s -o /dev/null -w '%{http_code}' localhost:$PORT2/api/stacks` prints `401`.
- **Add both stacks.** The API answers with an `id` for each:

```sh
api() { curl -s -u x:pw -H 'Content-Type: application/json' "$@"; }
APP=$(api -d "{\"engine\":\"docker\",\"dir\":\"$BOX/$RUN-app\"}" localhost:$PORT2/api/stacks | jq -r .id)
SIDE=$(api -d "{\"engine\":\"docker\",\"dir\":\"$BOX/$RUN-side\"}" localhost:$PORT2/api/stacks | jq -r .id)
```

- **Deploy a neighbor.** The panel says `Deployed`:

```sh
$S/ui.sh $RUN open; $S/ui.sh $RUN goto "http://localhost:$PORT2/#/stack/$APP/services"
$S/ui.sh $RUN login pw
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
```

- **It protects itself.** A red notice starts with `Stackyard itself runs in this stack`:

```sh
$S/ui.sh $RUN goto "http://localhost:$PORT2/#/stack/$SIDE/services"
$S/ui.sh $RUN click "getByRole('button', { name: 'Pull and redeploy' }).first()"
$S/ui.sh $RUN wait "getByText('Stackyard itself runs in this stack')"
$S/ui.sh $RUN shot self-guard
```

- **Data survives.** `docker compose --project-directory "$BOX/$RUN-side" restart`, then `api --retry 20 --retry-all-errors --retry-delay 1 localhost:$PORT2/api/stacks | jq '.stacks | length'` prints `2`.
- **Proof.** Ask Docker, not Stackyard. The first prints `from-host`, the second still lists the side container:

```sh
docker exec "$RUN-app-web-1" cat /www/index.html
docker ps --filter "label=com.docker.compose.project=$RUN-side" --format '{{.Names}} {{.Status}}'
```

- **Clean up.** `stop.sh` does not know about the image and the volume:

```sh
docker compose --project-directory "$BOX/$RUN-side" down -v; $S/stop.sh $RUN; docker rmi "stackyard:$RUN"
```

## Gotchas

- `scripts/smoke-image.sh IMAGE` covers most of this through the API, and CI runs it on Linux. It does not open the page.
- The image is built from the committed `web/dist`. If `start.sh` warns that it is out of date, the image shows the old page.
- A folder outside `STACKS_DIR` is invisible inside the container. A stack whose containers came from such a folder shows `Name in use`.
- Mounting `STACKS_DIR` at a different path inside the container breaks relative mounts without an error.
- The image has only Docker Compose. Podman through its socket has not been tested.
