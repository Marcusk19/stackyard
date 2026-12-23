# Edit a service with the form

The Configure tab shows each service as a form next to the YAML, and every form edit changes only the characters it needs in that YAML.

## Sub-features

- `form-single` changes Image, Command and Restart. Clearing Image or Command removes the key.
- `form-change` changes a port, volume, variable or label, including its name.
- `form-add` adds a row. Enter adds it and opens another empty row. Tab out of the row adds it and closes. Escape or ✕ closes without adding. `NAME=value` typed in the name box is split at the first `=`.
- `form-volume` shows a volume as one box in two halves, `This server (host)` and `Container`, with a `Read-only` tick box. Other options such as `z` are listed and kept. An anonymous volume (`/data`) or other odd value stays one box.
- `form-volume-add` opens a new box with a folder panel under it, only after `Add volume`. Opening a folder and choosing it are separate. Both sides take typed text, which also filters the list. `Managed storage` picks or names a named volume, and adds it under the top-level `volumes:`. `New folder` only writes the path: the engine makes the folder on deploy.
- `form-volume-limits` says why the container side has no list (not running, no shell, folder missing) and still takes a typed path.
- `form-remove` removes a row with its ✕ button.
- `form-services` switches between services with one button per service.
- `form-locked` shows values it cannot change safely as plain text: block scalars, list commands, long-form ports, aliases and merge keys.
- `form-shared` shows an Image, Command or Restart that comes from a merge key as `VALUE (shared)`. Setting one overrides it for that service only.
- `form-restore` puts back a port, volume or name that was emptied.
- `form-sync` keeps form and YAML the same in both directions.
- `form-keep` leaves comments, blank lines and quoting alone.

## How to get to it (user POV)

- Open a stack in the sidebar and choose the `Configure` tab.
- On the `Services` tab, choose `Configure` next to a service. The form opens on that service.

## Driving it with playwright-cli

Preconditions: `$S`, `$RUN` and `$E` are set as in SKILL.md and `$S/doctor.sh $RUN` says `HEALTHY`. Nothing here needs a deploy.

```sh
DIR=$($S/stack.sh $RUN form)
ID=$($S/seed.sh $RUN form)
cp "$DIR/compose.yaml" "$E/form-before.yaml"
```

- **Open from a service.** The `worker` button is pressed, so the form shows that service.

```sh
$S/ui.sh $RUN open "#/stack/$ID/services"
$S/ui.sh $RUN click "locator('article', { hasText: 'worker' }).getByRole('button', { name: 'Configure' })"
$S/ui.sh $RUN wait "getByRole('button', { name: 'worker', exact: true, pressed: true })"
```

- **Open from the tab and switch service.** The `web` button is pressed and its first variable is on the form.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: 'Services', exact: true })"
$S/ui.sh $RUN click "getByRole('link', { name: 'Configure', exact: true })"
$S/ui.sh $RUN click "getByRole('button', { name: 'web', exact: true })"
$S/ui.sh $RUN wait "getByRole('button', { name: 'web', exact: true, pressed: true })"
$S/ui.sh $RUN wait "getByLabel('GREETING value')"
```

- **Change single values.** Each edit shows up in the YAML at once. `# pinned` is still behind the image.

```sh
$S/ui.sh $RUN fill "getByLabel('Image', { exact: true })" docker.io/library/busybox:1.37
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'busybox:1.37   # pinned' })"
$S/ui.sh $RUN fill "getByLabel('Command', { exact: true })" "httpd -f -p 80 -v"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'command: httpd -f -p 80 -v' })"
$S/ui.sh $RUN select "getByRole('combobox', { name: 'Restart' })" unless-stopped
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'restart: unless-stopped' })"
```

- **Change a variable's value and another's name.** The single quotes around the greeting stay. The renamed variable keeps its value and its place.

```sh
$S/ui.sh $RUN fill "getByLabel('GREETING value')" bonjour
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /GREETING: 'bonjour'/ })"
$S/ui.sh $RUN fill "getByLabel('Environment 2 name')" DEPTH
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'DEPTH: \${LEVEL:-3}' })"
```

