# Details

- [Settings](#settings)
- [Logging in](#logging-in)
- [Running as a container](#running-as-a-container)
- [Put it behind Traefik](#put-it-behind-traefik)
- [How it behaves](#how-it-behaves)
- [Code layout](#code-layout)

## Settings

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8420` | Address to listen on |
| `-data` | your config directory | File that remembers which folders you added |
| `-stacks` | no limit | The folder every stack must be in. **Add stack** starts there, or in your home folder without the flag |

The password comes from the `STACKYARD_PASSWORD` environment variable. Without one, Stackyard refuses to listen beyond localhost:

```sh
STACKYARD_PASSWORD=... ./stackyard -listen 0.0.0.0:8420
```

The connection is plain HTTP, so put a TLS proxy in front of it on a network you do not trust. The proxy must pass on the `Host` header and set `X-Forwarded-Proto`, which Traefik does by itself.

`/healthz` answers without a password, for uptime checks.

## Logging in

- **A login lasts 12 hours**, or until you choose **Log out** or restart Stackyard. Edits you have not saved stay on the page while you log in again. A running deploy goes on without you.
- **Scripts** can send the password with every API request instead, with any user name: `curl -u "x:$STACKYARD_PASSWORD" http://localhost:8420/api/stacks`.
- **Browsers must use the login page.** Stackyard ignores a password sent that way by a request with a `Sec-Fetch-Site` header or a User-Agent that starts with `Mozilla/`, so one a browser remembers from an old version's prompt cannot outlast **Log out**. This only tells browsers from scripts: it does not stop attackers, who still need the password.
- **Wrong passwords slow down.** After 5 in a row, Stackyard refuses every login from that address for 1 second, then 2, up to 30, even with the right password. It forgets them after a login that works, or 15 quiet minutes. Failed logins are in its log.
- **Behind a proxy, everyone shares one limit**, because the address a proxy reports can be forged. Someone who can reach the login page can therefore delay new logins and scripts by guessing all the time. Browsers that are already logged in keep working. Once 1,024 addresses have recent wrong guesses, new ones share one limit too, which keeps memory bounded.

## Running as a container

The repository's [compose.yaml](../compose.yaml) is the example from the README with its settings in `.env`. Copy [.env.example](../.env.example) to `.env` next to it to use it.

- **The stacks folder** is mounted at the same path inside the container, so `./data` in a compose file still means the folder on the host. Stackyard refuses stacks outside it.
- **The Docker socket** gives Stackyard full control of the machine.
- **Podman:** mount the Podman socket in place of the Docker one, or set `DOCKER_SOCK` in `.env`. This setup has not been tested.
- **Private registries:** mount your login with `~/.docker/config.json:/root/.docker/config.json:ro`.
- **Updating:** Stackyard refuses to stop or redeploy the stack it runs in, because that would cut off its own job. Do it on the host.

GitHub builds the image for amd64 and arm64 after every push to `main`, once the tests pass. A tag such as `v1.2.0` also publishes `1.2.0`. To build it yourself, run `docker build -t ghcr.io/marcusk19/stackyard:latest .`

## Put it behind Traefik

If the server already runs Traefik v3 with the Docker provider, [compose.traefik.yaml](../compose.traefik.yaml) gives Stackyard an HTTPS address that only the networks you list can open. Everyone else gets a 403 from Traefik, including containers on bridge networks. It is written for a Traefik that uses host networking. It needs Docker Compose 2.24.4 or newer: older versions keep the port open to your network without a warning.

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
- **"Update available"** means the registry has a newer image under the service's tag than this machine, so pull and redeploy. Stackyard asks when you open a stack, at most every 6 hours (15 minutes after a failure), or when you choose **More**, then **Check for updates**. It compares digests and downloads nothing. It does not check images that are built, pinned to a digest or not deployed yet, or that `pull_policy` keeps from being pulled. Under the services it says what it could not check, and why.
- **Registry logins** for that check come from `~/.docker/config.json`. It cannot read a login that a credential helper keeps. When Stackyard runs in a container, it cannot reach a registry on the host's `localhost`.
- **While it pulls, a bar shows how far it is.** **Show log** opens the full output, and a failure opens it by itself. The bar shows a percentage with Docker Compose 2.30 or newer. Older versions and nerdctl do not report one, so there it only counts images.
- **Deploy** is `up -d`. It lists containers the file no longer mentions, but keeps them.
- **Logs** stream live. Click a container to see its own.
- **Traefik labels** show on the container that has them: its host names as links, and the rest under **Traefik**. A link uses HTTPS when the router's labels turn on TLS, and HTTP otherwise. Stackyard reads only the labels, not Traefik itself, so it cannot see defaults or routes set elsewhere. It names middlewares but does not show what is in them.
- **Two stacks cannot share a project name** on one engine. Stackyard refuses to act on the second one, because it would replace the first one's containers.
- **With `-stacks`, stacks stay in that folder.** A stack's folder, its compose files and its `.env` must be inside it, also after following links. Stackyard does not read, change or run a stack that reaches outside, even one you added before you set the flag. It stays on the dashboard with the reason until you remove it. Files that a compose file pulls in itself, through `include`, `env_file` or `volumes`, are not checked.
- **Images** shows what each engine's images take up, measured when you open the page or choose **Refresh**. The total counts layers that images share once. "Not used by any container" is the most that removing those images can free: often less, because the build cache can keep some layers. It can be more than Docker calls reclaimable, which leaves out layers that only unused images share. An image counts as used even if its container is stopped. nerdctl needs a version that has `nerdctl system df`.
- **Remove unused images** runs `image prune --all --force`. It removes images only. `system prune` would also delete stopped containers and unused networks, so a stack you stopped on purpose would lose its containers. Images of stopped containers stay, and so do volumes and the build cache. An image you pulled but have not deployed yet counts as unused. The dialog marks images that were built or loaded here as **Only here**, because they cannot be downloaded again. While images are being removed no stack job can start, and the other way round, because a deploy may have just pulled an image that no container uses yet. Commands you run outside Stackyard are not held back.
- **Removing a stack** from the dashboard leaves its files and containers alone.

### Coming from `podman-compose`

Stackyard does not support the separate `podman-compose` tool. Run `podman-compose down` in the stack's folder, then deploy it from Stackyard. Named volumes stay. Until then Stackyard refuses to act on the stack, because Compose would start a second copy of every container.

## Code layout

| Package | Owns |
|---|---|
| `internal/stack` | Which folders are stacks, where they may be, and reading and writing their files |
| `internal/compose` | Command lines for each engine. The only place engines differ |
| `internal/registry` | Asking registries which image a tag points at now |
| `internal/jobs` | Background runs, one at a time per stack |
| `internal/server` | HTTP API, live updates and access rules |
| `web/src/yamledit.ts` | Form edits as text changes |
