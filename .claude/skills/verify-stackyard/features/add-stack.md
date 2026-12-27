# Add and remove a stack

Add stack puts a folder that holds a compose file on the dashboard, and Remove from dashboard takes it off again without touching files or containers.

## Sub-features

- `add-open` opens the dialog from the sidebar and from the empty page.
- `add-browse` finds a folder by typing a path or by clicking through folders. Folders with a compose file have a "Compose file" badge.
- `add-typed` adds the path in the box, also when `Open` was not pressed.
- `add-refused` refuses a folder without a compose file and a path that does not work.
- `add-engine` picks the engine with "Run with".
- `add-suggestion` offers stacks that already have containers, under "Already on this machine".
- `add-pinned` keeps the project name and file names of a suggestion that was started with `-p` or `-f`.
- `add-duplicate` refuses a folder that is already on the dashboard.
- `add-limit` refuses anything outside the `-stacks` folder, and does not suggest it. A saved stack that reaches outside says "Not allowed" and can only be removed.
- `remove` forgets a stack. Its files and containers stay.

## How to get to it (user POV)

- With no stacks yet, choose `Add stack` in the middle of the page, under "Add your first stack".
- At any time, choose `Add stack` at the bottom of the sidebar.
- To remove, open the stack, choose `More`, then `Remove from dashboard…`, then `Remove`.

## Driving it with playwright-cli

Run the steps in order. They start from an empty dashboard.

```sh
RUN=$($S/start.sh --engine docker)
DIR=$($S/stack.sh $RUN demo)
DATA="${DIR%/stacks/*}/stacks.json"    # the file where Stackyard remembers stacks
$S/ui.sh $RUN open
```

- **Open from the empty page.** The heading "Add your first stack" shows. The button opens a dialog named "Add stack", with `Folder path` set to the home folder of the user who runs the server.

```sh
$S/ui.sh $RUN wait "getByRole('heading', { name: 'Add your first stack' })"
$S/ui.sh $RUN click "getByRole('main').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN wait "getByRole('dialog', { name: 'Add stack' })"
```

- **Open a folder without a compose file.** Type a path and choose `Open`. The dialog says "This folder has no compose file." and `Add this folder` is disabled.

```sh
$S/ui.sh $RUN fill "getByLabel('Folder path')" "${DIR%/demo/*}"
$S/ui.sh $RUN click "getByRole('button', { name: 'Open', exact: true })"
$S/ui.sh $RUN wait "getByRole('button', { name: 'demo', exact: true })"
$S/ui.sh $RUN wait "getByText('This folder has no compose file.')"
$S/ui.sh $RUN wait "locator('button:disabled', { hasText: 'Add this folder' })"
```

