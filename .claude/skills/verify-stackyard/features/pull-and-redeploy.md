# Pull and redeploy

`Pull and redeploy` downloads the newest images for a stack or one service and recreates the containers that use them, and changes nothing when a download fails.

## Sub-features

- `redeploy-stack` pulls and recreates a whole stack from its own page.
- `redeploy-overview` does the same from the "All stacks" table and opens the stack's page.
- `redeploy-service` pulls and recreates one service.
- `redeploy-progress` shows a bar and what is happening, such as "Pulling images, 1 of 2 done", then "Updating containers". The log is behind `Show log`. A failure opens it by itself.
- `pull-only` downloads images and leaves containers alone.
- `redeploy-orphans` removes containers of services that are no longer in the file, for the whole stack only.
- `redeploy-bad-tag` leaves running containers untouched when an image cannot be pulled, and says "Failed".

## How to get to it (user POV)

- Choose a stack, then `Pull and redeploy` in the header, for the whole stack.
- Choose `Pull and redeploy` in the stack's row on "All stacks".
- Choose `Pull and redeploy` next to a service on the `Services` tab.
- Choose `More`, then `Pull images only`, in the stack's header.

## Driving it with playwright-cli

Run the steps in order. The same steps work on Docker and on Podman: set `ENGINE` and `CLI` and run them once for each.

To prove that a pull brings a new image, an old image first gets the tag that the stack uses. `1.36.0` is a tag that only this file uses. `facts` prints name, container ID, image ID and start time of both containers.

```sh
ENGINE=docker; CLI=docker      # or: ENGINE=podman; CLI=podman
RUN=$($S/start.sh --engine $ENGINE)
DIR=$($S/stack.sh $RUN demo); ID=$($S/seed.sh $RUN demo); T="${DIR%/*}"
IMG=docker.io/library/busybox:1.36.0
sed 's/busybox:1\.36/busybox:1.36.0/' "$DIR/compose.yaml" > "$T/good.yaml"; cp "$T/good.yaml" "$DIR/compose.yaml"
facts() { for s in web worker; do $S/engine.sh $RUN inspect demo $s '[.Name, .Id[:12], .Image, .State.StartedAt] | join(" ")'; done; }
tagged() { $CLI image inspect -f '{{.Id}}' $IMG; }
$CLI pull docker.io/library/busybox:1.35
$CLI tag docker.io/library/busybox:1.35 $IMG
$S/ui.sh $RUN open "#/stack/$ID/services"
```

- **Deploy the old image.** Both containers have the image ID that `tagged` prints. That is the old image.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
tagged; facts | tee "$T/old"
```

- **Pull images only.** The panel says "Images pulled: the whole stack" and both services say "New image ready". `tagged` prints a different ID now. `diff` prints nothing, so the containers did not change.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Pull images only' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Images pulled: the whole stack/ })" 60
$S/ui.sh $RUN wait "locator('article', { hasText: /^web/ }).getByText('New image ready')"
$S/ui.sh $RUN wait "locator('article', { hasText: /^worker/ }).getByText('New image ready')"
$S/ui.sh $RUN shot pulled-only
tagged; facts | diff "$T/old" -
```

- **Redeploy one service.** The panel says "Redeployed: web". `web` has a new container ID and the new image ID. `worker` still has its old line.

```sh
$S/ui.sh $RUN click "locator('article', { hasText: /^web/ }).getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: web/ })" 60
$S/ui.sh $RUN gone "locator('article', { hasText: /^web/ }).getByText('New image ready')"
facts | diff "$T/old" -
```

- **Redeploy the whole stack from its page.** The panel says "Redeployed: the whole stack". Both containers have the image ID that `tagged` prints, and "New image ready" is gone.

```sh
$S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: the whole stack/ })" 60
$S/ui.sh $RUN gone "getByText('New image ready')"
tagged; facts
```

- **Bar and log.** The panel still shows the last redeploy: the bar is full, the text says "Finished. 2 images are up to date." with Podman and older Compose, or "1 image is" with Compose 5, which counts images instead of services. The log is hidden. `Show log` opens it, with one `pull` and one `up -d` command and no line that starts with `{`. The bar in motion needs an image that is not on the machine yet and takes a few seconds.

```sh
$S/ui.sh $RUN --raw eval "() => document.querySelector('.progress').innerText + ' ' + document.querySelector('[role=progressbar]').ariaValueNow"
$S/ui.sh $RUN gone "locator('.console pre')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Show log' })"
$S/ui.sh $RUN wait "locator('.console pre', { hasText: 'up -d' })"
$S/ui.sh $RUN --raw eval "() => document.querySelector('.console pre').innerText"
$S/ui.sh $RUN click "getByRole('button', { name: 'Hide log' })"
```

- **Deploy uses a changed image too.** The tag moves back to the old image, and the file does not change. After a focus event both services say "New image ready". `Deploy` clears that, and both containers have the old image ID again.

