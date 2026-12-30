---
name: verify-stackyard
description: Drive the real Stackyard web app in a headless browser against Docker or Podman and prove a change works. Use after changing anything in this repo that a user could notice, such as stacks, the compose editor, deploys, engine support, logs or access rules, and before calling that change done.
---

# Verify Stackyard

Stackyard is a Go server with a browser app. Users touch the web page. What they do ends up in two places outside it: **files on disk** and **containers in an engine**. A proof shows the page and at least one of those two.

Run every command from the repository root. `S=.claude/skills/verify-stackyard/scripts` is assumed below.

## Never touch what is not yours

This machine runs the user's real containers, and **Add stack** offers them under "Already on this machine".

- Only add, deploy, stop or take down stacks whose name starts with your run ID (`syv-…`).
- Only run `docker` or `podman` commands on containers of your run.
- If you start an engine, stop it again when you finish.

## Launch

```sh
RUN=$($S/start.sh)                          # first engine that answers
RUN=$($S/start.sh --engine podman)  # or a specific one
RUN=$($S/start.sh --password s3cret)        # password mode
RUN=$($S/start.sh --limit)                  # only allows stacks in the run's own stacks folder
```

It builds the current tree in a scratch folder, starts it on a free port with an empty data file, waits until the API answers and prints the run ID. Runs are isolated, so several can go at once.

Needs Go, Node, `jq`, `playwright-cli` and a running container engine.

## Doctor

```sh
$S/doctor.sh $RUN
```

Read-only. Prints `HEALTHY`, or says what is wrong. Run it first whenever something looks off. "Source changed since start" means you are testing an old build: stop and start again.

## Drive

```sh
DIR=$($S/stack.sh $RUN demo)     # writes a sample stack, prints its folder
ID=$($S/seed.sh $RUN demo)       # the same, and registers it through the API
$S/ui.sh $RUN open               # or: open "#/stack/$ID/configure"
$S/ui.sh $RUN login              # only with --password: fills in the login page
$S/ui.sh $RUN snapshot           # what is on the page, with refs
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN fill "getByLabel('GREETING value')" bonjour
$S/ui.sh $RUN shot after-deploy  # saved with the evidence
```

`ui.sh` passes anything else to `playwright-cli`. Find things by role and label, never by position. `click`, `fill` and `select` wait up to 15 seconds for a `getBy…` or `locator(…)` target, and `wait` and `gone` wait for a result. Do not use `sleep`. A failed command exits 1 and prints why.

Pages are `#/`, `#/images`, `#/stack/ID/services` and `#/stack/ID/configure`. The features and how to drive each are in [features/README.md](features/README.md). Read the file for the feature you changed, and drive every way in that it lists.

`seed.sh` skips the Add dialog. Use it to get to the feature you are testing, never as proof that adding works.

## Evidence

Goes to `E=~/.local/state/stackyard-verify/evidence/$RUN` and survives cleanup. The server log lands there by itself.

A proof has all of these:

1. The action, done through the page as a user would.
2. The state it left on the page: a screenshot or snapshot text.
3. The same fact from a second view:

```sh
$S/engine.sh $RUN ps demo
$S/engine.sh $RUN inspect demo web .Config.Env
cat "$DIR/compose.yaml"
```

- "Deployed" in the job panel is what the app claims. The engine has the last word.
- Copy a file before editing it, then `diff` it afterwards. "Comments survived" needs that diff.
- A check that could not run is inconclusive. Do not count it as passed.
- A change in `internal/compose` needs a run on Docker and on Podman.

## Cleanup

```sh
$S/stop.sh $RUN
```

Closes the browser session, stops the server it started, removes containers and networks of this run only, and deletes the scratch folder. Run it after a failed attempt too.

## Keep the map honest

After adding or changing a feature file run `$S/check-map.sh`.