- **Click through folders.** Inside `demo`, the stack folder has a "Compose file" badge. Opening it clears the "no compose file" text and enables `Add this folder`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'demo', exact: true })"
$S/ui.sh $RUN wait "getByRole('listitem').filter({ hasText: '$RUN-demo' }).getByText('Compose file')"
$S/ui.sh $RUN click "getByRole('button', { name: '$RUN-demo', exact: true })"
$S/ui.sh $RUN gone "getByText('This folder has no compose file.')"
```

- **Add it.** The dialog closes and the stack's page opens. The status is "Not deployed". The data file has one entry with engine `docker` and the folder.

```sh
$S/ui.sh $RUN select "getByRole('dialog').getByLabel('Run with')" docker
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo', level: 1 })"
$S/ui.sh $RUN wait "getByRole('main').getByText('Not deployed', { exact: true })"
jq -c '.[] | {engine, dir}' "$DATA"
```

- **Add it again from the sidebar.** The dialog stays open and shows "that stack is already on the dashboard". `Cancel` closes it. The data file still has one entry.

```sh
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$DIR"
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('No folders inside.')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('dialog').getByText('that stack is already on the dashboard')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Cancel' })"
$S/ui.sh $RUN gone "getByRole('dialog')"
jq length "$DATA"
```

- **Add a typed path without opening it.** Open one folder, then type another and choose `Add this folder` right away. A path that does not exist is refused with "no compose file in /no/such/folder", and a relative path with "the directory must be an absolute path". The data file still has one entry. The real path is then added, not the folder that was open.

```sh
TYPED=$($S/stack.sh $RUN typed)
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$DIR"
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('No folders inside.')"
$S/ui.sh $RUN fill "getByLabel('Folder path')" /no/such/folder
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('dialog').getByText('no compose file in /no/such/folder')"
$S/ui.sh $RUN fill "getByLabel('Folder path')" relative
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('dialog').getByText('the directory must be an absolute path')"
jq length "$DATA"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$TYPED"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-typed', level: 1 })"
jq -r '.[-1].dir' "$DATA"
```

- **Choose another engine.** This needs a second installed engine, here Podman. The new entry in the data file has engine `podman`, and so does the `Run with` box on the stack's page.

```sh
OTHER=$($S/stack.sh $RUN other)
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$OTHER"
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('No folders inside.')"
$S/ui.sh $RUN select "getByRole('dialog').getByLabel('Run with')" podman
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-other', level: 1 })"
$S/ui.sh $RUN eval "document.querySelector('.engine select').value"
jq -c '.[-1] | {engine, dir}' "$DATA"
```

- **Add a suggestion.** Start a stack outside the dashboard, then open the dialog. It is listed under "Already on this machine" with its engine and folder. `Add` opens its page, which already says "Running".

```sh
FOUND=$($S/stack.sh $RUN found)
docker compose --project-directory "$FOUND" up -d
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN click "getByRole('listitem').filter({ hasText: '$RUN-found' }).getByRole('button', { name: 'Add', exact: true })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-found', level: 1 })"
$S/ui.sh $RUN wait "getByRole('main').getByText('Running', { exact: true })"
```

- **Add a suggestion with its own project and file name.** The picker says this folder has no compose file, because `app.yaml` is not a standard name. The suggestion works anyway. The data file entry has `project` and `files`.

```sh
ODD=$($S/stack.sh $RUN odd); mv "$ODD/compose.yaml" "$ODD/app.yaml"
docker compose -p $RUN-pinned -f "$ODD/app.yaml" up -d
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$ODD"
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('No folders inside.')"
$S/ui.sh $RUN wait "getByText('This folder has no compose file.')"
$S/ui.sh $RUN click "getByRole('listitem').filter({ hasText: '$RUN-pinned' }).getByRole('button', { name: 'Add', exact: true })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-pinned', level: 1 })"
$S/ui.sh $RUN wait "getByRole('main').getByText('Running', { exact: true })"
jq -c '.[-1] | {project, files}' "$DATA"
```

- **Remove a stack.** The dialog says "Containers keep running and files stay where they are." After `Remove` the page is "All stacks" and the stack is gone from the table and the sidebar.

```sh
$S/ui.sh $RUN click "getByRole('navigation').getByRole('link', { name: '$RUN-found' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-found', level: 1 })"
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Remove from dashboard…' })"
$S/ui.sh $RUN wait "getByRole('dialog').getByText('Containers keep running and files stay where they are.')"
$S/ui.sh $RUN click "getByRole('dialog').getByRole('button', { name: 'Remove', exact: true })"
$S/ui.sh $RUN wait "getByRole('heading', { name: 'All stacks' })"
$S/ui.sh $RUN gone "getByRole('link', { name: '$RUN-found' })"
```

- **Proof.** The screenshot shows `demo`, `typed`, `other` and `pinned` and no `found`. The data file agrees. The engine still lists both containers of `found` as "Up", and its file is still there. The dialog offers it again as a suggestion.

```sh
$S/ui.sh $RUN shot after-remove
jq -r '.[].dir' "$DATA"
$S/engine.sh $RUN ps found
ls "$FOUND"
$S/ui.sh $RUN click "getByRole('navigation').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN wait "getByRole('listitem').filter({ hasText: '$RUN-found' })"
$S/ui.sh $RUN press Escape
$S/ui.sh $RUN gone "getByRole('dialog')"
$S/stop.sh $RUN
```

- **Stay in the stacks folder.** This needs a run with `--limit`. The dialog starts in the stacks folder. A running stack in `stacks-old` next to it is not suggested, and adding it by path says "is outside the stacks folder". A normal stack is added as usual.

```sh
RUN=$($S/start.sh --engine docker --limit)
DIR=$($S/stack.sh $RUN demo); WORK="${DIR%/stacks/*}"
OUT="$WORK/stacks-old/$RUN-out"; mkdir -p "$OUT"; cp "$DIR/compose.yaml" "$OUT/"
docker compose --project-directory "$OUT" up -d worker
$S/ui.sh $RUN open
$S/ui.sh $RUN click "getByRole('main').getByRole('button', { name: 'Add stack' })"
$S/ui.sh $RUN wait "getByRole('button', { name: 'demo', exact: true })"
curl -s "$(sed -n 's/^URL=//p' "$WORK/instance.env")/api/suggestions" | jq -c "map(select(.project == \"$RUN-out\"))"    # []
$S/ui.sh $RUN gone "getByRole('listitem').filter({ hasText: '$RUN-out' })"
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$OUT"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('dialog').getByText('$OUT is outside the stacks folder $WORK/stacks')"
$S/ui.sh $RUN shot refused-add
$S/ui.sh $RUN fill "getByLabel('Folder path')" "$DIR"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add this folder' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-demo', level: 1 })"
```

- **A saved stack that reaches outside.** Point `.env` at a file outside after the stack was added. The page says "Not allowed" with the path, shows no file text and disables `Deploy`. Other stacks still work. `Remove from dashboard…` works, and the files stay.

```sh
OK=$($S/seed.sh $RUN fine)
mv "$OUT/compose.yaml" "$OUT/secret.txt"; ln -s "$OUT/secret.txt" "$DIR/.env"
$S/ui.sh $RUN reload
$S/ui.sh $RUN wait "getByRole('main').getByText('Not allowed', { exact: true })"
$S/ui.sh $RUN wait "getByRole('alert').getByText('leads to $OUT/secret.txt, which is outside the stacks folder')"
$S/ui.sh $RUN wait "locator('button:disabled', { hasText: /^Deploy$/ })"
$S/ui.sh $RUN shot refused-saved
$S/ui.sh $RUN click "getByRole('link', { name: 'Stackyard' })"
$S/ui.sh $RUN wait "getByRole('row').filter({ hasText: '$RUN-demo' }).getByText('Not allowed')"
$S/ui.sh $RUN wait "getByRole('row').filter({ hasText: '$RUN-fine' }).getByText('Not deployed', { exact: true })"
$S/ui.sh $RUN shot refused-overview
$S/ui.sh $RUN click "getByRole('navigation').getByRole('link', { name: '$RUN-demo' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Remove from dashboard…' })"
$S/ui.sh $RUN click "getByRole('dialog').getByRole('button', { name: 'Remove', exact: true })"
$S/ui.sh $RUN gone "getByRole('link', { name: '$RUN-demo' })"
ls "$DIR" "$OUT"
$S/stop.sh $RUN
```

## Gotchas

- "Already on this machine" also lists the user's own stacks and those of other runs. Always pick the row by your run ID. Never click a bare `Add`.
- "This folder has no compose file." and the disabled button are about the opened folder. While the box holds another path, `Add this folder` is enabled and the server does the check. With an empty box it is disabled.
- Two buttons are named `Add stack` while the dashboard is empty. Scope to `main` or `navigation`.
- `Open` needs an absolute path. `~` and relative paths give "the directory must be an absolute path". A missing folder gives "no such file or directory" with `Open` and "no compose file in …" with `Add this folder`.
- `Run with` only applies to `Add this folder`. A suggestion uses the engine it was found on.
- `Run with` is hidden when only one engine is installed.
- A folder with containers on Docker that is added with Podman says "Not deployed". Stackyard looks only at the chosen engine.
- Removing and adding the same folder gives the same stack ID.
