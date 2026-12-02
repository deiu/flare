# internal/upload: the bucket upload

Uploads the published feed to an S3 compatible bucket (feed hosting design 5.9 to 5.13), and a release to the release bucket. Tests use only the fake S3 server in `fakes3_test.go`; no test may reach a real bucket.

- `sigv4.go`: AWS Signature Version 4 in path style, our own code with no new module, checked against three vectors of the AWS test suite in `internal/upload/testdata/aws-sigv4/`.
- `client.go`: the S3 client of one bucket. Region `auto`, signed once per call. `Put` sets `x-amz-meta-sha256`; `Get` reads at most 8 MiB; `Delete` takes a 404. An error names the method, the key and the status, never a header.
- `credentials.go`: `LoadCredentials` refuses a key file whose mode has a group or other bit, and never puts a value of the file in an error.

## `Upload` (`upload.go`): the order is the safety

1. Verify the local manifest, and the size and SHA-256 of each file on disk before the first PUT (`ErrLocalFeed`). Refuse a path that is not plain and relative.
2. Read the bucket's manifest through the S3 API. Refuse a higher seq, or other bytes at the same seq (`ErrBucketAhead`). A manifest that does not parse is a plain error.
3. Run the drop check against the bucket's manifest (`publish.DropError`, `AcceptDrops`, `Retired`). It subtracts the withdrawals between the two manifests, `WithdrawnBetween(bucket seq, local seq)` (R785); the upper bound keeps out the withdrawals of a later run that the local feed lacks. After the manifest is in the bucket, `PruneWithdrawals(local seq)`; a failed prune is only a warning.
4. Refuse a file whose row or object holds other bytes (`ErrPathReused`). An object with no `x-amz-meta-sha256` is the same file only when its ETag is the MD5 of the bytes, so a multipart ETag is refused.
5. Send the shard files that `uploaded_files` lacks, 4 at a time, each after a HEAD. A row is trusted only when the bucket's manifest is the last one this store put there, or the local one; so a new or emptied bucket gets every file. A row with an unlisted time gets a HEAD too.
6. Send `manifest.json`, then `changes.atom` and `NOTICE.md`, each only when its SHA-256 differs from `upload_state` or the bucket is not trusted. A failure of either is `ErrChangelogUpload` or `ErrNoticeUpload`, returned after the cleanup, and the caller treats it as a warning.
7. Mark the unlisted files, and delete those unlisted for more than `delete_grace`, only after the run's manifest is in the bucket (R2 answers 404 for a missing bucket too). A failed DELETE keeps its row and fails nothing.

## Other entry points

- `BucketSeq` reads the bucket's seq. `BucketManifest` also gives the bytes, and `LocalManifest` the bytes of the local feed: the run compares them before `BeginRun`.
- `check.go`: `Check`, the HEAD of each file that the bucket's manifest names, for `flare-pipeline upload --check`.
- `release.go`, for `flare-release upload`: `PutRelease` sends a HEAD of each versioned file before any PUT. The same bytes are skipped; other bytes are `ErrVersionReused` and nothing is sent. It sends the files in the order given and stops at the first error. `CheckPublic` sends a HEAD to each public address: a versioned file needs 200 and its length (the notes page, `LengthOptional`, may have no `Content-Length`); the others need 200 only.
