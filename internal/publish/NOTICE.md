# Flare feed: data sources and licenses

The Flare pipeline makes this feed from the sources below. Flare converts and
changes the data of each source: it reads the records, keeps only the fields
that Flare needs, changes their format, joins records of more than one source
and computes its own severity levels. The data in this feed is therefore not
the original data of a source, except a value that the entry of its source
below says is kept as published.

No source endorses Flare, and no source checked this feed. Flare uses no logo
of any source.

## The license of each shard

A shard holds the data of the sources named here, under their licenses. A
shard name that ends in `-*` is a family: one shard for each release, for
example `ubuntu-24.04-lts`, `ubuntu-pro-18.04-lts` or `alpine-v3.20`.

- `ubuntu-*`: Ubuntu Security Notices. The converted data of these shards is
  offered under CC BY-SA 4.0 (https://creativecommons.org/licenses/by-sa/4.0/).
- `alpine-*`: Alpine Security Database. The converted data of these shards is
  offered under CC BY-SA 4.0 (https://creativecommons.org/licenses/by-sa/4.0/).
- `debian-*`: Debian Security Tracker.
- `npm`, `pypi`, `go`, `crates.io`, `maven`, `rubygems`, `packagist*`,
  `vscode`: records that OSV.dev collects. Each record keeps the license of
  the database that it comes from, and the prefix of its ID names that
  database: `GHSA-` GitHub Advisory Database, `PYSEC-` PyPA Advisory
  Database, `GO-` Go Vulnerability Database, `OSV-` OSS-Fuzz, `RUSTSEC-`
  RustSec Advisory Database, `MAL-` OpenSSF Malicious Packages, `DRUPAL-`
  Drupal Advisory Database. The `packagist*` family also holds the shard
  `packagist-https---packages.drupal.org-8`, whose records are the `DRUPAL-`
  records of the Drupal Advisory Database (MIT).
- `homebrew`: Homebrew Advisory Database.
- `flare-runtime`: Node.js Security Working Group, Node.js Release Index and
  CVE List.
- `flare-macapp` and `flare-browser-extension`: CVE List and Visual Studio
  Code releases.
- `flare-apple-os`: SOFA.
- `kev`: CISA KEV Catalog, SOFA (the notes that attackers use a flaw in
  Apple software) and Chrome Releases blog.
- `epss` and `epss-debian`, `epss-alpine`: EPSS.
- `severity` and `severity-debian`, `severity-alpine`: CVE List and NVD (the
  CVSS vectors as published, with Flare's own severity level computed from
  them). The `-debian` and `-alpine` shards hold the data of the CVEs that
  only Debian or only Alpine records name.
- `signals`: the data of `kev`, `epss` and `severity` together, for apps of
  an older build.
- `eol`: endoflife.date.
- `mapping`: Flare's own product mapping. It holds no data of a source.
- `apps`: Flare's own app guidance (`mapping/apps.yaml`). It holds no data of a source.

## Data that the feed leaves out

The feed does not carry every entry of its sources. The pipeline leaves out
an entry only when a fact of the source record shows that the entry cannot
apply to a container or to the programs of a Mac. It never guesses.

- Debian and Alpine entries for the Linux kernel and its tools (the sources
  `linux`, `linux-<version>`, `linux-lts`, `linux-virt`, `linux-edge` and
  `linux-grsec`). A container uses the kernel of its host.
- Debian entries for firmware, boot loaders and kernel modules that a
  container does not run (`intel-microcode`, `amd64-microcode`, `firmware-nonfree`, `shim`,
  `zfs-linux` and `nvidia-open-gpu-kernel-modules`).
- Debian entries that the Debian Security Tracker rates `unimportant`.
- Alpine entries whose only fix is the version `0-r0`: the Alpine
  Security Database says that no version of that release was ever affected.

Flare also stores some entries in a shorter form, with the same meaning: a
listed version that a range of the same entry already covers is not
repeated, and a malicious package record leaves out the values that Flare can
derive from the record (its link from the ID, its summary from the package
name). A CVE that no record in the feed names has no EPSS or severity row.

## Sources

### OSV.dev

- Flare takes: the advisory records of the ecosystems npm, PyPI, Go,
  crates.io, Maven, RubyGems, Packagist, VSCode, Debian, Ubuntu and Alpine.
  OSV.dev collects many of the databases below in one format.
- License: each record has the license of the database that it comes from.
- Credit: OSV.dev, https://osv.dev/
- Flare converts and changes this data; the original is at https://osv.dev/

### GitHub Advisory Database

- Flare takes: the reviewed advisories (`GHSA-` IDs), through OSV.dev.
- License: CC BY 4.0, https://creativecommons.org/licenses/by/4.0/
- Credit: GitHub Advisory Database, https://github.com/advisories
- Flare converts and changes this data; the original is at
  https://github.com/github/advisory-database

### PyPA Advisory Database

- Flare takes: the advisories of Python packages (`PYSEC-` IDs), through
  OSV.dev.
- License: CC BY 4.0, https://creativecommons.org/licenses/by/4.0/
- Credit: Python Packaging Authority (PyPA) Advisory Database,
  https://github.com/pypa/advisory-database
- Flare converts and changes this data; the original is at
  https://github.com/pypa/advisory-database

### Go Vulnerability Database

- Flare takes: the reports of Go modules and the Go standard library (`GO-`
  IDs), with the vulnerable functions, through OSV.dev.
- License: CC BY 4.0, https://creativecommons.org/licenses/by/4.0/
- Credit: Go Vulnerability Database, https://vuln.go.dev/
- Flare converts and changes this data; the original is at
  https://vuln.go.dev/

### OSS-Fuzz

- Flare takes: the reports of open source packages that OSS-Fuzz found
  (`OSV-` IDs), through OSV.dev.
- License: CC BY 4.0, https://creativecommons.org/licenses/by/4.0/
- Credit: OSS-Fuzz, https://github.com/google/oss-fuzz-vulns
- Flare converts and changes this data; the original is at
  https://github.com/google/oss-fuzz-vulns

### RustSec Advisory Database

- Flare takes: the advisories of Rust crates (`RUSTSEC-` IDs), through
  OSV.dev.
- License: CC0 1.0, https://creativecommons.org/publicdomain/zero/1.0/; the
  records that the database marks CC BY 4.0 are under CC BY 4.0,
  https://creativecommons.org/licenses/by/4.0/
- Credit: RustSec Advisory Database, https://github.com/rustsec/advisory-db
- Flare converts and changes this data; the original is at
  https://github.com/rustsec/advisory-db

### OpenSSF Malicious Packages

- Flare takes: the reports of malicious packages (`MAL-` IDs), through
  OSV.dev.
- License: Apache License 2.0, https://www.apache.org/licenses/LICENSE-2.0
- Credit: OpenSSF Malicious Packages, https://github.com/ossf/malicious-packages
- Flare converts and changes this data; the original is at
  https://github.com/ossf/malicious-packages

### Drupal Advisory Database

- Flare takes: the advisories of Drupal core and Drupal modules (`DRUPAL-`
  IDs), through OSV.dev.
- License: MIT (the permission notice is at the end of this file)
- Copyright: Copyright (c) 2025 Ackama
- Credit: Drupal Advisory Database,
  https://github.com/DrupalSecurityTeam/drupal-advisory-database
- Flare converts and changes this data; the original is at
  https://github.com/DrupalSecurityTeam/drupal-advisory-database

### Ubuntu Security Notices

- Flare takes: the Ubuntu security notices and CVE records of Canonical,
  through OSV.dev.
- License: CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/;
  the converted data of the `ubuntu-*` shards is offered under the same
  license.
- Credit: Ubuntu Security Notices, Canonical Ltd.,
  https://github.com/canonical/ubuntu-security-notices
- Flare converts and changes this data; the original is at
  https://github.com/canonical/ubuntu-security-notices

### Alpine Security Database

- Flare takes: the fixed versions of Alpine packages (secdb), through
  OSV.dev.
- License: CC BY-SA 4.0, https://creativecommons.org/licenses/by-sa/4.0/;
  the converted data of the `alpine-*` shards is offered under the same
  license.
- Credit: Alpine Linux Security Database, https://secdb.alpinelinux.org/
- Flare converts and changes this data; the original is at
  https://secdb.alpinelinux.org/

### Debian Security Tracker

- Flare takes: the Debian advisories and fixed versions (`DSA-`, `DLA-`,
  `DTSA-` and `DEBIAN-CVE-` IDs), through OSV.dev.
- Credit: Debian Security Tracker, https://security-tracker.debian.org/

### Homebrew Advisory Database

- Flare takes: the advisories of Homebrew formulae and casks.
- License: CC0 1.0, https://creativecommons.org/publicdomain/zero/1.0/
- Credit: Homebrew Advisory Database,
  https://github.com/Homebrew/advisory-database
- Flare converts and changes this data; the original is at
  https://github.com/Homebrew/advisory-database

### Node.js Security Working Group

- Flare takes: the vulnerabilities of the Node.js runtime (the `vuln/core`
  folder).
- License: MIT (the permission notice is at the end of this file)
- Copyright: Copyright (c) Node.js Foundation
- Credit: Node.js Security Working Group, https://github.com/nodejs/security-wg
- Flare converts and changes this data; the original is at
  https://github.com/nodejs/security-wg

### Node.js Release Index

- Flare takes: the list of released Node.js versions.
- License: CC BY 4.0, https://creativecommons.org/licenses/by/4.0/
- Credit: Node.js release index, OpenJS Foundation, https://nodejs.org/dist/index.json
- Flare converts and changes this data; the original is at
  https://nodejs.org/dist/index.json

### CVE List

- Flare takes: the CVE records of Mac apps, runtimes and browser extensions
  that the Flare mapping names, with the CVSS scores of the CNA and of CISA.
  When the CNA gives no version for a product, Flare takes the version
  ranges that CISA adds to the record. Flare works out some fixed versions
  from the date of a record and the maker's release dates.
- License: CVE Program Terms of Use, https://www.cve.org/Legal/TermsOfUse
- Copyright: Copyright © 1999-2026, The MITRE Corporation
- The license text of the CVE Program Terms of Use:

  CVE Usage: MITRE hereby grants you a perpetual, worldwide, non-exclusive,
  no-charge, royalty-free, irrevocable copyright license to reproduce,
  prepare derivative works of, publicly display, publicly perform,
  sublicense, and distribute Common Vulnerabilities and Exposures (CVE®).
  Any copy you make for such purposes is authorized provided that you
  reproduce MITRE's copyright designation and this license in any such copy.

  DISCLAIMERS: ALL DOCUMENTS AND THE INFORMATION CONTAINED THEREIN PROVIDED
  BY MITRE ARE PROVIDED ON AN "AS IS" BASIS AND THE CONTRIBUTOR, THE
  ORGANIZATION HE/SHE REPRESENTS OR IS SPONSORED BY (IF ANY), THE MITRE
  CORPORATION, ITS BOARD OF TRUSTEES, OFFICERS, AGENTS, AND EMPLOYEES,
  DISCLAIM ALL WARRANTIES, EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO
  ANY WARRANTY THAT THE USE OF THE INFORMATION THEREIN WILL NOT INFRINGE ANY
  RIGHTS OR ANY IMPLIED WARRANTIES OF MERCHANTABILITY OR FITNESS FOR A
  PARTICULAR PURPOSE.

- Credit: CVE List of the CVE Program, https://github.com/CVEProject/cvelistV5
- CVE is a trademark of The MITRE Corporation.
- Flare converts and changes this data; the original is at
  https://github.com/CVEProject/cvelistV5

### Visual Studio Code releases

- Flare takes: only the version numbers and the dates of the published
  releases, to work out a fixed version for a CVE record that gives none.
- Credit: Visual Studio Code releases, https://github.com/microsoft/vscode/releases

### NVD

- Flare takes: the CVSS vector of the NVD, for CVEs whose CNA gave no
  score. The feed keeps the vector as the NVD published it and marks its
  source as `nvd`. The severity level next to it is Flare's own, computed
  from the vector; it is not an NVD value.
- Notice: This product uses the NVD API but is not endorsed or certified by the NVD.
- Credit: National Vulnerability Database (NVD), https://nvd.nist.gov/
- Flare converts and changes this data; the original is at
  https://nvd.nist.gov/

### CISA KEV Catalog

- Flare takes: the CVEs that attackers use, with the date added and the
  ransomware note.
- License: CC0 1.0, https://creativecommons.org/publicdomain/zero/1.0/
- Credit: Known Exploited Vulnerabilities Catalog of CISA,
  https://www.cisa.gov/known-exploited-vulnerabilities-catalog
- Use of the information does not mean that CISA or DHS endorses Flare.
- Flare converts and changes this data; the original is at
  https://www.cisa.gov/known-exploited-vulnerabilities-catalog

### EPSS

- Flare takes: the EPSS score and percentile of each CVE.
- Credit: EPSS scores from FIRST, https://www.first.org/epss

### Chrome Releases blog

- Flare takes: only facts: the CVE IDs of Chrome security fixes and whether
  Google says that attackers use a flaw.
- Credit: Chrome Releases blog, https://chromereleases.googleblog.com/

### SOFA

- Flare takes: the macOS and Safari security releases, the CVEs that each
  one fixes and the notes that attackers use a flaw.
- License: Apache License 2.0, https://www.apache.org/licenses/LICENSE-2.0
- Copyright: Copyright © 2026 by Mac Admins Open Source
- Credit: SOFA (Simple Organized Feed for Apple Software Updates),
  https://sofa.macadmins.io/
- Flare converts and changes this data; the original is at
  https://sofa.macadmins.io/

### endoflife.date

- Flare takes: the release cycles and end-of-life dates of Node.js, Python,
  Go, Debian, Ubuntu and Alpine.
- License: MIT (the permission notice is at the end of this file)
- Copyright: Copyright 2020 endoflife.date contributors
- Credit: endoflife.date, https://endoflife.date/
- Flare converts and changes this data; the original is at
  https://endoflife.date/

## The MIT permission notice

This notice applies to the data of the sources above that are under the MIT
license, each with its copyright line.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