- **Add variables.** After the first Enter the row is empty again and ready for the next one. `TOKEN` gets the value `abc=1`. `no` is quoted for you, because YAML would read it as false. Escape drops `NEVER`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Add variable' })"
$S/ui.sh $RUN fill "getByLabel('New name')" TOKEN=abc=1
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'TOKEN: abc=1' })"
$S/ui.sh $RUN fill "getByLabel('New name')" MODE
$S/ui.sh $RUN fill "getByLabel('New value')" no
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /MODE: .no./ })"
$S/ui.sh $RUN fill "getByLabel('New name')" NEVER
$S/ui.sh $RUN press Escape
$S/ui.sh $RUN gone "getByLabel('New name')"
$S/ui.sh $RUN gone "locator('.cm-line', { hasText: 'NEVER' })"
```

- **Add ports.** New ports are written in double quotes.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Add port' })"
$S/ui.sh $RUN fill "getByLabel('New value')" 9443:443
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN fill "getByLabel('New value')" 9444:444
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN press Escape
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /- .9444:444./ })"
```

- **Add a volume by clicking.** There is no panel before the click. Container folders need a running container, so this uses a deployed stack. `Open` goes into a folder, `Use` chooses it and moves to the other side. Nothing is written before the last click.

```sh
VDIR=$($S/stack.sh $RUN vol); mkdir -p "$VDIR/config/nginx"
VID=$($S/seed.sh $RUN vol)
$S/ui.sh $RUN open "#/stack/$VID/configure"
$S/ui.sh $RUN gone "locator('.panel')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN click "getByRole('button', { name: 'Add volume' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'Open config' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'Use ./config' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'Open etc' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'Use /etc' })"
$S/ui.sh $RUN wait "getByText('The container sees ./config at /etc.')"
$S/ui.sh $RUN shot form-volume
$S/ui.sh $RUN fill "getByLabel('New volume, folder in the container')" /conf
$S/ui.sh $RUN click "getByRole('checkbox', { name: /^Read-only: the container/ })"
$S/ui.sh $RUN click "locator('.panel').getByRole('button', { name: 'Add volume' })"
$S/ui.sh $RUN gone "locator('.panel')"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: '- ./config:/conf:ro' })"
```

- **Add managed storage.** Two places change: the service, and a new top-level `volumes:`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Add volume' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'Managed storage' })"
$S/ui.sh $RUN click "getByRole('option', { name: 'New storage' })"
$S/ui.sh $RUN fill "getByLabel('New storage name')" cache
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN fill "getByLabel('New volume, folder in the container')" /cache
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: '- cache:/cache' })"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /^  cache:$/ })"
```

- **Change a volume, then deploy.** Typing in a half opens no panel. The engine shows `/conf` with `RW` false, and a volume called `$RUN-vol_cache` at `/store`.

```sh
$S/ui.sh $RUN fill "getByLabel('Volume 2, in the container')" /store
$S/ui.sh $RUN gone "locator('.panel')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Save and deploy' })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/engine.sh $RUN inspect vol web '.Mounts | map([.Type, .Source, .Destination, .RW])'
```

- **Type a volume for a service that is not running.** Back on the first stack, which is not deployed, the panel says `web is not running, so its folders cannot be listed. You can still type a path.`

```sh
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-form' })"
$S/ui.sh $RUN click "getByRole('link', { name: 'Configure', exact: true })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add volume' })"
$S/ui.sh $RUN wait "getByText('web is not running, so its folders cannot be listed.')"
$S/ui.sh $RUN fill "getByLabel('New volume, folder on this server (host)')" ./html
$S/ui.sh $RUN fill "getByLabel('New volume, folder in the container')" /www
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: '- ./html:/www' })"
```

- **Add a label, then the same one again.** The second is refused with `team is already set.` ✕ closes the row.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Add label' })"
$S/ui.sh $RUN fill "getByLabel('New name')" team=ops
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'team: ops' })"
$S/ui.sh $RUN fill "getByLabel('New name')" team=dev
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByText('team is already set.')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Cancel' })"
$S/ui.sh $RUN gone "getByText('team is already set.')"
```

