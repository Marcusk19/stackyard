# Traefik labels

A container with Traefik labels shows the host names it answers on as links, and its other Traefik settings behind a button. Stackyard only reads labels, so no Traefik is needed to test the page.

## Sub-features

- `traefik-hosts` links each host name in the container row, with HTTPS when the router's labels turn on TLS.
- `traefik-settings` opens router, rule, entrypoints, TLS, middlewares, service port and network with the **Traefik** button.
- `traefik-off` says "Traefik off" and links nothing when `traefik.enable` is not true.
- `traefik-text` shows patterns, TCP names and the hosts of stopped containers as plain text.
- `traefik-secrets` never sends what a middleware contains, on the page or in the API.

## How to get to it (user POV)

- Open a stack, on the `Services` tab. Host names are next to the container's name.
- Choose `Traefik` or `Traefik off` at the right of the row.

## Driving it with playwright-cli

Run the steps in order, on Docker and on Podman.

```sh
RUN=$($S/start.sh --engine podman)
. "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"   # sets URL
DIR=$($S/stack.sh $RUN demo); ID=$($S/seed.sh $RUN demo)
cat > "$DIR/compose.yaml" <<'Y'
x-app: &app
  image: docker.io/library/busybox:1.36
  command: httpd -f -p 80
  stop_grace_period: 0s
services:
  blog:
    <<: *app
    labels:
      traefik.http.routers.blog.rule: Host(`blog.example.com`) && PathPrefix(`/news`)
  shop:
    <<: *app
    labels:
      traefik.enable: "true"
      traefik.http.routers.shop.rule: Host(`shop.example.com`) || HostRegexp(`^.+\.shop\.example\.com$$`)
      traefik.http.routers.shop.tls.certresolver: letsencrypt
      traefik.http.routers.shop.middlewares: login
      traefik.http.services.shop.loadbalancer.server.port: "80"
      traefik.http.middlewares.login.basicauth.users: me:not-for-the-page
  admin:
    <<: *app
    labels:
      traefik.enable: "false"
      traefik.http.routers.admin.rule: Host(`admin.example.com`)
  plain:
    <<: *app
Y
$S/ui.sh $RUN open "#/stack/$ID/services"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
```

- **Read the rows.** `blog` links to `http://blog.example.com/news` and `shop` to `https://shop.example.com/`. The pattern of `shop` is text. `admin` and `plain` have no links, and only `plain` has no Traefik button.

```sh
$S/ui.sh $RUN --raw eval "() => [...document.querySelectorAll('.container-row')].map(r => r.innerText.replace(/\n+/g, ' | ') + ' => ' + [...r.querySelectorAll('a')].map(a => a.href).join(' '))"
```

- **Open the settings.** `shop` shows its rule, "On, certificate from letsencrypt", "login" and "shop, port 80". `admin` says it is turned off. The logs stay closed.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Traefik settings: $RUN-demo-shop-1' })"
$S/ui.sh $RUN wait "getByText('On, certificate from letsencrypt')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Traefik settings: $RUN-demo-admin-1' })"
$S/ui.sh $RUN wait "getByText('so Traefik ignores this container')"
$S/ui.sh $RUN gone "locator('.console')" 1
$S/ui.sh $RUN shot traefik
```

- **Click around the link.** The rest of the row still opens the logs.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Logs: $RUN-demo-blog-1' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: 'blog' })"
```

- **Proof.** The engine has the labels the page shows. The secret is in the engine and not in the API, so the last line prints 0.

```sh
$S/engine.sh $RUN inspect demo shop .Config.Labels | grep traefik
curl -s "$URL/api/stacks" | grep -c not-for-the-page
$S/stop.sh $RUN
```

## Gotchas

- To compare with the real thing, run Traefik with `--api.insecure=true` next to the stack and read `/api/http/routers`. It fills in entrypoints and rules that the labels leave out, which the page calls "Traefik's default".
- Labels belong to the container, so a changed label shows only after a deploy.
- Traefik ignores case in label keys except for the first word: `Traefik.enable` makes it skip the container.
