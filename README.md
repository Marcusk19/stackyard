# Stackyard

A web dashboard for your compose stacks. Edit, deploy and update them from the browser, while your files stay ordinary compose files on disk.

![Stackyard showing a running stack, the host names and Traefik settings of a container, and an available image update](docs/screenshot.png)

- **See what is running**, and what has changed since the last deploy.
- **Edit with a form or as YAML.** Your comments and layout survive.
- **Pull and redeploy** a whole stack or one service.
- **Follow the logs** of any container, live.

It works with Docker Compose, `podman compose` and `nerdctl compose`, and each stack can use a different one.

## Made for Traefik

Already route your containers with Traefik labels? Stackyard reads them, with nothing to set up:

- **Host names are links.** See where each container answers, and open it with a click.
- **Settings at a glance.** Rule, entrypoints, TLS, certificate resolver, middlewares and port, without digging through YAML.
- **No password hashes on show.** This view names middlewares, but leaves out what is in them.

Stackyard can also run [behind Traefik](docs/details.md#put-it-behind-traefik) itself.

## Get started

Save this as `compose.yaml` on your server. Change `/opt/stacks` to the folder that holds your stacks, in all three places:

```yaml
services:
  stackyard:
    image: ghcr.io/marcusk19/stackyard:latest
    restart: unless-stopped
    init: true
    stop_grace_period: 2m # lets a running deploy finish
    ports:
      - "8420:8420"
    environment:
      STACKYARD_PASSWORD: ${STACKYARD_PASSWORD:?Set it in .env}
    command: ["-stacks", "/opt/stacks"]
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /opt/stacks:/opt/stacks # same path on both sides
      - data:/data

volumes:
  data:
```

Then choose a password and start it:

```sh
echo "STACKYARD_PASSWORD=$(openssl rand -hex 24)" > .env
docker compose up -d
```

Open `http://your-server:8420`, log in with the password from `.env`, and choose **Add stack**.

To update Stackyard, run `docker compose pull && docker compose up -d` on the server. It cannot redeploy itself.

## Keep it safe

**Anyone who can log in controls your containers, and through them the whole machine.**

- Use a long random password, like the one above.
- Keep Stackyard on your home network or a VPN, not on the open internet.
- The connection is plain HTTP. For HTTPS, put it [behind Traefik](docs/details.md#put-it-behind-traefik) or another proxy.

## Run it without a container

You need Go and a compose tool. Podman also needs Docker's `docker-compose`.

```sh
go build -o stackyard . && ./stackyard
```

Open http://localhost:8420. This only listens on your own machine, so it needs no password.

## More

[Details](docs/details.md) covers settings, logins and scripts, Traefik, Podman, and exactly what each button does.

To work on Stackyard itself:

```sh
cd web && npm install && npm test && npm run build    # commit the rebuilt web/dist
go test ./...
```

## License

[MIT](LICENSE)
