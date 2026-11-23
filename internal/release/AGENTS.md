# internal/release: what the release tool knows

The logic behind `cmd/flare-release`. It reads no key file and sends no request.

- `LoadConfig` reads `release/config.json`, which holds no secret.
- The record: `LoadRecord`, `WriteRecord`, `Add`. `Add` refuses a version or build that is not higher, another team, and a change of both the certificate and the EdDSA key at once. The same version, SHA-256 and signature count as the same release.
- `Appcast` is made from the whole record, newest first, with the notes in each `description`. The notes: `ReadNotes`, `NotesFragment`, `NotesPage`.
- `VerifyEd` checks the Sparkle signature in Go.
- The homepage: `SetSiteRelease` sets the "Release notes" link, and a version mark only when the page has one (the page shows no version since 2026-11-18). `SiteRelease` reads the version from the mark, else from the notes link. `NoticePage` makes the sources page, head included, from `internal/publish/NOTICE.md`.
