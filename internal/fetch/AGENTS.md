# internal/fetch: HTTP with limits

The HTTP client of the pipeline.

- `Get` follows redirects, for the sources.
- `Send` sends any method with a body, for the upload. It retries like `Get`, never follows a redirect, and returns the response headers.
- The client counts requests, body bytes and rate limit waits (`Metrics`), for the run summary.
