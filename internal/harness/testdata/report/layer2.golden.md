# Flare harness report, layer 2

- Date: 2026-11-04T12:00:00Z
- Result: fail
- Unreviewed flare_only_certain differences: 1
- Open flare_wrong differences: 1

## Errors among reviewed differences

- E1 (wrong notification): 1
- E2 (wrong item at the top of the list): 0
- E3 (wrong urgency on a real finding): 0
- E4 (wrong low item in the list): 0

## Missed findings by tool

- npm-audit: 1
- osv-scanner: 1

## Not sure rate

50.0% of the findings are not_sure.

## Unreviewed differences (3)

- flare_only_certain, Flare tier top, certain: `vuln|npm|lodash|/repo/package-lock.json|4.17.4|CVE-2021-23337`
- flare_only_not_sure, Flare tier list, not_sure: `vuln|PyPI|jinja2|/repo/package-lock.json|2.10|CVE-2019-10906`
- missed, tools osv-scanner: `Go|golang.org/x/net|0.0.0-20200324143707-d3edc9973b7e|CVE-2022-27664`

## Open flare_wrong differences (1)

- flare_only_certain, Flare tier notify, certain: `vuln|npm|minimist|/repo/package-lock.json|0.0.8|CVE-2021-44906`

## Skipped

- govulncheck: not installed
