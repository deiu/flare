# internal/watch: the watch list

The list of folders and names that the app watches, for `flare-engine watchlist`.

- `Build(home, root, dataDir, folders, excluded)` reads folder names only, never anything inside a file.
- `exclude` keeps a path only when it is strictly below a code folder. It holds the data folder first, then `<home>/Library`, `<home>/.Trash`, the cloud folders and last the person's excluded folders (resolved, never a code folder itself), because FSEvents takes only the first 8.
- `app/Tests/FlareKitTests/Fixtures/watch-cases.json` is the rule table of `Build` and of the app's `classify`, with the list in `watchlist.json` next to it. Only the tests read them; a rule change updates both sides.
