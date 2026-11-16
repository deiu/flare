// The sources of the vulnerability data, for the "Data sources" group of the
// About tab of the Settings window (rulings R420 and R702). The licenses of the sources ask for credit and a
// license link where the data is used, and the NVD asks for its notice word
// for word, so the app shows them too, not only the feed. The full notice is
// `internal/publish/NOTICE.md`, which the pipeline writes into the feed as
// NOTICE.md. A Go test (`TestTheNoticeAndTheAppNameTheSameSources` in
// `internal/publish/notice_test.go`) reads this file and checks that both
// lists name the same sources in the same order, so keep each `name:` on a
// line of its own.

/// DataSource is one source of the feed in short form.
struct DataSource: Hashable, Sendable {
    /// The name, as the heading of the source in NOTICE.md.
    let name: String
    /// What Flare takes from the source.
    let takes: String
    /// The license and its link. It is nil for Debian and EPSS, because the
    /// owner chose to show no license for them (2026-11-07), and for the
    /// Chrome Releases blog, from which Flare takes only facts.
    let license: String?
    /// The credit line, with the address of the original data.
    let credit: String
    /// True when the license or the notice of the source asks for the credit,
    /// a copyright line, the license text or a statement of no endorsement
    /// where the data is used (read from `internal/publish/NOTICE.md`), so
    /// the About pane shows the source outside the fold and open, so the
    /// credit needs no click (R702). CISA KEV is CC0 but its notice needs the
    /// no-endorsement sentence in view, and FIRST asks users to cite EPSS
    /// though no license is named; Homebrew (CC0) has no such ask. It is
    /// false for a source with no such ask (CC0 alone, only facts, or a
    /// license that each record carries).
    var creditInView: Bool = false

    /// The name of the license, without its link or its copyright line: the
    /// words up to the first comma or semicolon. Nil when the source has no
    /// license to show.
    var licenseName: String? {
        license.map { String($0.prefix { $0 != "," && $0 != ";" }) }
    }
}

/// DataSources holds the list and the lines that go with it.
enum DataSources {
    /// The notice that the NVD asks every user of its API to show. The NVD
    /// terms ask for these words exactly, so they are never reworded.
    static let nvdNotice = "This product uses the NVD API but is not endorsed or certified by the NVD."

    /// The line that points to the full notice.
    static let fullNotice =
        "The full notice, with each copyright line, the license of each shard and the MIT permission notice, is NOTICE.md in the feed."

    /// The line that every source shares.
    static let changed =
        "Flare converts and changes this data. No source endorses Flare."

