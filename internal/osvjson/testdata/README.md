Fixtures are real OSV records downloaded from api.osv.dev, except `invalid-vector.json` and `withdrawn.json`, which are edited copies of `ghsa-npm-lodash.json` (vector changed to `CVSS:3.1/AV:X`; `withdrawn` added).
`debian-curl.json` has `Debian:12`, `Debian:13` and `Debian:14` entries: OSV no longer publishes `Debian:11`.

GIT range fixtures, copied unchanged (reformatted) from the cached PyPI `all.zip` on 2026-11-03:
- `pysec-calibreweb-git.json` (PYSEC-2022-22): a GIT range with a commit hash as `fixed`, next to an ECOSYSTEM range, and a `versions` list.
- `osv-ujson-git-versions.json` (OSV-2021-955, OSS-Fuzz): only a GIT range, with a `versions` list. The cached PyPI data has no PYSEC record of this form.
- `osv-tensorflow-git-only.json` (OSV-2021-449, OSS-Fuzz): only a GIT range and no `versions` list.
