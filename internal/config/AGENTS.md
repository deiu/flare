# internal/config: pipeline.yaml

Reads and checks `pipeline.yaml`.

- The `upload` block is off by default and checked only when on. It holds the R2 bucket, the endpoint and the path of the credentials file, never a key.
- `apps_file` names the app guidance file.
