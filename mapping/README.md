# The mapping files

Two files in this folder are built into the pipeline binary.

- `products.yaml`: the product mapping. It connects Mac apps, runtimes and browser extensions to the names in CVE records. A change to it makes the pipeline convert every CVE record again.
- `apps.yaml`: the app guidance. It holds the steps to update each Mac app, a short description and links. The pipeline publishes it as the apps shard. A change to it does not convert any CVE record again.

## Add or change an app entry

- Read the vendor's own help page about updates. Put its address in a comment above the entry, as `# Steps: <url> (read <date>)`.
- Write plain English steps in the app's own menu words. Use one action per step. Do not write a menu name that you did not find on the vendor page. If the page is missing, say so in the comment and use the default "Check for Updates" path.
- Keep the limits: the description has at most 140 characters, `update_steps` has 1 to 6 steps, and each step has at most 200 characters.
- Write no command in the file. `{name}` is the only placeholder. The engine builds the Homebrew command from the `casks` list.
- Give each Mac app of `products.yaml` an entry. The entries of one product together cover all its bundle IDs and casks, and an entry lists only the casks that install its own app (one entry per bundle ID when a product has two apps with their own casks). A bundle ID goes in one entry only.
- Check the file: `go test ./internal/appguide/`.

## Add a browser extension entry

- Use the kind `browser_extension`. Write the Chrome Web Store ID (32 letters a to p) and the Firefox add-on ID as Firefox writes it in `extensions.json` (the `guid` of `https://addons.mozilla.org/api/v5/addons/addon/<slug>/`).
- Take each ID from a public source: the extension's own repo or site, a store link in the CVE record, or the store page of the ID. Put the source in a comment above the entry. Never guess an ID.
- Add a pair only when every CVE List record under it is about the extension and gives a version range or list. List only the browser that the records name when they name one: the engine applies each record to every ID of the entry (ruling R711).

## How a change reaches the Macs

The pipeline binary embeds both files. A change reaches every Mac at the next feed publish and the next scan. No new app build is needed, but the Mac that writes the feed needs the new commit first.
