# Edit files and save

The Configure tab lets a user edit a stack's compose files and `.env` as text, checks them with the compose tool, and saves them without overwriting changes made elsewhere.

## Sub-features

- `file-pick` switches between the compose file, the override file and `.env` with one button per file. `.env` is offered as `.env (new)` when it does not exist.
- `file-type` edits text. A `•` marks a changed file, and the footer says `Unsaved: …`.
- `file-save` saves every changed file with `Save` or Cmd/Ctrl-S.
- `file-deploy` saves and then deploys with `Save and deploy`.
- `file-discard` puts back the text from disk.
- `file-check` shows what is wrong under the editor shortly after typing stops.
- `file-refuse` refuses to save an invalid file, and offers `Save anyway`.
- `file-conflict` notices that a file changed on disk and asks which version to keep.
- `file-keep` keeps unsaved edits while the user looks at another stack, and warns before the page reloads.
- `file-binary` refuses to edit a file that is not UTF-8.

## How to get to it (user POV)

- Open a stack in the sidebar and choose the `Configure` tab. The editor is next to the form.
- Choose a file with the buttons above the form.
- When a stack has a config error, its `Services` tab links to `Open the configuration`.

## Driving it with playwright-cli

Preconditions: `$S`, `$RUN` and `$E` are set as in SKILL.md and `$S/doctor.sh $RUN` says `HEALTHY`. The engine is Docker. Only the last step deploys.

```sh
DIR=$($S/stack.sh $RUN files)
printf 'services:\n  web:\n    environment:\n      EXTRA: "1"\n' > "$DIR/compose.override.yaml"
ID=$($S/seed.sh $RUN files)
cp "$DIR/compose.yaml" "$E/files-before.yaml"
cp "$DIR/compose.override.yaml" "$E/override-before.yaml"
OTHER=$($S/seed.sh $RUN other)
```

- **See the files.** There are three buttons: `compose.yaml`, `compose.override.yaml` and `.env (new)`. The folder has no `.env` yet.

```sh
$S/ui.sh $RUN open "#/stack/$ID/configure"
$S/ui.sh $RUN wait "getByRole('button', { name: 'compose.override.yaml' })"
$S/ui.sh $RUN wait "getByRole('button', { name: '.env (new)' })"
ls -A "$DIR"
```

- **Create `.env` and save with the keyboard.** The button changes to `.env •` while typing and to `.env` after saving. The file now exists with mode `-rw-------`.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: '.env (new)' })"
$S/ui.sh $RUN click "getByLabel('Contents of .env')"
$S/ui.sh $RUN type LEVEL=7
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN wait "getByRole('button', { name: '.env •' })"
$S/ui.sh $RUN wait "getByText('Unsaved: .env')"
$S/ui.sh $RUN press ControlOrMeta+s
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
$S/ui.sh $RUN wait "getByRole('button', { name: '.env', exact: true })"
cat "$DIR/.env"
ls -l "$DIR/.env"
```

- **Change two files, then discard.** The footer names both. After `Discard` the files on disk are as they were.

```sh
$S/ui.sh $RUN click "locator('.cm-line', { hasText: 'LEVEL=7' })"
$S/ui.sh $RUN press End
$S/ui.sh $RUN type 77
$S/ui.sh $RUN click "getByRole('button', { name: 'compose.override.yaml' })"
$S/ui.sh $RUN fill "getByLabel('EXTRA value')" 2
$S/ui.sh $RUN wait "getByText('Unsaved: compose.override.yaml, .env')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Discard' })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: /EXTRA: .1./ })"
cat "$DIR/.env"
diff "$E/override-before.yaml" "$DIR/compose.override.yaml"
```

- **Type a key that does not exist.** The message under the editor says `additional properties 'imagex' not allowed`. Nothing was saved yet.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'compose.yaml', exact: true })"
$S/ui.sh $RUN click "locator('.cm-line', { hasText: 'httpd -f' })"
$S/ui.sh $RUN press End
$S/ui.sh $RUN press Enter
$S/ui.sh $RUN type "imagex: 1"
$S/ui.sh $RUN wait "locator('.lint', { hasText: /additional properties .imagex. not allowed/ })"
```

