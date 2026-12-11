# cmd/flare-release: the release command

Used only by the owner's `/release` (`docs/RELEASES.md`). The logic is in `internal/release`. Exit 2 is a refusal, 1 an error, 64 usage. Tests use `httptest` only.

- `check`: local only (the config, `ed_public_key`, the key file and its mode, the record). No request.
- `prepare --version --app --dmg --signature --cert --notes`: reads the app's plist, checks the EdDSA signature of the `.dmg`, adds the entry with `release.Add`, and writes `releases.json`, `notes.html` and last `appcast.xml` into `build/release/<version>/`. It never writes `release/`, and a refusal writes nothing.
- `upload --version`: sends the files of that folder, `Flare-<version>.dmg` too, to the bucket `flare-downloads` in a fixed order, the appcast last (User-Agent `flare-release`), then a HEAD of each public address. It refuses a bucket whose appcast has a higher build. No agent runs it outside `/release`.
- `site --version` and `sources`: write the homepage marks and `site/sources.html`.
