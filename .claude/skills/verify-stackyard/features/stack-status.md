# Stack status

The dashboard shows for every stack whether it runs, whether a deploy would change something, and what is wrong, and it keeps up when containers change outside the app.

## Sub-features

- `status-overview` lists every stack on "All stacks" with status, container count and engine.
- `status-sidebar` shows the same name and badges in the sidebar on every page.
- `status-badges` are Running, Partly running, Stopped, Not deployed, Config error, Name in use and Engine unreachable.
- `status-live` updates open pages when containers change outside the app.
- `status-config-changed` marks a service "Config changed" when its config differs from its container.
- `status-files-edited` marks services "Files edited" on engines that cannot compare configs, such as `podman-compose`.
- `status-new-image` marks a service "New image ready" when its tag points at a newer local image.
- `status-changes` puts a "Changes" badge on the stack when a deploy would change something.
- `status-leftovers` lists containers that are no longer in the compose file and can remove them.
- `status-clash` refuses to act on a second folder with the same project name.

## How to get to it (user POV)

- Open the app, or choose `Stackyard` at the top of the sidebar, for "All stacks".
- Read the badges next to each stack in the sidebar.
- Choose a stack to see its status in the header and the badges of each service on the `Services` tab.

## Driving it with playwright-cli

Run the steps in order.

```sh
RUN=$($S/start.sh --engine docker)
DIR=$($S/stack.sh $RUN demo); ID=$($S/seed.sh $RUN demo)
ORIG="${DIR%/*}/original.yaml"; cp "$DIR/compose.yaml" "$ORIG"
ROW="getByRole('row').filter({ hasText: '$RUN-demo' })"
FOCUS="window.dispatchEvent(new Event('focus'))"    # what the page sees when the user returns to the tab
$S/ui.sh $RUN open
```

- **Not deployed, then running.** The row starts with "Not deployed" and "0 of 2". After a deploy the row says "Running" and "2 of 2", and the sidebar says "Running".

```sh
$S/ui.sh $RUN wait "$ROW.getByText('Not deployed', { exact: true })"
$S/ui.sh $RUN wait "$ROW.getByText('0 of 2')"
$S/ui.sh $RUN click "$ROW.getByRole('link')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN wait "$ROW.getByText('Running', { exact: true })"
$S/ui.sh $RUN wait "$ROW.getByText('2 of 2')"
$S/ui.sh $RUN wait "getByRole('navigation').getByText('Running', { exact: true })"
```

- **Change containers outside the app.** Do not touch the page. The row follows by itself, to "Partly running 1 of 2", then "Stopped", then "Running".

```sh
docker stop $RUN-demo-worker-1
$S/ui.sh $RUN wait "$ROW.getByText('Partly running 1 of 2')"
docker stop $RUN-demo-web-1
$S/ui.sh $RUN wait "$ROW.getByText('Stopped', { exact: true })"
docker start $RUN-demo-web-1 $RUN-demo-worker-1
$S/ui.sh $RUN wait "$ROW.getByText('Running', { exact: true })"
```

- **Edit the file outside the app.** After the tab gets focus, the row says "Changes" as well as "Running". On the stack's page only `web` says "Config changed". Undoing the edit clears it.

```sh
sed "s/'hello'/'edited'/" "$ORIG" > "$DIR/compose.yaml"
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN wait "$ROW.getByText('Changes', { exact: true })"
$S/ui.sh $RUN click "$ROW.getByRole('link')"
$S/ui.sh $RUN wait "locator('article', { hasText: 'web' }).getByText('Config changed')"
$S/ui.sh $RUN gone "locator('article', { hasText: 'worker' }).getByText('Config changed')"
$S/ui.sh $RUN shot config-changed
cp "$ORIG" "$DIR/compose.yaml"
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN gone "getByText('Config changed')"
$S/ui.sh $RUN gone "getByRole('navigation').getByText('Changes', { exact: true })"
```

- **Rename a service.** `helper` says "Not deployed yet." and the old `worker` container moves to a box titled "No longer in the compose file". The header says "Partly running 2 of 3". `Deploy and remove these` clears the box. The engine then lists `web` and `helper` and no `worker`.

```sh
sed 's/^  worker:/  helper:/' "$ORIG" > "$DIR/compose.yaml"
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN wait "locator('article', { hasText: 'No longer in the compose file' }).getByText('$RUN-demo-worker-1')"
$S/ui.sh $RUN wait "getByRole('main').getByText('Partly running 2 of 3')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy and remove these' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Leftovers removed/ })" 60
$S/ui.sh $RUN gone "getByText('No longer in the compose file')"
$S/engine.sh $RUN ps demo
```

- **Break the file.** The header says "Config error" and a red box says "The compose tool rejects these files." with the compose tool's message. The containers stay listed. On "All stacks" the count is "–" and `Pull and redeploy` is disabled.

