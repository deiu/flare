# internal/inventory/extensions: the extension scan

Reads, from the home folder, the VS Code and Cursor `extensions.json`, the Chrome profile manifests and the Firefox `extensions.json`.

- A Chrome folder that Flare has no permission to list (macOS privacy since macOS 27.2, or its mode) is one not checked entry `browser_data_not_readable` and no error line. Any other error stays an error line.
- The engine leaves the mac paths under such a folder out of its coverage (`withoutUnreadMac` in `internal/engine/checked.go`), so their stored findings and inputs stay. `checkedPlace` keeps their things, never done, with the reason through `blocksDone`.
- A Firefox folder that it cannot read is skipped with no word.
