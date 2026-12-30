# Output and logs

The panel at the bottom of a stack page shows what a job prints while it runs and afterwards, and the logs of one container.

## Sub-features

- `output-live` shows the output and state of a job while it runs, with a **Cancel** button.
- `output-log` puts the output of **Pull and redeploy** and **Pull images only** behind **Show log**, under a progress bar. A failed job opens it by itself. See [pull-and-redeploy.md](pull-and-redeploy.md).
- `output-table` shows the output of a job started from the **All stacks** table.
- `output-elsewhere` opens the panel for a running job that this page did not start, and again after a reload.
- `output-last` brings the output back with **More > Show last output**, with the log open.
- `output-failed` shows `Failed (…)` and the tool's error.
- `logs-live` streams the last 300 lines of a running container and every new line.
- `logs-ended` shows the logs of a stopped container and adds `(ended)` to the title.
- `panel-close` closes the panel without stopping the job.
- `panel-follow` keeps the newest line in view, until the user scrolls up.
- `logs-click` opens the logs of the container that was clicked, and only those. Its row stays highlighted.

## How to get to it (user POV)

- Job output: press any action on a stack page, such as **Deploy**, or **Pull and redeploy** in the **All stacks** table. The table takes you to the stack page.
- Earlier output: **More > Show last output** on the stack page. It is only in the menu once the stack has had a job since Stackyard started.
- Logs: click anywhere on a container's row in the **Services** tab, except on a port, which opens the port.
- Close: **✕** at the right of the panel.

## Driving it with playwright-cli

Preconditions: run from the repository root in one shell, so the variables stay set. The worker gets a slow stop, which gives you time to look at a running job.

```sh
S=.claude/skills/verify-stackyard/scripts
RUN=$($S/start.sh --engine podman)
. "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"   # sets URL, CLI, WORK
DIR=$($S/stack.sh $RUN demo)
sed -i.bak '$ s/0s/20s/' "$DIR/compose.yaml"
ID=$($S/seed.sh $RUN demo)
WORKER=$RUN-demo-worker-1
title() { echo "locator('.console header strong', { hasText: /^$1/ })"; }
row() { echo "locator('.container-row', { hasText: '$1' })"; }
$S/ui.sh $RUN open
```

- **Start from the table.** The page changes to the stack and the panel ends on `Redeployed: the whole stack`. The log is hidden behind **Show log**, but it is on the page and lists two commands, `pull` and `up -d`.

  ```sh
  $S/ui.sh $RUN click "getByRole('row', { name: '$RUN-demo' }).getByRole('button', { name: 'Pull and redeploy' })"
  $S/ui.sh $RUN wait "$(title 'Redeployed: the whole stack')" 60
  $S/ui.sh $RUN --raw eval "() => document.querySelector('.console pre').innerText"
  ```

- **Follow live logs.** The title becomes `Logs: <container>` and `tick` lines arrive. A line you write into the container shows up without touching the page.

  ```sh
  $S/ui.sh $RUN click "$(row $WORKER).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "$(title "Logs: $WORKER")"
  $CLI exec $WORKER sh -c 'echo live-check > /proc/1/fd/1'
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'live-check' })"
  $S/ui.sh $RUN shot logs-live
  ```

- **Click another container, on an empty spot of its row.** The title changes to `Logs: <web container>` and no `tick` line is left. The last command prints the highlighted row, which is `web`. Then go back to the worker.

  ```sh
  $S/ui.sh $RUN run-code "async page => { const b = await page.locator('.container-row', { hasText: '$RUN-demo-web-1' }).boundingBox(); await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2) }"
  $S/ui.sh $RUN wait "$(title "Logs: $RUN-demo-web-1")"
  $S/ui.sh $RUN --raw eval "() => document.querySelector('.console pre').innerText"
  $S/ui.sh $RUN --raw eval "() => [...document.querySelectorAll('.container-row.on')].map(r => r.innerText).join()"
  $S/ui.sh $RUN shot logs-click
  $S/ui.sh $RUN click "$(row $WORKER).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'live-check' })"
  ```

- **Scroll up, then return.** `gap` prints how far the view is from the last line. It is 0 while following. After scrolling up, `top` stays the same and `below` grows as lines arrive. Back at the end it is 0 again.

  ```sh
  gap() { $S/ui.sh $RUN --raw eval "() => { const b = document.querySelector('.console pre'); return 'top ' + Math.round(b.scrollTop) + ', below ' + Math.round(b.scrollHeight - b.scrollTop - b.clientHeight) }"; }
  $CLI exec $WORKER sh -c 'seq 1 200 | sed "s/^/fill /" > /proc/1/fd/1'
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'fill 200' })"; gap
  $S/ui.sh $RUN hover "getByRole('region', { name: 'Container logs' })"
  $S/ui.sh $RUN mousewheel 0 -600; gap
  $CLI exec $WORKER sh -c 'echo while-scrolled > /proc/1/fd/1'
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'while-scrolled' })"; gap
  $S/ui.sh $RUN mousewheel 0 100000
  $CLI exec $WORKER sh -c 'echo back-at-end > /proc/1/fd/1'
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'back-at-end' })"; gap
  ```

