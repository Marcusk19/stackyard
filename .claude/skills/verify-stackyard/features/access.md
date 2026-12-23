# Access

Whoever can open Stackyard controls the containers, so it only answers this machine unless a password is set, and it refuses requests that come from other websites.

## Sub-features

- `access-password` answers 401 to everything until the right password is sent.
- `access-page` works as usual in the browser once the password is given, live updates and logs included.
- `access-listen` refuses to start on a network address without a password.
- `access-host` answers 403 to a request that uses an unknown host name, when there is no password.
- `access-origin` answers 403 to a write that comes from another website, with or without a password.

## How to get to it (user POV)

- Start Stackyard with `STACKYARD_PASSWORD` set. The browser asks for a user name and a password. Any user name works.
- Start it with `-listen 0.0.0.0:8420` to open it to the network. Without a password it prints why not and exits.
- Open it at `http://localhost:…`. Another name for the same machine is refused unless a password is set.

## Driving it with playwright-cli

Preconditions: run from the repository root in one shell. The rejections are checked with `curl`, because a browser hides status codes and will not send a foreign `Host`.

```sh
S=.claude/skills/verify-stackyard/scripts
RUN=$($S/start.sh --engine podman --password s3cret)
. "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"   # sets URL, WORK, PORT
ID=$($S/seed.sh $RUN demo)
code() { curl -s -o /dev/null --max-time 10 -w '%{http_code}\n' "$@"; }
```

- **No password.** The page, the API and the event stream all print `401`. The answer has a `Www-Authenticate: Basic` header, which is what makes a browser ask.

  ```sh
  for path in / /app.js /api/stacks /api/events "/api/stacks/$ID"; do code "$URL$path"; done
  curl -si "$URL/" | grep -i www-authenticate
  curl -s "$URL/api/stacks"     # {"error":"Wrong or missing password."}
  ```

- **Wrong password.** Reads and writes print `401`. The password in place of the user name also prints `401`.

  ```sh
  code -u x:wrong "$URL/api/stacks"
  code -u x:wrong -d '{"action":"deploy"}' "$URL/api/stacks/$ID/job"
  code -u s3cret: "$URL/api/stacks"
  ```

- **Right password.** Any user name prints `200`.

  ```sh
  code -u x:s3cret "$URL/api/stacks"
  code -u anyone:s3cret "$URL/api/stacks"
  ```

- **Use the page.** `open` goes to `http://x:s3cret@localhost:…`. Deploy and read live logs, which covers normal requests and streams.

  ```sh
  $S/ui.sh $RUN open "#/stack/$ID/services"
  $S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
  $S/ui.sh $RUN click "locator('.container-row', { hasText: '$RUN-demo-worker-1' }).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'tick' })"
  $S/ui.sh $RUN shot password-page
  $S/engine.sh $RUN ps demo
  ```

- **See a live update.** Stop a container outside the app. The page says `Partly running 1 of 2` without a reload. Then load the page at its plain address, which is what a person sees after answering the browser's prompt. It works the same, and **Deploy** brings the container back.

  ```sh
  podman stop -t 0 $RUN-demo-worker-1
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Partly running 1 of 2')"
  $S/ui.sh $RUN shot password-live-update
  $S/ui.sh $RUN goto "$URL/#/stack/$ID/services"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Running', { exact: true })"
  $S/engine.sh $RUN ps demo
  ```

- **Write from another website.** Both print `403`, even with the right password. The first also prints `Requests from other sites are not allowed.` The same write from Stackyard's own address prints `202`.

  ```sh
  curl -s -w ' %{http_code}\n' -u x:s3cret -H 'Origin: http://evil.example' -d '{"action":"stop"}' "$URL/api/stacks/$ID/job"
  code -u x:s3cret -H 'Sec-Fetch-Site: cross-site' -d '{"action":"stop"}' "$URL/api/stacks/$ID/job"
  $S/engine.sh $RUN ps demo     # still up: nothing was stopped
  code -u x:s3cret -H "Origin: $URL" -d '{"action":"restart"}' "$URL/api/stacks/$ID/job"
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Running', { exact: true })" 30
  ```

- **Refuse to listen beyond localhost.** Run the built server without a password on every address. Each try prints `Set STACKYARD_PASSWORD to listen on …` and `exit 1`, and nothing answers on the port. Never try this with a password: that would open the user's containers to the network.

  ```sh
  PORT2=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])')
  for address in 0.0.0.0 "" "[::]"; do
    env -u STACKYARD_PASSWORD "$WORK/stackyard" -listen "$address:$PORT2" -data "$WORK/refused.json"; echo "exit $?"
  done
  code "http://localhost:$PORT2/"     # 000: no server
  $S/stop.sh $RUN
  ```

- **Unknown host name.** This needs a server without a password. `localhost` and `127.0.0.1` print `200`. Any other name prints `403` and `Open Stackyard at localhost, or set a password to use another address.`

  ```sh
  RUN=$($S/start.sh --engine podman)
  . "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"
  ID=$($S/seed.sh $RUN demo)
  code "$URL/api/stacks"
  code "http://127.0.0.1:$PORT/api/stacks"
  code -H 'Host: evil.example' "$URL/"
  curl -s -w ' %{http_code}\n' -H "Host: evil.example:$PORT" "$URL/api/stacks"
  ```

- **Proof.** Try to remove the stack as another website and under another name. Both print `403`. The API, the saved file and the page still have the stack.

  ```sh
  code -X DELETE -H 'Origin: http://evil.example' "$URL/api/stacks/$ID"
  code -X DELETE -H 'Host: evil.example' "$URL/api/stacks/$ID"
  curl -s "$URL/api/stacks" | jq -r '.stacks[].name'
  jq -r '.[].id' "$WORK/stacks.json"; echo "$ID"
  $S/ui.sh $RUN open
  $S/ui.sh $RUN wait "getByRole('row', { name: '$RUN-demo' })"
  $S/ui.sh $RUN shot proof-access
  $S/stop.sh $RUN
  ```

## Gotchas

- With a password set, the host name is not checked any more: `Host: evil.example` with the right password prints `200`. That is intended, so that other addresses work.
- Reads are never refused for coming from another website. Only the password and host checks apply to them.
- `curl -d` sends a write without an `Origin`, which is allowed. A check for cross-site writes must set the header itself.
- `seed.sh` and `doctor.sh` send the password for you.