- **Remove rows.** Both lines leave the YAML.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Remove TOKEN' })"
$S/ui.sh $RUN gone "locator('.cm-line', { hasText: 'TOKEN' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Remove 9444:444' })"
$S/ui.sh $RUN gone "locator('.cm-line', { hasText: '9444' })"
```

- **Empty a port and a name with Backspace.** Every keystroke is applied to the YAML, but leaving an empty box puts back what was there when you entered it. Both `eval` commands print the old text: the port that `grep` shows, and `GREETING`.

```sh
grep '# public' "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByLabel('Ports 1', { exact: true })"
$S/ui.sh $RUN press End
$S/ui.sh $RUN run-code "async page => { for (let i = 0; i < 12; i++) await page.keyboard.press('Backspace') }"
$S/ui.sh $RUN press Tab
$S/ui.sh $RUN eval "e => e.value" "getByLabel('Ports 1', { exact: true })"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /:80.  # public/ })"
$S/ui.sh $RUN click "getByLabel('Environment 1 name')"
$S/ui.sh $RUN press End
$S/ui.sh $RUN run-code "async page => { for (let i = 0; i < 12; i++) await page.keyboard.press('Backspace') }"
$S/ui.sh $RUN press Tab
$S/ui.sh $RUN eval "e => e.value" "getByLabel('Environment 1 name')"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /GREETING: .bonjour./ })"
```

- **Clear a value.** On `worker`, an empty Command removes the `command` key once you leave the box.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'worker', exact: true })"
$S/ui.sh $RUN fill "getByLabel('Command', { exact: true })" ""
$S/ui.sh $RUN press Tab
$S/ui.sh $RUN gone "locator('.cm-line', { hasText: 'echo tick' })"
```

- **Type in the YAML.** The form follows. The last command prints `docker.io/library/busybox:1.36-musl`.

```sh
$S/ui.sh $RUN click "locator('.cm-line', { hasText: 'busybox:1.36' })"
$S/ui.sh $RUN press End
$S/ui.sh $RUN type -- -musl
$S/ui.sh $RUN eval "e => e.value" "getByLabel('Image', { exact: true })"
```

- **See locked values.** This stack uses every kind. The snapshot of `web` shows Command `httpd -f -p 80`, port `18099:80` and variable `<<: *common` as text titled `Edit this in the YAML`, not as text boxes. `OWN` and port `18098:81` are still text boxes.

```sh
LOCKED=$($S/stack.sh $RUN locked)
cat > "$LOCKED/compose.yaml" <<'Y'
x-common: &common
  TZ: UTC
x-base: &base
  image: docker.io/library/busybox:1.36
  command: sleep 60
  restart: always
  environment:
    SHARED: "1"
services:
  web:
    image: &img docker.io/library/busybox:1.36
    command: >
      httpd -f
      -p 80
    ports:
      - target: 80
        published: "18099"
      - "18098:81"
    environment:
      <<: *common
      OWN: "yes"  # mine
  job:
    image: *img
    command: ["sleep", "60"]
  merged:
    <<: *base
  twin: *base
  listy:
    image: docker.io/library/busybox:1.36
    environment: # as a list
      - FIRST=1
      - "SECOND=two words"   # second
    volumes: [ "./a:/a" ]
Y
cp "$LOCKED/compose.yaml" "$E/locked-before.yaml"
LID=$($S/seed.sh $RUN locked)
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-locked' })"
$S/ui.sh $RUN wait "getByLabel('OWN value')"
$S/ui.sh $RUN snapshot "locator('.service-form')"
$S/ui.sh $RUN shot form-locked
```

- **Try to change a shared value.** The image has an anchor that `job` uses. The form says `This value is shared or written in a way the form cannot change safely. Edit it in the YAML.` The footer still says `All changes are saved.`

```sh
$S/ui.sh $RUN fill "getByLabel('Image', { exact: true })" busybox:1.37
$S/ui.sh $RUN wait "getByText('This value is shared or written in a way')"
$S/ui.sh $RUN wait "getByText('All changes are saved.')"
```

- **Look at the other locked services.** `job` shows Image `*img` and Command `sleep, 60` as text. `merged` shows `SHARED: 1 (shared, edit in the YAML)` and has no `Add variable` button.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'job', exact: true })"
$S/ui.sh $RUN wait "locator('.locked', { hasText: '*img' })"
$S/ui.sh $RUN wait "locator('.locked', { hasText: 'sleep, 60' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'merged', exact: true })"
$S/ui.sh $RUN wait "getByText('SHARED: 1 (shared, edit in the YAML)')"
$S/ui.sh $RUN gone "getByRole('button', { name: 'Add variable' })"
```

- **Override a shared value.** `merged` gets everything from `<<: *base`. Its Image and Command boxes are empty with the shared value as the hint, and Restart says `always (shared)`. Choosing `unless-stopped` adds one line to `merged`. Choosing the empty entry again is refused with `Removing this would bring back a shared value. Edit it in the YAML.`

```sh
$S/ui.sh $RUN wait "getByPlaceholder('docker.io/library/busybox:1.36 (shared)')"
$S/ui.sh $RUN wait "getByPlaceholder('sleep 60 (shared)')"
$S/ui.sh $RUN eval "e => e.selectedOptions[0].textContent" "getByRole('combobox', { name: 'Restart' })"
$S/ui.sh $RUN shot form-shared
$S/ui.sh $RUN select "getByRole('combobox', { name: 'Restart' })" unless-stopped
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'restart: unless-stopped' })"
$S/ui.sh $RUN select "getByRole('combobox', { name: 'Restart' })" ""
$S/ui.sh $RUN wait "getByText('Removing this would bring back a shared value.')"
```

- **Try to change Restart on a service that is only an alias.** The form says `This service is shared through a YAML anchor. Edit it in the YAML.` The box goes back to `Not set`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'twin', exact: true })"
$S/ui.sh $RUN select "getByRole('combobox', { name: 'Restart' })" "no"
$S/ui.sh $RUN wait "getByText('This service is shared through a YAML anchor.')"
$S/ui.sh $RUN eval "e => e.selectedOptions[0].textContent" "getByRole('combobox', { name: 'Restart' })"
```

