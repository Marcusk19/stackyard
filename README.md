# Stackyard

A web dashboard for your compose stacks. Point it at folders that hold compose files, then edit, pull and redeploy from the browser.

It works with Docker Compose, `podman compose`, `podman-compose` and `nerdctl compose`. Stackyard finds the ones you have installed, and each stack can use a different one.

## Run it

```sh
go build -o stackyard . && ./stackyard
```

Open http://localhost:8420, choose **Add stack** and pick a folder.

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `127.0.0.1:8420` | Address to listen on |
| `-data` | your config directory | File that remembers which folders you added |

### Open it to your network

Anyone who can open Stackyard controls your containers, and through them the machine. It refuses to listen beyond localhost without a password:

```sh
STACKYARD_PASSWORD=... ./stackyard -listen 0.0.0.0:8420
```

Any user name works. The connection is plain HTTP, so put a TLS proxy in front of it on a network you do not trust.

## How it behaves

- **Your files stay yours.** The form changes only the characters it needs, so comments and layout survive. Anything it cannot change safely, such as a value shared through a YAML anchor, is left to the YAML editor.
- **Saving checks first.** The compose tool validates the text, and a file that changed on disk is never overwritten without asking.
- **"Changes" means a deploy would do something.** Compose v2 tells Stackyard exactly which services changed. Other tools cannot, so Stackyard says "Files edited" when a file is newer than the container.
- **Pull and redeploy** fetches images first and stops if one fails, so a bad tag never takes down what is running.
- **Two stacks cannot share a project name** on one engine. Stackyard refuses to act on the second one, because it would replace the first one's containers.
- **Removing a stack** from the dashboard leaves its files and containers alone.

### Limits of `podman-compose`

- It checks YAML syntax but not key names, so a typo such as `imagex:` passes the check.
- Redeploying one service also recreates the services it depends on.

If you have both, `podman compose` with Docker's compose provider has neither limit.

## Work on it

```sh
cd web && npm install && npm test && npm run build   # rebuilds web/dist, which is committed
go test ./...
```

| Package | Owns |
|---|---|
| `internal/stack` | Which folders are stacks, and reading and writing their files |
| `internal/compose` | Command lines for each engine. The only place engines differ |
| `internal/jobs` | Background runs, one at a time per stack |
| `internal/server` | HTTP API, live updates and access rules |
| `web/src/yamledit.ts` | Form edits as text changes |
