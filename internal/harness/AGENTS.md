# internal/harness: the test harness

Checks Flare's findings against reference tools. It holds the golden layer 1 runner (`TestGolden`), the adapters for the reference tools (`npm audit`, `osv-scanner`, `govulncheck`, `brew vulns`, Docker Scout), the join of vulnerability IDs, the comparison with Flare's findings, the layer 2 and 3 runs, the reviews and the report with its pass rule.

- The fix compare uses `Fix.OwnVersion` (the fix of the flaw itself), not the moved target.
- A missing data folder is refused, never defaulted, so a test can never fall back to the owner's real engine data.
- A layer 3 review writes the marks table of the real engine database.