- **Edit next to locked values, and in list style.** `OWN` changes and its comment stays. In `listy` the list stays a list and `[ … ]` stays on one line.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'web', exact: true })"
$S/ui.sh $RUN fill "getByLabel('OWN value')" no
$S/ui.sh $RUN click "getByRole('button', { name: 'listy', exact: true })"
$S/ui.sh $RUN fill "getByLabel('SECOND value')" "3 words"
$S/ui.sh $RUN click "getByRole('button', { name: 'Add volume' })"
$S/ui.sh $RUN fill "getByLabel('New volume, folder on this server (host)')" ./b
$S/ui.sh $RUN fill "getByLabel('New volume, folder in the container')" /b
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN click "getByRole('button', { name: 'Save', exact: true })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
diff "$E/locked-before.yaml" "$LOCKED/compose.yaml" | tee "$E/locked.diff"
docker compose -f "$LOCKED/compose.yaml" config --format json | jq -c '.services | map_values(.restart)'
```

The diff has one added line, `restart: unless-stopped`, and three changed lines: `OWN: "no"  # mine`, `- "SECOND=3 words"   # second` and `volumes: [ "./a:/a", ./b:/b ]`. Compose reads `unless-stopped` for `merged` and still `always` for `twin`.

- **Proof.** Go back to the first stack, where the edits are still unsaved. Take a screenshot, save, and compare the file on disk with the copy.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-form' })"
$S/ui.sh $RUN wait "getByText('Unsaved: compose.yaml')"
$S/ui.sh $RUN shot form-edited
$S/ui.sh $RUN click "getByRole('button', { name: 'Save', exact: true })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
diff "$E/form-before.yaml" "$DIR/compose.yaml" | tee "$E/form.diff"
```

The diff shows only what you edited. `# pinned` is on the new image line. The top comment, `# public`, `# tuned by hand` and the blank line are not in the diff, so they did not change. `NEVER` and `TOKEN` are nowhere.

## Gotchas

- **Known failure: emptying an Image that overrides a shared one.** On a service with `<<: *base` and its own `image: busybox:1.37`, delete the image with Backspace and leave the box. The form says `Removing this would bring back a shared value.` and the box is empty, but the YAML keeps the last letter, `image: "b"`. Typing `xy` into an empty shared Image and deleting it leaves `image: x`. Check the YAML line, and use `Discard`.
- After deleting a name down to one that exists (`GO` to `G`), the box gets `GO` back but `G is already set.` stays on the page. The YAML is right.
- After a refused Restart, choosing another refused value leaves that value in the box. The message is still there and the YAML does not change.
- A service that is only an alias (`twin: *base`) shows empty boxes and `Not set`, without `(shared)`.
- A restored value can come back in double quotes. `- 8081:81` becomes `- "8081:81"`, so the file counts as changed.
- Undo in the editor after a restore steps back through the half-deleted text.
- A new volume that was not added with its own `Add volume` button is dropped when you switch service, file or tab.
- In a container, Stackyard lists only `STACKS_DIR` on the host side, since the rest is its own filesystem.
- `getByLabel('Restart', { exact: true })` finds nothing. Use the `combobox` role.
- Use `exact: true` for `Image` and `Command`, and for service buttons.
- `click` rejects a locator with `has: page.getBy…`, although `wait` accepts it. Use `hasText`.
- Text that starts with a dash needs `type -- -text`.
- The form shows the services of the file that is open, not the merged result of all files.
- Form edits are not on disk until you save. Compare files only after `All changes are saved.`
