# internal/feedtrust: what a build trusts

The public keys and the feed URL of a build.

- The keys are in the committed `trust.json`, embedded, so the engine needs no key file.
- The URL is the `-ldflags -X` value `buildURL`, else `feed_url` of `trust.json` (`https://feed.flarescan.dev/`), so a build with no override reads the CDN. The development fallback, the local pipeline feed folder as a `file://` URL, is used only when `trust.json` has no URL.
- Every test binary that runs the engine or reads `URL` must call `SetURLForTests` from its `TestMain`. It makes `URL` ignore both, so no test reads `feed_url` or sends a request to the CDN.
