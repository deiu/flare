# cvelist test fixtures

Real CVE List v5 records from CVEProject/cvelistV5. `products.yaml` is the test mapping; its strings match these files.

| File | Why |
| --- | --- |
| CVE-2024-7971.json | Chrome with `lessThan`; the CNA has no CVSS, so it is the CISA-ADP-only fixture. Chrome writes `version` equal to `lessThan`. |
| CVE-2023-46035.json | CNA CVSS 3.1 and a semver `lessThan` range from `version: "0"` (mapped to a macapp). |
| CVE-2023-46050.json | `state: REJECTED`. |
| CVE-2023-46054.json | `version: "n/a"` with no bounds (vendor and product are `n/a`); gives `no_version_range`. |
| CVE-2023-46067.json | `version: "n/a"` with `lessThanOrEqual`; gives `last_affected`. |
| CVE-2024-29943.json | Mozilla CVE. The mapping has only a CPE for Firefox, so it matches through the CISA-ADP `cpes`. |
| CVE-2020-6497.json | "Google Chrome on iOS": Chrome record with no `platforms` and an iOS-only description; it must give no record. |
