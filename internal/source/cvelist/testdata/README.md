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
| CVE-2024-38396.json | MITRE record with only `n/a`; the CISA-ADP entry gives iTerm2 3.5.0 to 3.5.2. |
| CVE-2023-46321.json | MITRE record with only `n/a`; the CISA-ADP entry gives iTerm2 0 to 3.5. |
| CVE-2024-39818.json | Zoom CNA writes `see references`; CISA-ADP gives Zoom 0 to 6.0.0 under two mapped CPE names, and Rooms and VDI ranges that map to no product. |
| CVE-2024-29944.json | The CNA gives Firefox `lessThan` 124.0.1 and CISA-ADP 124: the CNA range wins. |
| CVE-2024-38395.json | MITRE record with only `n/a`; CISA-ADP lists the fixed iTerm2 3.5.2 as the only affected version, which is not used. |

The CISA-ADP fixtures are tested with the repository mapping, because the test mapping matches the MITRE pair `n/a`/`n/a`.
