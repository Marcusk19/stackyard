# Stackyard

A web dashboard for your compose stacks. Point it at folders that hold compose files, then edit, pull and redeploy from the browser.

It works with Docker Compose, `podman compose` and `nerdctl compose`. Stackyard finds the ones you have installed, and each stack can use a different one. Podman needs Docker's `docker-compose` installed to run compose files. The separate `podman-compose` tool is not supported.

## Run it

```sh
go build -o stackyard . && ./stackyard
```

Open http://localhost:8420, choose **Add stack** and pick a folder.

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8420` | Address to listen on |
| `-data` | your config directory | File that remembers which folders you added |
| `-stacks` | no limit | The folder every stack must be in. **Add stack** starts there, or in your home folder without the flag |

### Open it to your network

Anyone who can open Stackyard controls your containers, and through them the machine. It refuses to listen beyond localhost without a password:

```sh
STACKYARD_PASSWORD=... ./stackyard -listen 0.0.0.0:8420
```

The connection is plain HTTP, so put a TLS proxy in front of it on a network you do not trust. The proxy must pass on the `Host` header and set `X-Forwarded-Proto`, which Traefik does by itself.

### Log in

- **A login lasts 12 hours**, or until you choose **Log out** or restart Stackyard. Edits you have not saved stay on the page while you log in again. A running deploy goes on without you.
- **Scripts** can send the password with every API request instead, with any user name: `curl -u "x:$STACKYARD_PASSWORD" http://localhost:8420/api/stacks`.
- **Browsers must use the login page.** Stackyard ignores a password sent that way by a request with a `Sec-Fetch-Site` header or a User-Agent that starts with `Mozilla/`, so one a browser remembers from an old version's prompt cannot outlast **Log out**. This only tells browsers from scripts: it does not stop attackers, who still need the password.
- **Wrong passwords slow down.** After 5 in a row, Stackyard refuses every login from that address for 1 second, then 2, up to 30, even with the right password. It forgets them after a login that works, or 15 quiet minutes. Failed logins are in its log.
- **Behind a proxy, everyone shares one limit**, because the address a proxy reports can be forged. Someone who can reach the login page can therefore delay new logins and scripts by guessing all the time. Browsers that are already logged in keep working. Once 1,024 addresses have recent wrong guesses, new ones share one limit too, which keeps memory bounded.

## Run it as a container

For a homelab, next to the stacks it manages:

```sh
docker login ghcr.io -u YOUR_GITHUB_NAME    # the image is private
cp .env.example .env                        # set STACKS_DIR and STACKYARD_PASSWORD
docker compose up -d
```

You only need [compose.yaml](compose.yaml) and [.env.example](.env.example) on the server, not the whole repository. For the login, use a classic GitHub token with only the `read:packages` scope.

GitHub builds the image for amd64 and arm64 after every push to `main`, once the tests pass. A tag such as `v1.2.0` also publishes `1.2.0`. To build it yourself, run `docker build -t ghcr.io/marcusk19/stackyard:latest .`


- **`STACKS_DIR`** is the folder that holds your stacks. It is mounted at the same path inside the container, so `./data` in a compose file still means the folder on the host. Stackyard refuses stacks outside it.
- **The Docker socket** gives Stackyard full control of the machine. Keep it on your home network or behind a TLS proxy.
- **Podman:** set `DOCKER_SOCK` to the Podman socket. This setup has not been tested.
- **Private registries:** mount your login with `~/.docker/config.json:/root/.docker/config.json:ro`.
- **Updating Stackyard:** do it on the host with `docker compose pull && docker compose up -d`. It refuses to stop or redeploy the stack it runs in, because that would cut off its own job.

`/healthz` answers without a password, for uptime checks.

### Put it behind Traefik

If the server already runs Traefik v3 with the Docker provider, [compose.traefik.yaml](compose.traefik.yaml) gives Stackyard an HTTPS address that only the networks you list can open. Everyone else gets a 403 from Traefik, including containers on bridge networks. It is written for a Traefik that uses host networking. It needs Docker Compose 2.24.4 or newer: older versions keep the port open to your network without a warning.

1. Copy the file next to `compose.yaml` as `compose.override.yaml`. Compose reads it by itself.
2. Set these in `.env`. Without the first two, Compose stops with an error.

   ```sh
   STACKYARD_HOST=stackyard.example.com
   STACKYARD_ALLOWED_NETWORKS=192.168.1.0/24    # separate several with commas
   TRAEFIK_ENTRYPOINT=web-secure                # your TLS entrypoint, this is the default
   TRAEFIK_CERTRESOLVER=myresolver              # your certificate resolver, this is the default
   ```

3. Run `docker compose up -d`, then open `https://stackyard.example.com`.

The port is now open only on the server itself. When Traefik is down, use an SSH tunnel and open http://localhost:8420:

```sh
ssh -L 8420:127.0.0.1:8420 you@your-server
```

- **Traefik must see real client addresses.** Another proxy or NAT in front of it hides them: everyone then shares one address, so the list lets in all of them or none.
- **Tailscale** clients use `100.64.0.0/10`. Add it to let in your whole tailnet.
- **Keep the ranges narrow.** Docker gives containers addresses from `172.16.0.0/12` and `192.168.0.0/16`, so listing either of those whole lets containers in. A container that uses host networking has the server's own address, so it gets in if the server is in a listed network.

## How it behaves

- **Your files stay yours.** The form changes only the characters it needs, so comments and layout survive. Anything it cannot change safely, such as a value shared through a YAML anchor, is left to the YAML editor.
- **Saving checks first.** The compose tool validates the text, and a file that changed on disk is never overwritten without asking.
- **"Changes" means a deploy would do something.** Compose v2 tells Stackyard exactly which services changed. Other tools cannot, so Stackyard says "Files edited" when a file is newer than the container. After a change that matters to no container, such as a comment, that note stays until you pull and redeploy.
- **Pull and redeploy** is `pull`, then `up -d --remove-orphans`. It stops if a pull fails, so a bad tag never takes down what is running. For a single service it leaves orphans alone.
- **Deploy** is `up -d`. It lists containers the file no longer mentions, but keeps them.
- **Logs** stream live. Click a container to see its own.
- **Two stacks cannot share a project name** on one engine. Stackyard refuses to act on the second one, because it would replace the first one's containers.
- **With `-stacks`, stacks stay in that folder.** A stack's folder, its compose files and its `.env` must be inside it, also after following links. Stackyard does not read, change or run a stack that reaches outside, even one you added before you set the flag. It stays on the dashboard with the reason until you remove it. Files that a compose file pulls in itself, through `include`, `env_file` or `volumes`, are not checked.
- **Removing a stack** from the dashboard leaves its files and containers alone.

### Coming from `podman-compose`

Run `podman-compose down` in the stack's folder, then deploy it from Stackyard. Named volumes stay. Until then Stackyard refuses to act on the stack, because Compose would start a second copy of every container.

## Work on it

```sh
cd web && npm install && npm test && npm run build   # rebuilds web/dist, which is committed
go test ./...
```

| Package | Owns |
|---|---|
| `internal/stack` | Which folders are stacks, where they may be, and reading and writing their files |
| `internal/compose` | Command lines for each engine. The only place engines differ |
| `internal/jobs` | Background runs, one at a time per stack |
| `internal/server` | HTTP API, live updates and access rules |
| `web/src/yamledit.ts` | Form edits as text changes |