```sh
printf 'services:\n  web:\n    imagex: nope\n' > "$DIR/compose.yaml"
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN wait "getByRole('alert').getByText('The compose tool rejects these files.')"
$S/ui.sh $RUN wait "getByRole('alert').getByText('imagex')"
$S/ui.sh $RUN wait "locator('article', { hasText: 'Containers' }).getByText('$RUN-demo-web-1')"
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN wait "$ROW.getByText('Config error')"
$S/ui.sh $RUN wait "$ROW.locator('button:disabled')"
```

- **Point the image tag at a newer image.** Use a tag of your own, so nobody else's image moves. After the second image gets the tag, `web` says "New image ready". `Deploy` clears it. The container and the tag then have the same image ID.

```sh
IMG=$RUN-app:1; docker tag busybox:1.36 $IMG
sed "s#docker.io/library/busybox:1.36   \# pinned#$IMG#" "$ORIG" > "$DIR/compose.yaml"
docker compose --project-directory "$DIR" up -d --remove-orphans
$S/ui.sh $RUN click "$ROW.getByRole('link')"
$S/ui.sh $RUN wait "locator('article', { hasText: 'web' }).getByText('$IMG')"
$S/ui.sh $RUN gone "getByText('New image ready')"
docker commit $RUN-demo-web-1 $IMG
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN wait "locator('article', { hasText: 'web' }).getByText('New image ready')"
$S/ui.sh $RUN shot new-image
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN gone "getByText('New image ready')" 60
$S/ui.sh $RUN wait "locator('.page-head').getByText('Running', { exact: true })" 60
$S/engine.sh $RUN inspect demo web .Image
docker image inspect -f '{{.Id}}' $IMG
```

- **Add a second folder with the same project name.** Its page says "Name in use" and "Another stack uses the same project name.", names the first folder, and disables `Deploy`.

```sh
COPY="${DIR%/demo/*}/copy/$RUN-demo"; mkdir -p "$COPY"; cp "$ORIG" "$COPY/compose.yaml"
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$COPY"
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('No folders inside.')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('main').getByText('Name in use')"
$S/ui.sh $RUN wait "getByRole('alert').getByText('is already used by the containers of $DIR')"
$S/ui.sh $RUN wait "locator('button:disabled', { hasText: /^Deploy$/ })"
$S/ui.sh $RUN shot name-in-use
```

- **Clear the clash.** Taking the first stack down outside the app clears it without a click, and the copy says "Not deployed". Starting it again brings it back. A different `name:` in the copy clears it for good, and the page title changes to the new name.

```sh
docker compose --project-directory "$DIR" down
$S/ui.sh $RUN wait "getByRole('main').getByText('Not deployed', { exact: true })"
docker compose --project-directory "$DIR" up -d
$S/ui.sh $RUN wait "getByRole('main').getByText('Name in use')"
{ echo "name: $RUN-copy"; cat "$ORIG"; } > "$COPY/compose.yaml"
$S/ui.sh $RUN eval "$FOCUS"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-copy', level: 1 })"
$S/ui.sh $RUN gone "getByRole('main').getByText('Name in use')"
```

- **Engine unreachable.** This needs a second instance. It runs `podman-compose`, and Docker is pointed at a port where nothing listens, for this instance only. The `away` row says "Engine unreachable". Its page shows Docker's message, and both services say "State unknown.", not "Not deployed yet.".

```sh
POD=$(DOCKER_HOST=tcp://127.0.0.1:1 $S/start.sh --engine podman-compose)
PODDIR=$($S/stack.sh $POD pod); PODID=$($S/seed.sh $POD pod); AWAY=$($S/seed.sh $POD away docker)
PODORIG="${PODDIR%/*}/original.yaml"; cp "$PODDIR/compose.yaml" "$PODORIG"
$S/ui.sh $POD open
$S/ui.sh $POD wait "getByRole('row').filter({ hasText: '$POD-away' }).getByText('Engine unreachable')"
$S/ui.sh $POD click "getByRole('navigation').getByRole('link', { name: '$POD-away' })"
$S/ui.sh $POD wait "getByRole('alert').getByText('The container engine did not answer.')"
$S/ui.sh $POD wait "getByRole('alert').getByText('Cannot connect to the Docker daemon')"
$S/ui.sh $POD wait "locator('article', { hasText: 'web' }).getByText('State unknown.')"
$S/ui.sh $POD wait "locator('article', { hasText: 'worker' }).getByText('State unknown.')"
$S/ui.sh $POD gone "getByText('Not deployed yet.')"
$S/ui.sh $POD shot engine-unreachable
```

- **Files edited.** After a real edit both services of `pod` say "Files edited", because `podman-compose` cannot tell which one changed. `Deploy` clears it. The engine then shows `GREETING=edited`.

