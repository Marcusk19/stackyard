# Access

Whoever can open Stackyard controls the containers, so it only answers this machine unless a password is set, and it refuses requests that come from other websites.

## Sub-features

- `access-password` answers 401 to everything under `/api` until there is a login. Only the page itself is open, which holds no data.
- `access-login` shows a login page, and works as usual after it, live updates and logs included.
- `access-expiry` covers the page with the login when the session ends, and keeps unsaved edits.
- `access-logout` ends the session on the server and in every tab, but not a running job.
- `access-guessing` makes an address wait after 5 wrong passwords, and logs them.
- `access-listen` refuses to start on a network address without a password.
- `access-host` answers 403 to a request that uses an unknown host name, when there is no password.
- `access-origin` answers 403 to a write that comes from another website, with or without a password.

## How to get to it (user POV)

- Start Stackyard with `STACKYARD_PASSWORD` set. The page asks for the password. **Log out** is at the top of the stack list.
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

- **No password.** The page and its script print `200`. The API and the event stream print `401`. No answer has a `Www-Authenticate` header, because that makes a browser show its own prompt.

  ```sh
  for path in / /app.js /api/stacks /api/events "/api/stacks/$ID"; do code "$URL$path"; done
  curl -si "$URL/api/stacks" | grep -i www-authenticate     # nothing
  curl -s "$URL/api/stacks"     # {"error":"Wrong or missing password."}
  ```

- **Wrong password.** Reads and writes print `401`. The password in place of the user name also prints `401`.

  ```sh
  code -u x:wrong "$URL/api/stacks"
  code -u x:wrong -d '{"action":"deploy"}' "$URL/api/stacks/$ID/job"
  code -u s3cret: "$URL/api/stacks"
  ```

- **Right password in a script.** Any user name prints `200`. The same request as a browser sends it prints `401`, and the log stays empty, because browsers must log in on the page.

  ```sh
  code -u x:s3cret "$URL/api/stacks"
  code -u anyone:s3cret "$URL/api/stacks"
  code -u x:s3cret -H 'Sec-Fetch-Site: same-origin' "$URL/api/stacks"
  code -u x:s3cret -A 'Mozilla/5.0 (X11; Linux x86_64)' "$URL/api/stacks"
  ```

- **Log in.** The password box has the focus. A wrong password says `Wrong password.` After the right one, deploy and read live logs, which covers normal requests and streams.

  ```sh
  $S/ui.sh $RUN open "#/stack/$ID/services"
  $S/ui.sh $RUN fill "getByLabel('Password')" wrong --submit
  $S/ui.sh $RUN wait "getByRole('alert').getByText('Wrong password.')"
  $S/ui.sh $RUN login
  $S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
  $S/ui.sh $RUN click "getByRole('button', { name: 'Logs: $RUN-demo-worker-1' })"
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'tick' })"
  $S/ui.sh $RUN shot password-page
  $S/engine.sh $RUN ps demo
  ```

- **See a live update.** Stop a container outside the app. The page says `Partly running 1 of 2` without a reload. **Deploy** brings it back.

  ```sh
  podman stop -t 0 $RUN-demo-worker-1
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Partly running 1 of 2')"
  $S/ui.sh $RUN shot password-live-update
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Running', { exact: true })" 60
  $S/engine.sh $RUN ps demo
  ```

- **Lose the session while editing.** Log out in a second tab. The first tab says `Your session ended` within a few seconds. After logging in, the edit is still there and live updates work. A server restart does the same: stop `$PID`, start `$WORK/stackyard` with the same port and data, and put the new `PID` and `PID_START` in `instance.env`.

  ```sh
  $S/ui.sh $RUN goto "$URL/#/stack/$ID/configure"
  $S/ui.sh $RUN fill "getByLabel('GREETING value')" bonjour
  $S/ui.sh $RUN tab-new "$URL/"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Log out' })"
  $S/ui.sh $RUN wait "getByLabel('Password')"
  $S/ui.sh $RUN tab-select 0
  $S/ui.sh $RUN wait "getByText('Your session ended')"
  $S/ui.sh $RUN login
  $S/ui.sh $RUN wait "getByText('Unsaved: compose.yaml')"
  podman stop -t 0 $RUN-demo-web-1
  $S/ui.sh $RUN wait "locator('.page-head').getByText('Partly running 1 of 2')"
  podman start $RUN-demo-web-1
  ```

- **Log out.** With unsaved edits it asks first, and **Cancel** keeps them. A new volume that is filled in but not added yet counts as an unsaved edit, here and when leaving the page. The page takes no input until the server answers. If logging out fails, the page and its edits come back with the error. If Stackyard was restarted without a password meanwhile, the page stays open and **Log out** goes away. A copy of the cookie prints `200` before and `401` after.

  ```sh
  COOKIE=$($S/ui.sh $RUN cookie-list | grep -o 'stackyard=[^ ]*'); code -b "$COOKIE" "$URL/api/stacks"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Log out' })"
  $S/ui.sh $RUN wait "getByText('Log out without saving?')"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Log out and lose edits' })"
  $S/ui.sh $RUN wait "getByLabel('Password')"
  code -b "$COOKIE" "$URL/api/stacks"
  ```

- **Guess.** The first five print `401`, the last two `429`, although the very last has the right password. The page shows the wait on its button. The log names the address, never a password.

  ```sh
  for i in 1 2 3 4 5 6; do code -u x:wrong "$URL/api/stacks"; done; code -u x:s3cret "$URL/api/stacks"
  sleep 1; code -u x:wrong "$URL/api/stacks"; sleep 2; code -u x:wrong "$URL/api/stacks"; sleep 4; code -u x:wrong "$URL/api/stacks"
  $S/ui.sh $RUN fill "getByLabel('Password')" s3cret --submit
  $S/ui.sh $RUN wait "getByRole('button', { name: /^Wait/ })" 5
  tail "$EVIDENCE/server.log"
  $S/ui.sh $RUN wait "locator('button:enabled', { hasText: 'Log in' })"
  $S/ui.sh $RUN login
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
- `seed.sh` and `doctor.sh` send the password for you, so they fail while this machine has to wait after wrong passwords. All local addresses count as one.
- `open` and `goto` leave you at the login page of a server with a password. Run `ui.sh $RUN login` once per browser.
- Browsers share cookies between all ports of `localhost`. Two servers with a password in one browser log each other out.
- A session ends when 12 hours have passed by the wall clock or by the time the machine was awake, whichever comes first. Setting the clock back does not extend it. After the machine wakes, requests are refused at once and live streams end within a minute.