- **Try to save it.** A notice says `compose.yaml was not saved.` with the same reason. `diff` prints nothing, so the file is untouched.

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Save', exact: true })"
$S/ui.sh $RUN wait "getByText('compose.yaml was not saved.')" 30
$S/ui.sh $RUN shot files-refused
diff "$E/files-before.yaml" "$DIR/compose.yaml"
```

- **Save anyway.** The file is written with `imagex: 1`, and the page says `The compose tool rejects these files.`

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Save anyway' })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
$S/ui.sh $RUN wait "getByText('The compose tool rejects these files.')" 30
grep imagex "$DIR/compose.yaml"
```

- **Go to the file from the error.** The `Services` tab shows no services, only the link back.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: 'Services', exact: true })"
$S/ui.sh $RUN click "getByRole('link', { name: 'Open the configuration' })"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'imagex' })"
```

- **Break the YAML itself.** The form is replaced by `The form comes back once the YAML is valid.` and the parser's message is under the editor. `Discard` brings the form back.

```sh
$S/ui.sh $RUN click "locator('.cm-line', { hasText: 'imagex' })"
$S/ui.sh $RUN press End
$S/ui.sh $RUN type ": ["
$S/ui.sh $RUN wait "getByText('The form comes back once the YAML is valid.')"
$S/ui.sh $RUN wait "locator('.lint', { hasText: 'Nested mappings are not allowed' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Discard' })"
$S/ui.sh $RUN wait "getByLabel('GREETING value')"
```

- **Change the file elsewhere, with no unsaved edits.** The page looks at the disk again when its window gets focus. The headless window never loses focus, so the second command sends that event. The editor follows the disk without asking.

```sh
cp "$E/files-before.yaml" "$DIR/compose.yaml"
$S/ui.sh $RUN eval "() => { window.dispatchEvent(new Event('focus')) }"
$S/ui.sh $RUN gone "locator('.cm-line', { hasText: 'imagex' })"
$S/ui.sh $RUN gone "getByText('The compose tool rejects these files.')"
```

- **Change the file elsewhere while editing, and load the disk's version.** `Save` is refused with `compose.yaml changed on disk while you were editing.` The disk still has no `mine`. After the choice, the editor has the new comment, and the last command prints `hello`.

```sh
$S/ui.sh $RUN fill "getByLabel('GREETING value')" mine
echo '# changed elsewhere' >> "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Save', exact: true })"
$S/ui.sh $RUN wait "getByText('compose.yaml changed on disk while you were editing.')" 30
$S/ui.sh $RUN shot files-conflict
grep GREETING "$DIR/compose.yaml"
$S/ui.sh $RUN click "getByRole('button', { name: 'Load the version on disk' })"
$S/ui.sh $RUN wait "locator('.cm-line', { hasText: 'changed elsewhere' })"
$S/ui.sh $RUN eval "e => e.value" "getByLabel('GREETING value')"
```

- **Do it again and keep yours.** This time the window focus alone brings up the notice. Your text replaces the file: `second change` is gone and `mine` is there.

```sh
$S/ui.sh $RUN fill "getByLabel('GREETING value')" mine
echo '# second change' >> "$DIR/compose.yaml"
$S/ui.sh $RUN eval "() => { window.dispatchEvent(new Event('focus')) }"
$S/ui.sh $RUN click "getByRole('button', { name: 'Keep mine and overwrite' })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')" 30
$S/ui.sh $RUN gone "getByText('compose.yaml changed on disk while you were editing.')"
diff "$E/files-before.yaml" "$DIR/compose.yaml" | tee "$E/overwrite.diff"
```

- **Look at another stack with unsaved edits.** The other stack has no unsaved edits. Back on the first, the text is still there and the `Configure` tab has a `•`. The disk still says `mine`.

```sh
$S/ui.sh $RUN fill "getByLabel('GREETING value')" kept
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-other' })"
$S/ui.sh $RUN wait "getByRole('heading', { name: '$RUN-other' })"
$S/ui.sh $RUN wait "getByText('All changes are saved.')"
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-files' })"
$S/ui.sh $RUN wait "getByText('Unsaved: compose.yaml')"
$S/ui.sh $RUN wait "getByTitle('Unsaved changes')"
$S/ui.sh $RUN eval "e => e.value" "getByLabel('GREETING value')"
grep GREETING "$DIR/compose.yaml"
```

- **Reload with unsaved edits.** The browser asks first. Staying keeps the edits.

```sh
$S/ui.sh $RUN reload
$S/ui.sh $RUN dialog-dismiss
$S/ui.sh $RUN wait "getByText('Unsaved: compose.yaml')"
```

- **Open a file that is not UTF-8.** The other stack gets an override file with a Latin-1 `é`. The page says `compose.override.yaml cannot be edited here.` and there is no editor. Both checksums are the same.

```sh
BIN=$(dirname "$(dirname "$DIR")")/other/$RUN-other/compose.override.yaml
printf 'services:\n  web:\n    environment:\n      EXTRA: "caf\351"\n' > "$BIN"
shasum "$BIN"
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-other' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'compose.override.yaml' })"
$S/ui.sh $RUN wait "getByText('compose.override.yaml cannot be edited here.')"
$S/ui.sh $RUN wait "getByText('this file is not UTF-8 text')"
$S/ui.sh $RUN gone "locator('.cm-editor')"
$S/ui.sh $RUN shot files-not-utf8
shasum "$BIN"
```

- **Save and deploy.** The edit from before is saved and the output panel ends with `Deployed`.

```sh
$S/ui.sh $RUN click "getByRole('link', { name: '$RUN-files' })"
$S/ui.sh $RUN wait "getByText('Unsaved: compose.yaml')"
$S/ui.sh $RUN click "getByRole('button', { name: 'Save and deploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN wait "getByText('All changes are saved.')"
```

- **Proof.** Compare the files with the copies and ask the engine what the container got.

```sh
$S/ui.sh $RUN shot files-deployed
diff "$E/files-before.yaml" "$DIR/compose.yaml" | tee "$E/files.diff"
diff "$E/override-before.yaml" "$DIR/compose.override.yaml"
$S/engine.sh $RUN inspect files web .Config.Env | tee "$E/files-env.json"
```

The first diff has the changed line `GREETING: 'kept'` and the added `# changed elsewhere`, nothing more. The second diff is empty. The container has `GREETING=kept` from `compose.yaml`, `EXTRA=1` from the override file and `LEVEL=7` from `.env`.

## Gotchas

- Stackyard does not watch files. It rereads them on window focus, on a container change, on a save and when a stack is opened. After changing a file from the shell, send the focus event or press `Save`. A notice can also appear by itself, because a container change anywhere on the engine makes the page reread.
- The editor closes brackets and quotes and indents after Enter. Typing `[` gives `[]`. Check the text that came out.
- Use `click` on a `.cm-line`, then `press End` and `type`. `fill` on the editor replaces the whole file.
- `Save anyway` skips the compose check only. The next `diff` shows a broken file, so put it back before you deploy.
- Saving checks the stack as a whole. A broken or non-UTF-8 override file also makes saving `compose.yaml` fail, with the override's error.
- A file with Windows line endings keeps them after a save.
- `getByRole('button', { name: 'Save', exact: true })` needs `exact`, because `Save and deploy` and `Save anyway` also match.
- While the reload question is open, commands such as `snapshot` are blocked. Answer it with `dialog-dismiss` or `dialog-accept`. Accepting loses the edits.