```sh
$S/ui.sh $POD click "getByRole('navigation').getByRole('link', { name: '$POD-pod' })"
$S/ui.sh $POD click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
sed "s/'hello'/'edited'/" "$PODORIG" > "$PODDIR/compose.yaml"
$S/ui.sh $POD eval "$FOCUS"
$S/ui.sh $POD wait "locator('article', { hasText: 'web' }).getByText('Files edited')"
$S/ui.sh $POD wait "locator('article', { hasText: 'worker' }).getByText('Files edited')"
$S/ui.sh $POD shot files-edited
$S/ui.sh $POD click "locator('.console').getByRole('button', { name: 'Close panel' })"
$S/ui.sh $POD click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $POD gone "getByText('Files edited')"
$S/engine.sh $POD inspect pod web .Config.Env
```

- **Edit only a comment.** `Deploy` says "Deployed", the container keeps its ID, and "Files edited" stays. That is expected. `Pull and redeploy` makes a new container and clears it.

```sh
echo "# only a comment" >> "$PODDIR/compose.yaml"
$S/ui.sh $POD eval "$FOCUS"
$S/ui.sh $POD wait "getByText('Files edited')"
$S/engine.sh $POD inspect pod web .Id
$S/ui.sh $POD click "locator('.console').getByRole('button', { name: 'Close panel' })"
$S/ui.sh $POD click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $POD eval "$FOCUS"
$S/ui.sh $POD wait "locator('article', { hasText: 'web' }).getByText('Files edited')"
$S/engine.sh $POD inspect pod web .Id
$S/ui.sh $POD click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Redeployed/ })" 60
$S/ui.sh $POD gone "getByText('Files edited')"
$S/engine.sh $POD inspect pod web .Id
```

- **New image on `podman-compose`.** The same as on Docker: `web` says "New image ready" and `Deploy` clears it. The container and the tag then have the same image ID.

```sh
PODIMG=localhost/$POD-app:1; podman tag docker.io/library/busybox:1.36 $PODIMG
sed "s#docker.io/library/busybox:1.36   \# pinned#$PODIMG#" "$PODORIG" > "$PODDIR/compose.yaml"
$S/ui.sh $POD click "locator('.console').getByRole('button', { name: 'Close panel' })"
$S/ui.sh $POD click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $POD gone "getByText('New image ready')"
podman commit -q $POD-pod_web_1 $PODIMG
$S/ui.sh $POD eval "$FOCUS"
$S/ui.sh $POD wait "locator('article', { hasText: 'web' }).getByText('New image ready')"
$S/ui.sh $POD shot podman-new-image
$S/ui.sh $POD click "locator('.console').getByRole('button', { name: 'Close panel' })"
$S/ui.sh $POD click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $POD wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $POD gone "getByText('New image ready')"
$S/engine.sh $POD inspect pod web .Image
podman image inspect -f '{{.Id}}' $PODIMG
$S/stop.sh $POD
podman image rm $PODIMG
```

- **Proof.** Stop one container outside the app and compare. The screenshot says "Partly running 1 of 2" for `demo` and "Not deployed" for `copy`. The engine lists `worker` as "Exited" and `web` as "Up", and nothing for `copy`.

```sh
docker stop $RUN-demo-worker-1
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN wait "getByRole('row').filter({ hasText: '$RUN-demo' }).getByText('Partly running 1 of 2')"
$S/ui.sh $RUN wait "getByRole('row').filter({ hasText: '$RUN-copy' }).getByText('Not deployed', { exact: true })"
$S/ui.sh $RUN shot overview
$S/engine.sh $RUN ps demo
$S/engine.sh $RUN ps copy
$S/stop.sh $RUN
docker image rm $IMG
```

## Gotchas

- Container changes show up by themselves. File edits and new images do not: the page looks again when its tab gets focus, or when any container on the machine changes. That is why the steps send a focus event. `$S/ui.sh $RUN reload` works too.
- The job panel stays open with its last result. Close it before a second `Deploy`. Otherwise waiting for "Deployed" can match the previous run.
- `podman-compose` removes the old containers before it creates new ones. A badge can clear while the deploy still runs and no container exists. The header says "Deploying" until it ends, so wait for "Running" there before you ask the engine.
- On `podman-compose` "Files edited" goes by file time. After an edit that changes no setting, such as a comment, it and "Changes" stay after `Deploy`. This is a documented limit in the README, not a bug. `Pull and redeploy` clears them.
- On `podman-compose` every service of the stack says "Files edited", also the ones that did not change. On Docker only the changed service says "Config changed".
- A name clash shows only while the other folder's containers exist. Two folders with the same name that are both down each say "Not deployed".
- `stop.sh` leaves images. Remove the tag you made.