    /// The sources, in the order of NOTICE.md.
    static let all: [DataSource] = [
        DataSource(
            name: "OSV.dev",
            takes: "Advisory records of npm, PyPI, Go, crates.io, Maven, RubyGems, Packagist, VSCode, Debian, Ubuntu and Alpine",
            license: "Each record keeps the license of its database",
            credit: "OSV.dev, https://osv.dev/"),
        DataSource(
            name: "GitHub Advisory Database",
            takes: "Reviewed advisories (GHSA)",
            license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
            credit: "GitHub Advisory Database, https://github.com/advisories",
            creditInView: true),
        DataSource(
            name: "PyPA Advisory Database",
            takes: "Advisories of Python packages (PYSEC)",
            license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
            credit: "PyPA Advisory Database, https://github.com/pypa/advisory-database",
            creditInView: true),
        DataSource(
            name: "Go Vulnerability Database",
            takes: "Reports of Go modules and the standard library (GO)",
            license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
            credit: "Go Vulnerability Database, https://vuln.go.dev/",
            creditInView: true),
        DataSource(
            name: "OSS-Fuzz",
            takes: "Reports that OSS-Fuzz found (OSV)",
            license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
            credit: "OSS-Fuzz, https://github.com/google/oss-fuzz-vulns",
            creditInView: true),
        DataSource(
            name: "RustSec Advisory Database",
            takes: "Advisories of Rust crates (RUSTSEC)",
            license: "CC0 1.0; records marked CC BY 4.0 are under CC BY 4.0",
            credit: "RustSec Advisory Database, https://github.com/rustsec/advisory-db",
            creditInView: true),
        DataSource(
            name: "OpenSSF Malicious Packages",
            takes: "Reports of malicious packages (MAL)",
            license: "Apache License 2.0, https://www.apache.org/licenses/LICENSE-2.0",
            credit: "OpenSSF Malicious Packages, https://github.com/ossf/malicious-packages",
            creditInView: true),
        DataSource(
            name: "Drupal Advisory Database",
            takes: "Advisories of Drupal core and modules (DRUPAL)",
            license: "MIT, Copyright (c) 2025 Ackama",
            credit: "Drupal Advisory Database, https://github.com/DrupalSecurityTeam/drupal-advisory-database",
            creditInView: true),
        DataSource(
            name: "Ubuntu Security Notices",
            takes: "Ubuntu security notices of Canonical",
            license: "CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/; the Ubuntu data of the feed is under the same license",
            credit: "Ubuntu Security Notices, Canonical Ltd., https://github.com/canonical/ubuntu-security-notices",
            creditInView: true),
        DataSource(
            name: "Alpine Security Database",
            takes: "Fixed versions of Alpine packages (secdb)",
            license: "CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/; the Alpine data of the feed is under the same license",
            credit: "Alpine Linux Security Database, https://secdb.alpinelinux.org/",
            creditInView: true),
        DataSource(
            name: "Debian Security Tracker",
            takes: "Debian advisories and fixed versions",
            license: nil,
            credit: "Debian Security Tracker, https://security-tracker.debian.org/"),
        DataSource(
            name: "Homebrew Advisory Database",
            takes: "Advisories of Homebrew formulae and casks",
            license: "CC0 1.0, https://creativecommons.org/publicdomain/zero/1.0/",
            credit: "Homebrew Advisory Database, https://github.com/Homebrew/advisory-database"),
        DataSource(
            name: "Node.js Security Working Group",
            takes: "Vulnerabilities of the Node.js runtime",
            license: "MIT, Copyright (c) Node.js Foundation",
            credit: "Node.js Security Working Group, https://github.com/nodejs/security-wg",
            creditInView: true),
        DataSource(
            name: "Node.js Release Index",
            takes: "The list of released Node.js versions",
            license: "CC BY 4.0, https://creativecommons.org/licenses/by/4.0/",
            credit: "Node.js release index, OpenJS Foundation, https://nodejs.org/dist/index.json",
            creditInView: true),
        DataSource(
            name: "CVE List",
            takes: "CVE records of Mac apps, runtimes and browser extensions, with CVSS scores",
            license: "CVE Program Terms of Use, https://www.cve.org/Legal/TermsOfUse; Copyright © 1999-2026, The MITRE Corporation",
            credit: "CVE List of the CVE Program, https://github.com/CVEProject/cvelistV5. CVE is a trademark of The MITRE Corporation.",
            creditInView: true),
        DataSource(
            name: "NVD",
            takes: "The CVSS vector of the NVD, as published, for CVEs whose CNA gave no score; Flare computes its own severity level from it",
            license: "The NVD notice above",
            credit: "National Vulnerability Database (NVD), https://nvd.nist.gov/",
            creditInView: true),
        DataSource(
            name: "CISA KEV Catalog",
            takes: "The CVEs that attackers use",
            license: "CC0 1.0, https://creativecommons.org/publicdomain/zero/1.0/",
            credit: "CISA KEV Catalog, https://www.cisa.gov/known-exploited-vulnerabilities-catalog. Use of the information does not mean that CISA or DHS endorses Flare.",
            creditInView: true),
        DataSource(
            name: "EPSS",
            takes: "The EPSS score and percentile of each CVE",
            license: nil,
            credit: "EPSS scores from FIRST, https://www.first.org/epss",
            creditInView: true),
        DataSource(
            name: "Chrome Releases blog",
            takes: "Only facts: the CVE IDs of Chrome fixes and whether attackers use a flaw",
            license: nil,
            credit: "Chrome Releases blog, https://chromereleases.googleblog.com/"),
        DataSource(
            name: "SOFA",
            takes: "macOS and Safari security releases and the flaws that attackers use",
            license: "Apache License 2.0, https://www.apache.org/licenses/LICENSE-2.0; Copyright © 2026 by Mac Admins Open Source",
            credit: "SOFA, https://sofa.macadmins.io/",
            creditInView: true),
        DataSource(
            name: "endoflife.date",
            takes: "Release cycles and end-of-life dates",
            license: "MIT, Copyright 2020 endoflife.date contributors",
            credit: "endoflife.date, https://endoflife.date/",
            creditInView: true),
    ]
}
