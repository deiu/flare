# internal/appguide: the app guidance file

Parses and checks an apps file (spec 5.2: the limits, the placeholder, one entry for each bundle ID, the entries `default` and `default-relaunch`). `Uncovered` lists the `macapp` products with no entry.

- `repo_test.go` checks the real `mapping/apps.yaml`: run `go test ./internal/appguide/` after you edit it.