```sh
$CLI tag docker.io/library/busybox:1.35 $IMG
$S/ui.sh $RUN eval "window.dispatchEvent(new Event('focus'))"
$S/ui.sh $RUN wait "locator('article', { hasText: /^worker/ }).getByText('New image ready')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
$S/ui.sh $RUN gone "getByText('New image ready')"
tagged; facts
```

- **Redeploy from "All stacks".** The click opens the stack's page with the job in the panel. Both containers end up on the new image.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN click "getByRole('row').filter({ hasText: '$RUN-demo' }).getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo', level: 1 })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: the whole stack/ })" 60
tagged; facts | tee "$T/new"
```

- **Orphans.** A service called `extra` is deployed and then taken out of the file. `Deploy` and a redeploy of only `web` leave its container running, so the first two `orphan` lines name it. A redeploy of the whole stack removes it, so the last `orphan` line is empty.

```sh
orphan() { echo "orphan after $1: $($CLI ps -a --format '{{.Names}}' | grep "^$RUN-demo[-_]extra")"; $S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"; }
awk '/^services:/ {print; print "  extra:\n    image: docker.io/library/busybox:1.36.0\n    command: sleep 3600"; next} 1' "$T/good.yaml" > "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
cp "$T/good.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed: the whole stack/ })" 60; orphan deploy
$S/ui.sh $RUN click "locator('article', { hasText: /^web/ }).getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: web/ })" 60; orphan service
$S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: the whole stack/ })" 60
$S/ui.sh $RUN shot orphan-removed; orphan stack
facts | tee "$T/new"
```

- **Bad tag, every way in.** The tag does not exist. Each action ends in "Failed (…)", and the output names `no-such-tag`. After each one `diff` prints nothing: same containers, same start time.

```sh
sed 's/busybox:1\.36\.0/busybox:no-such-tag/' "$DIR/compose.yaml" > "$T/bad.yaml"; cp "$T/bad.yaml" "$DIR/compose.yaml"
failed() { $S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Failed/ })" 60 &&
  $S/ui.sh $RUN wait "locator('.console pre', { hasText: 'no-such-tag' })" && facts | diff "$T/new" - && echo "untouched after $1"
  $S/ui.sh $RUN shot "bad-tag-$1"; $S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"; }
$S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"; failed stack
$S/ui.sh $RUN click "locator('article', { hasText: /^worker/ }).getByRole('button', { name: 'Pull and redeploy' })"; failed service
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"; failed deploy
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Pull images only' })"; failed pull
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN click "getByRole('row').filter({ hasText: '$RUN-demo' }).getByRole('button', { name: 'Pull and redeploy' })"; failed overview
```

- **A closed panel stays closed.** The last step showed "Failed" although the job had ended before the page opened, and then closed the panel. Go to "All stacks" and back. The page shows the services and no panel. `More`, then `Show last output`, brings it back.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN click "getByRole('row').filter({ hasText: '$RUN-demo' }).getByRole('link')"
$S/ui.sh $RUN wait "locator('article', { hasText: /^web/ })"
$S/ui.sh $RUN eval "document.querySelectorAll('.console').length"
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Show last output' })"; failed reopened
```

- **One bad tag out of two.** `web` has a good image and a changed setting, `worker` has the bad tag. The job fails and neither container changes.

```sh
sed -e "s/'hello'/'mixed'/" -e '/^  web:/,/^  worker:/s/no-such-tag/1.36.0/' "$T/bad.yaml" > "$DIR/compose.yaml"
grep -E 'image:|GREETING' "$DIR/compose.yaml"
$S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"; failed mixed
```

- **Proof.** Repair the tag and redeploy. The page says "Running" and "Redeployed". The engine shows the new setting `GREETING=mixed` and the image ID that `tagged` prints. The last pull puts the tag on the real image again, also when a step above failed.

```sh
sed 's/no-such-tag/1.36.0/' "$DIR/compose.yaml" > "$T/fixed.yaml"; cp "$T/fixed.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN click "locator('.page-head').getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: the whole stack/ })" 60
$S/ui.sh $RUN wait "locator('.page-head').getByText('Running', { exact: true })"
$S/ui.sh $RUN shot redeployed
$S/engine.sh $RUN ps demo
$S/engine.sh $RUN inspect demo web .Config.Env
tagged; facts
$CLI pull $IMG; tagged
$S/stop.sh $RUN
```

## Gotchas

- The panel keeps the last result. Before you repeat an action, close the panel, or `wait` matches the old text. The bad-tag steps do that.
- Use a pattern such as `/^Deployed/` for the panel. Plain text in `hasText` ignores case, so "Deployed" also matches "Redeployed".
- "New image ready" means that the tag and the container point at different images. It also shows when the tag moves to an older one.
- With Podman the tool may not name the image that failed. Stackyard then adds a line such as "worker uses the image …".
- `Deploy` never downloads a newer image. It only uses one that is already on the machine under the tag.
- A container whose image and settings are the same keeps its ID.
- Image IDs start with `sha256:` on Docker and not on Podman. Compare IDs from the same engine only.
- Run this file once at a time per engine. Two runs would move the same `1.36.0` tag. `stop.sh` leaves the images.
