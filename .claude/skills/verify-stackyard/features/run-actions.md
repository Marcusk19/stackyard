# Run actions

A user deploys, restarts, stops or takes down a stack, restarts one service, clears out old containers and cancels a running job, all from the stack's page.

## Sub-features

- `run-deploy` applies the compose file and starts what is not running.
- `run-restart-service` restarts one service.
- `run-restart` restarts the whole stack.
- `run-stop` stops all containers and keeps them.
- `run-down` asks first, then removes containers and networks, also of services that are no longer in the file.
- `run-cleanup` deploys and removes containers that are no longer in the file.
- `run-cancel` interrupts the running job.
- `run-one-job` allows one job at a time per stack.
- `run-profile` leaves services behind a profile alone until the user starts them.
- `run-last-output` shows the output of the last job again.

## How to get to it (user POV)

- Choose a stack, then `Deploy` in the header.
- Choose `More` in the header for `Restart`, `Stop`, `Take down…` and `Show last output`.
- Choose `Restart` next to a service on the `Services` tab. It is there once the service has a container.
- Choose `Deploy and remove these` in the box "No longer in the compose file". The box is there only when such containers exist.
- Choose `Cancel` in the job panel while a job runs.

## Driving it with playwright-cli

Run the steps in order. The same steps work on Docker and on `podman-compose`: set `ENGINE` and `CLI` and run them once for each. `debug` is a service behind the profile `tools`. `facts` prints name, container ID, state and start time.

```sh
ENGINE=docker; CLI=docker      # or: ENGINE=podman-compose; CLI=podman
RUN=$($S/start.sh --engine $ENGINE)
DIR=$($S/stack.sh $RUN acts); ID=$($S/seed.sh $RUN acts); T="${DIR%/*}"
cat >> "$DIR/compose.yaml" <<'Y'
  debug:
    image: docker.io/library/busybox:1.36
    command: sleep 3600
    stop_grace_period: 0s
    profiles: [tools]
Y
cp "$DIR/compose.yaml" "$T/original.yaml"
facts() { for s in web worker debug; do $S/engine.sh $RUN inspect acts $s '[.Name, .Id[:12], .State.Status, .State.StartedAt] | join(" ")'; done; }
menu() { $S/ui.sh $RUN click "getByRole('button', { name: 'More' })" && $S/ui.sh $RUN click "locator('.menu-items').getByRole('button', { name: '$1' })"; }
says() { $S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^$1/ })" 60; }
$S/ui.sh $RUN open "#/stack/$ID/services"
```

- **Deploy.** The panel says "Deployed: the whole stack". `web` and `worker` run. `debug` says "Only runs with profile tools." and has no container.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
$S/ui.sh $RUN wait "locator('article', { hasText: /^debug/ }).getByText('Only runs with profile tools.')"
facts
```

- **Restart one service.** `web` keeps its container ID and gets a new start time. `worker` keeps both.

```sh
$S/ui.sh $RUN click "locator('article', { hasText: /^web/ }).getByRole('button', { name: 'Restart' })"; says 'Restarted: web'
facts
```

- **Restart the stack.** Both keep their container ID and get a new start time.

```sh
menu Restart; says 'Restarted: the whole stack'
facts
```

- **Start the service behind the profile.** `debug` runs. `web` and `worker` do not change.

```sh
$S/ui.sh $RUN click "locator('article', { hasText: /^debug/ }).getByRole('button', { name: 'Pull and redeploy' })"; says 'Redeployed: debug'
facts
```

- **Stop.** All three are stopped, `debug` too. Each says "Exited, code 137" and the header says "Stopped". The containers still exist.

```sh
menu Stop; says 'Stopped: the whole stack'
$S/ui.sh $RUN wait "locator('.page-head').getByText('Stopped', { exact: true })"
$S/ui.sh $RUN wait "locator('article', { hasText: /^debug/ }).getByText('Exited, code 137')"
facts
```

- **Start again.** `Deploy` starts `web` and `worker`. It does not start `debug`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
facts
```

