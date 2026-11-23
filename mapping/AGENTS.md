# mapping: the product mapping and the app guidance

The data files that the pipeline builds into its binary (`mapping/embed.go`). `mapping/README.md` says how to edit them.

- `products.yaml` connects Mac apps, runtimes and browser extensions to CVE records. Each `browser_extension` product has its Chrome Web Store ID and Firefox add-on ID, with a comment that names the source of each ID.
- `apps.yaml` is the app guidance: the steps, description, links and casks of an app. A change to it does not convert the CVE records again. Check it with `go test ./internal/appguide/`.
- No text of these files goes into a command (root Landmines, "Commands are never data").
