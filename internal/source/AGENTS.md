# internal/source: the feed sources

One package per source: `osv`, `cvelist`, `homebrew`, `nodejs`, `sofa`, `kev`, `epss`, `nvd`, `eol`, `chromerel`, `signals`, `mappingsrc`, `appsrc`, plus `gitsync` for the two Git sources. Each source downloads from the internet: run a live test (`FLARE_LIVE=1`) only for the package you changed. The `cvelist` live test downloads about 650 MB.

- `appsrc` writes the shard `apps` from `mapping/apps.yaml` and warns for a `macapp` product with no entry.
- `kev` writes only CVE facts. `signals` writes the shards `kev`, `epss` and `severity` from the CVE facts, and the `-debian` and `-alpine` pairs for a CVE that only Debian or Alpine records name (both pairs when only those two name it). A CVE that only KEV names (`store.CVEFacts.Shards` empty) gets its `kev` row only, and `nvd` does not look it up.
- `signals` also writes the old `signals` shard while `legacy_signals` of `pipeline.yaml` is true (the default). False retires it through `publish.Fields.Retired`.
- `osv` calls `store.Withdraw` only for a record with OSV's `withdrawn` field, in each shard that holds it; a full sync does it before its sweep (R785). A record that stops naming a shard, a record that the sweep removes and a 404 are never withdrawals.
- Converter versions: `osv` and `cvelist` keep one in their state. When it differs from the code, `osv` makes the run full, which downloads every `all.zip` again, and `cvelist` converts every record again. Raise it when the conversion changes. The `osv` state is `{"at_cursor":[...],"converter_version":N}`; a bare array reads as version 1.
- `cvelist` version rules: a version word with no digit (such as `lessThan: "publication"`) gives no range. A whole version text `before V` or `prior to V` gives the range 0 to V, never read from the description, and two different such bounds for one product give none. For `chrome`, only `before M<N>` or `before Blink M<N>` gives a bound, the major N.
- `cvelist` sends `GITHUB_TOKEN` as a bearer token only on the releases request to `api.github.com`, never on a download, so that a CI job is not held to the 60 requests an hour of a shared runner address.