- **One job at a time.** `worker` gets 30 seconds to stop, so `Stop` takes long enough to look at. While it runs the header says "Stopping" and `Deploy`, `Restart` and the other actions are disabled. A second job sent straight to the server gets "409" and "this stack already has a job running".

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
sed '/^  worker:/,/^  debug:/s/stop_grace_period: 0s/stop_grace_period: 30s/' "$T/original.yaml" > "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
menu Stop; says 'Stopping: the whole stack'
$S/ui.sh $RUN wait "locator('button:disabled', { hasText: /^Deploy$/ })"
$S/ui.sh $RUN wait "locator('article', { hasText: /^web/ }).locator('button:disabled', { hasText: 'Restart' })"
$S/ui.sh $RUN eval "fetch('/api/stacks/$ID/job', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'deploy' }) }).then(async r => r.status + ' ' + await r.text())"
$S/ui.sh $RUN shot stopping
```

- **Cancel.** The panel says "Canceled: the whole stack" and the buttons work again. `web` was already stopped and stays stopped. The engine had already told `worker` to stop, so it exits when its 30 seconds are over. Cancel does not take that back.

```sh
$S/ui.sh $RUN click "locator('.console').getByRole('button', { name: 'Cancel' })"; says 'Canceled: the whole stack'
$S/ui.sh $RUN gone "locator('button:disabled', { hasText: /^Deploy$/ })"
facts
$S/ui.sh $RUN wait "locator('article', { hasText: /^worker/ }).getByText('Exited, code 137')" 45
facts
```

- **Remove containers that are no longer in the file.** Start everything again from the original file, then take `worker` out of the file. A plain `Deploy` leaves its container running and lists it under "No longer in the compose file". `Deploy and remove these` removes it and the box. The panel says "Leftovers removed: the whole stack".

```sh
cp "$T/original.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
sed '/^  worker:/,/stop_grace_period/d' "$T/original.yaml" > "$DIR/compose.yaml"; cp "$DIR/compose.yaml" "$T/no-worker.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
$S/ui.sh $RUN wait "locator('article', { hasText: 'No longer in the compose file' }).getByText(/$RUN-acts.worker.1/)"
$S/engine.sh $RUN ps acts
$S/ui.sh $RUN shot leftovers
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy and remove these' })"; says 'Leftovers removed: the whole stack'
$S/ui.sh $RUN gone "getByText('No longer in the compose file')"
$S/engine.sh $RUN ps acts
```

- **Take down, then change your mind.** A dialog named "Take down …?" says that containers and networks go and that volumes and files stay. `Cancel` closes it and `web` keeps running.

```sh
menu 'Take down…'
$S/ui.sh $RUN wait "getByRole('dialog', { name: 'Take down $RUN-acts?' })"
$S/ui.sh $RUN shot take-down
$S/ui.sh $RUN click "getByRole('dialog').getByRole('button', { name: 'Cancel' })"
$S/ui.sh $RUN gone "getByRole('dialog')"
$S/engine.sh $RUN ps acts
```

- **Prepare a leftover and a neighbor.** Deploy a second stack, `acts2`. Then deploy `acts` from the original file and take `worker` out of the file again. The page lists `worker` under "No longer in the compose file". `neighbor` prints container ID and start time of both containers of `acts2`.

```sh
NEXT=$($S/seed.sh $RUN acts2)
neighbor() { for s in web worker; do $S/engine.sh $RUN inspect acts2 $s '[.Name, .Id[:12], .State.StartedAt] | join(" ")'; done; }
$S/ui.sh $RUN open "#/stack/$NEXT/services"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
neighbor | tee "$T/neighbor"
cp "$T/original.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN open "#/stack/$ID/services"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; says 'Deployed: the whole stack'
cp "$T/no-worker.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN eval "window.dispatchEvent(new Event('focus'))"
$S/ui.sh $RUN wait "locator('article', { hasText: 'No longer in the compose file' }).getByText(/$RUN-acts.worker.1/)"
```

- **Proof.** Take `acts` down for real. The panel says "Taken down: the whole stack", the header says "Not deployed", `web` says "Not deployed yet." and the box with `worker` is gone. The engine lists no container and no network of `acts`. The first `diff` shows that `acts2` was not touched, the second that the file did not change. `Show last output` brings a closed panel back.

```sh
menu 'Take down…'
$S/ui.sh $RUN click "getByRole('dialog').getByRole('button', { name: 'Take down' })"; says 'Taken down: the whole stack'
$S/ui.sh $RUN wait "locator('.page-head').getByText('Not deployed', { exact: true })"
$S/ui.sh $RUN wait "locator('article', { hasText: /^web/ }).getByText('Not deployed yet.')"
$S/ui.sh $RUN gone "getByText('No longer in the compose file')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
$S/ui.sh $RUN gone "locator('.console')"
menu 'Show last output'; says 'Taken down: the whole stack'
$S/ui.sh $RUN shot taken-down
$S/engine.sh $RUN ps acts
$CLI network ls --format '{{.Name}}' | grep "$RUN-acts_" || echo "no network left"
neighbor | diff "$T/neighbor" - && echo "neighbor untouched"
diff "$T/no-worker.yaml" "$DIR/compose.yaml" && echo "file unchanged"
$S/stop.sh $RUN
```

## Gotchas

- The panel keeps the last result. Before you repeat an action, close the panel, or `wait` matches the old text.
- The header `Restart` is inside the `More` menu and has the same name as each service's button. Look for it in `.menu-items`.
- Buttons turn off when the page has read the new state, not at the click. Over Podman that takes a few seconds, so wait for `button:disabled`. A job sent in between gets the 409.
- Exit code 137 is normal here. The sample stack gives its containers no time to stop.
- Container names are `…-web-1` on Docker and `…_web_1` on `podman-compose`.
- After `Stop` and `Deploy`, Docker starts the same containers and leaves `debug` stopped, so the header says "Partly running 2 of 3". `podman-compose` makes new containers and removes the stopped `debug`.
- `Cancel` does not roll back. Canceling `Pull and redeploy` on Docker while a container was being replaced left new containers in state "Created" and nothing running once the old one had stopped.
- `Cancel` on `podman-compose` prints a Python traceback that ends in "KeyboardInterrupt". `Deploy` without changes prints "the container name … is already in use". Both are normal. The panel header decides, then the engine.
- `Stop` skips containers that are no longer in the file. The panel says "Stopped" while such a container keeps running. `Take down…` and `Deploy and remove these` do remove it.
- Known bug on `podman-compose`, for stacks with a profile: after `Pull and redeploy` on one service, the next `Deploy` recreates the containers of the whole stack, although no file changed and the page shows no "Changes".
