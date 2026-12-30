# Images

The **Images** page shows what the images of each engine take up on disk, and which ones no container uses. It can remove those.

**Only remove images in an engine that holds nothing of the user's**, such as Docker inside a throwaway container. `start.sh` connects to the machine's own engine: there, open the dialog and choose **Cancel**, never **Remove**.

## Sub-features

- `images-totals` shows the space all images take, with shared layers counted once, and the most that removing the unused ones can free.
- `images-list` lists every image with its tags, size, use and age, largest first.
- `images-untagged` lists images without a tag as **Untagged**.
- `images-stopped` counts an image as in use even if its container is stopped.
- `images-quiet` measures only when the page opens or on **Refresh**, never on container events.
- `prune-dialog` says how many images go, how much space that frees at most, and lists them. **Only here** marks those that were built or loaded on this machine, **Maybe only here** those the engine says nothing about. **Cancel** has the focus.
- `prune-result` shows how many images went and how much space the engine says it freed, and the list is measured again.
- `prune-none` disables the button when every image is in use.
- `prune-busy` refuses while a stack job runs, and refuses stack jobs while images are being removed.
- `prune-changed` refuses when an image became unused after the list was made, and shows the new list.
- `images-error` shows the reason when a tool cannot measure, such as nerdctl before 2.4.

## How to get to it (user POV)

- **Images** in the side list. On a narrow screen, tap **Stackyard** first.
- The address `#/images`.
- **Remove unused images…** on that page.

## Driving it with playwright-cli

```sh
S=.claude/skills/verify-stackyard/scripts
RUN=$($S/start.sh --engine podman)
. "${TMPDIR:-/tmp}/stackyard-verify/$RUN/instance.env"   # sets URL, CLI, WORK
$S/ui.sh $RUN open
$S/ui.sh $RUN click "getByRole('link', { name: 'Images' })"
$S/ui.sh $RUN wait "getByText('On disk')" 130
$S/ui.sh $RUN shot images
```

- **Compare with the engine.** "On disk" is the `Images` size, up to rounding. An image says **In use** when `CONTAINERS` is not 0.

  ```sh
  $S/ui.sh $RUN --raw eval "() => document.querySelector('main').innerText"
  $CLI system df
  $CLI system df -v
  ```

- **Stay quiet.** Start or stop a container of your run while the page is open. The server gets no new `GET /api/images`: watch it with `page.on('request')` in `run-code`.

- **Remove images, only in a throwaway engine.** Have one image used by a running stack, one used only by a stopped container, a tagged one nothing uses, an untagged one and one built there. Compare `docker images` before and after with the dialog and the message: the first two stay, the others go.

  ```sh
  playwright-cli -s=prune click "getByRole('button', { name: 'Remove unused images…' })"
  playwright-cli -s=prune click "locator('dialog button.danger')"
  ```

- **Collide with a job.** Give a service a `stop_grace_period` of `10s` and ignore SIGTERM in it, press **Restart**, and remove images meanwhile. The page says a stack job is running, and `docker images` is unchanged.

## Gotchas

- The freed space is often less than the dialog's "up to". The build cache keeps the layers of images built there, and Docker only counts what really went. Podman prints no number, so there it is the difference between two measurements.

- "Not used by any container" is worked out as the total minus what the images in use need at least. Docker's `RECLAIMABLE` is smaller when unused images share a layer with each other, and Podman's can be larger. Neither is wrong.
- Podman hides the steps of a build from `podman images`, and so does this page. They are part of an image that is listed, and `podman system df` counts them in `TOTAL`.
- `docker` can be Podman. The output decides how it is read, not the name.
- Docker prints sizes with 3 or 4 digits, so totals can be off by that much.
