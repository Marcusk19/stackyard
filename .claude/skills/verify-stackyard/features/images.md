# Images

The **Images** page shows what the images of each engine take up on disk, and which ones no container uses.

## Sub-features

- `images-totals` shows the space all images take, with shared layers counted once, and the most that removing the unused ones can free.
- `images-list` lists every image with its tags, size, use and age, largest first.
- `images-untagged` lists images without a tag as **Untagged**.
- `images-stopped` counts an image as in use even if its container is stopped.
- `images-quiet` measures only when the page opens or on **Refresh**, never on container events.
- `images-error` shows the reason when a tool cannot measure, such as nerdctl before 2.4.

## How to get to it (user POV)

- **Images** in the side list. On a narrow screen, tap **Stackyard** first.
- The address `#/images`.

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

## Gotchas

- "Not used by any container" is worked out as the total minus what the images in use need at least. Docker's `RECLAIMABLE` is smaller when unused images share a layer with each other, and Podman's can be larger. Neither is wrong.
- Podman hides the steps of a build from `podman images`, and so does this page. They are part of an image that is listed, and `podman system df` counts them in `TOTAL`.
- `docker` can be Podman. The output decides how it is read, not the name.
- Docker prints sizes with 3 or 4 digits, so totals can be off by that much.
