# Image updates

A stack's page says "Update available" on every service whose tag points at a newer image in its registry, and makes `Pull and redeploy` the button to press.

## Sub-features

- `update-badge` marks the service and the stack's header, and highlights `Pull and redeploy` on both. "Changes" stays off, because `Deploy` alone would not fetch the image.
- `update-clears` removes the badge right after a pull, however it was done.
- `update-check-now` asks the registries again.
- `update-unknown` says quietly under the services what could not be checked, and why.
- `update-skipped` never checks services that are built, pinned, not deployed or kept from being pulled.
- `update-quiet` asks no registry for "All stacks" or the sidebar, and asks again only after 6 hours for an open stack.

## How to get to it (user POV)

- Choose a stack. The badges appear on the `Services` tab about a second later.
- Choose `More`, then `Check for updates`, in the stack's header.

## Driving it with playwright-cli

An older image gets the tag that `web` uses, so the registry has a newer one. `1.36.0` from this registry is a tag that only this file uses. The same steps work on Docker and on Podman.

```sh
ENGINE=docker; CLI=docker      # or: ENGINE=podman; CLI=podman
R=public.ecr.aws/docker/library/busybox
$CLI pull $R:1.35.0; $CLI tag $R:1.35.0 $R:1.36.0
RUN=$($S/start.sh --engine $ENGINE)
DIR=$($S/stack.sh $RUN demo); ID=$($S/seed.sh $RUN demo)
sed "s#docker.io/library/busybox:1.36   \# pinned#$R:1.36.0#" "$DIR/compose.yaml" > "$DIR/../new.yaml"; cp "$DIR/../new.yaml" "$DIR/compose.yaml"
WEB="locator('article', { hasText: /^web/ })"
$S/ui.sh $RUN open "#/stack/$ID/services"
```

- **The badge.** After a deploy only `web` says "Update available", and so does the header. The sidebar does not say "Changes".

```sh
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
$S/ui.sh $RUN wait "$WEB.getByText('Update available')" 30
$S/ui.sh $RUN wait "locator('.page-head').getByText('Update available')"
$S/ui.sh $RUN gone "locator('article', { hasText: /^worker/ }).getByText('Update available')"
$S/ui.sh $RUN gone "getByRole('navigation').getByText('Changes', { exact: true })"
$S/ui.sh $RUN shot update-available
$S/engine.sh $RUN inspect demo web .Image
```

- **Pull and redeploy.** The badge goes away and stays away. The container has a new image ID.

```sh
$S/ui.sh $RUN click "$WEB.getByRole('button', { name: 'Pull and redeploy' })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Redeployed: web/ })" 60
$S/ui.sh $RUN gone "getByText('Update available')"
$S/ui.sh $RUN wait "getByText('Checked for newer images')"
$S/ui.sh $RUN gone "getByText('Update available')"
$S/engine.sh $RUN inspect demo web .Image
```

- **Could not check, and check again.** The image gets a name whose registry does not exist. The line under the services names `web` and the registry, without a red box. `Check for updates` shows "Checking for newer images…" and then the same line.

```sh
$CLI tag $R:1.36.0 registry.example.com/$RUN:1
sed "s#$R:1.36.0#registry.example.com/$RUN:1#" "$DIR/../new.yaml" > "$DIR/compose.yaml"
$S/ui.sh $RUN eval "window.dispatchEvent(new Event('focus'))"
$S/ui.sh $RUN click "getByRole('button', { name: 'Close panel' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Deploy', exact: true })"
$S/ui.sh $RUN wait "locator('.console header strong', { hasText: /^Deployed/ })" 60
LINE="getByText('Could not check web for a newer image: registry.example.com could not be reached.')"
$S/ui.sh $RUN wait "$LINE" 30
$S/ui.sh $RUN click "getByRole('button', { name: 'More' })"
$S/ui.sh $RUN click "getByRole('button', { name: 'Check for updates' })"
$S/ui.sh $RUN wait "$LINE" 30
$S/ui.sh $RUN gone "getByRole('alert')"
$S/ui.sh $RUN shot could-not-check
```

- **Proof.** The two image IDs above differ, and the second is the one that the tag has now.

```sh
$CLI image inspect -f '{{.Id}} {{.RepoDigests}}' $R:1.36.0
$S/stop.sh $RUN
$CLI image rm $R:1.35.0 $R:1.36.0 registry.example.com/$RUN:1
```

## Gotchas

- "New image ready" is another fact: that image is already on the machine, and `Deploy` is enough to use it.
- A registry that only answers plain http is checked at `localhost` only. Everything else needs https.
- To see a push arrive, run a registry container, push a second image under the same tag, remove it locally under that tag, and choose `Check for updates`. An open page does not ask by itself before the 6 hours are over.