- **Watch a job run.** Stopping replaces the logs in the panel. The title says `Stopping: the whole stack` with a **Cancel** button, and `web-1 Stopped` is printed while the worker is still stopping.

  ```sh
  $S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Stop', exact: true })"
  $S/ui.sh $RUN wait "$(title 'Stopping: the whole stack')" 5
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: '$RUN-demo-web-1 Stopped' })" 10
  $S/ui.sh $RUN shot output-running
  ```

- **Close it and bring it back.** Closing leaves the job running. **Show last output** returns the same output from the first line, and it ends on `Stopped: the whole stack`.

  ```sh
  $S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
  $S/ui.sh $RUN gone "getByRole('region', { name: 'Job output' })" 5
  curl -s "$URL/api/stacks/$ID" | jq -r .stack.job.state     # running
  $S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Show last output' })"
  $S/ui.sh $RUN wait "$(title 'Stopped: the whole stack')" 40
  ```

- **Read logs of a stopped container.** The title is `Logs: <container> (ended)` and the old lines are there. `web` never printed anything, so its panel says `This container wrote no logs.`

  ```sh
  $S/ui.sh $RUN click "$(row $WORKER).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "$(title "Logs: $WORKER \(ended\)")"
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'back-at-end' })"
  $S/ui.sh $RUN shot logs-ended
  $S/ui.sh $RUN click "$(row $RUN-demo-web-1).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "getByText('This container wrote no logs.')"
  ```

- **See a container end while watching.** Start the stack again, open the logs and stop the container from outside. `(ended)` appears by itself.

  ```sh
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "$(title 'Deployed: the whole stack')" 60
  $S/ui.sh $RUN click "$(row $WORKER).getByRole('button', { name: 'Logs' })"
  $S/ui.sh $RUN wait "$(title "Logs: $WORKER")"
  $CLI stop -t 0 $WORKER
  $S/ui.sh $RUN wait "$(title "Logs: $WORKER \(ended\)")"
  ```

- **Pick up a job started elsewhere.** The panel opens by itself on `Stopping: worker`. It opens again after a reload. **Cancel** ends it with `Canceled: worker`.

  ```sh
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "$(title 'Deployed: the whole stack')" 60
  $S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
  curl -s -d '{"action":"stop","services":["worker"]}' "$URL/api/stacks/$ID/job"
  $S/ui.sh $RUN wait "$(title 'Stopping: worker')" 10
  $S/ui.sh $RUN reload
  $S/ui.sh $RUN wait "$(title 'Stopping: worker')" 10
  $S/ui.sh $RUN click "getByRole('region', { name: 'Job output' }).getByRole('button', { name: 'Cancel' })"
  $S/ui.sh $RUN wait "$(title 'Canceled: worker')" 10
  ```

- **Fail on the stack page.** With an image tag that does not exist the panel ends on `Failed (exit status 1): the whole stack` and prints `manifest unknown`.

  ```sh
  cp "$DIR/compose.yaml" "$WORK/good.yaml"
  sed 's/busybox:1.36$/busybox:no-such-tag/' "$WORK/good.yaml" > "$DIR/compose.yaml"
  $S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
  $S/ui.sh $RUN wait "$(title 'Failed \(exit status 1\): the whole stack')" 40
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'manifest unknown' })"
  $S/ui.sh $RUN shot output-failed
  ```

- **Fail from the table.** The stack page opens with the same failure in the panel, although the job ended before the page had loaded. The API agrees: `["redeploy","failed","exit status 1"]`.

  ```sh
  $S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard', exact: true })"
  $S/ui.sh $RUN click "getByRole('row', { name: '$RUN-demo' }).getByRole('button', { name: 'Pull and redeploy' })"
  $S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo' })"
  $S/ui.sh $RUN wait "$(title 'Failed \(exit status 1\): the whole stack')" 10
  $S/ui.sh $RUN shot output-failed-from-table
  curl -s "$URL/api/stacks/$ID" | jq -c '.stack.job | [.action, .state, .error]'
  ```

- **Proof.** Put the good file back and deploy. Compare the panel with the engine: both containers are up, and the last lines in the panel are the last lines of the engine's own log.

  ```sh
  cp "$WORK/good.yaml" "$DIR/compose.yaml"
  $S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
  $S/ui.sh $RUN wait "$(title 'Deployed: the whole stack')" 60
  $S/engine.sh $RUN ps demo
  $S/ui.sh $RUN click "$(row $WORKER).getByRole('button', { name: 'Logs' })"
  $CLI exec $WORKER sh -c 'echo proof-line > /proc/1/fd/1'
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'proof-line' })"
  $S/ui.sh $RUN shot proof-logs
  $CLI logs --tail 5 $WORKER
  $S/stop.sh $RUN
  ```

## Gotchas

- The panel opens by itself for a job you started from the table, finished or not. For a job started anywhere else it opens only while that job runs. Use **Show last output** after that.
- A quick job can go from start to finish between two commands. Wait for the finished title. Only wait for `Stopping` or `Deploying` when the job is slow on purpose.
- The panel holds one thing at a time. Starting a job replaces open logs, and **Logs** replaces the job output.
- Stackyard keeps only the latest job of each stack, in memory. After a server restart **Show last output** is gone.
- **Show last output** and **Close panel** do not affect the job. Only **Cancel** does.
- `Failed … ssh: handshake failed: EOF` or a red `Cannot connect to Podman` notice is the connection to the Podman machine, not the stack. See [engines.md](engines.md).
