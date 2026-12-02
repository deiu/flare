# internal/pipeline: the run

The order of one run, its error handling and its report. A run publishes the owner's real feed: read the root Landmines first.

- Order: load and check the mapping and the apps file before any download (a bad one stops the run with nothing published), then the sources, the publish, the upload and the compaction.
- With `upload.enabled`, the run loads the credentials file before any download and reads the bucket's seq before `BeginRun`. A new store with no feed folder starts after that seq (`StartAfter`). A store behind it stops with `upload.ErrBucketAhead`, and so does a store whose local feed is at the seq of the bucket with another manifest (another writer published that seq; R839). An unreadable bucket is a warning for a store with runs, and stops a new store and every run with `PublishOnly` (`ErrBucketUnreadable`).
- The upload runs after a publish that worked (also with `ErrCleanup`, `ErrChangelog` or `ErrNotice`), never after a refused or failed one. With the upload off, the run builds no S3 client and sends no upload request.
- An upload error sets `Report.UploadErr` and the result `not_uploaded`, and the compaction still runs. A refused upload (the bucket drop check) sets `Report.Drops` and the result `refused`. A failed `changes.atom` or `NOTICE.md` upload is only a warning.
- `Report.Excused` holds the losses that OSV withdrawals let through the drop check of the publish (R785), and the run logs each one at INFO. With the upload off, the run prunes the withdrawals up to its seq after the publish; with the upload on, the upload prunes them.
- `Options.PublishOnly` (`run --publish-only`, R839) skips the upload and the prune of the withdrawals, which the later `flare-pipeline upload` needs and does. The compaction still runs; it changes no row, so the later upload is the same. The result is `upload_later` and `Report.UploadLater` is true.
- A stop or deadline during the upload returns an error before the compaction (result `stopped`, exit 1).
- `NewUploadClient` and `UploadOptions` build the client and the options for the run and for `flare-pipeline upload`.
