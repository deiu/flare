# release: the release files, and the homepage

The release files in Git. The owner's `/release` (`docs/RELEASES.md`) is the only thing that writes them. This file also holds the facts of `site/`, which has no agent file because Cloudflare Pages would publish it (`scripts/site_test.go` refuses any other file there).

## `release/`

- `config.json`: the addresses, the bucket, the team, the minimum macOS, the Sparkle account and public key. No secret.
- `releases.json`: the record, oldest first. `notes/<version>.txt`: the notes of each release. `/release` writes both in its step 10.

## `site/`: the homepage

- Plain HTML and CSS with one small script, `motion.js`. Cloudflare Pages deploys it on every push to `main` (project `flarescan`, `https://flarescan.dev`). Some of its words are the owner's exact words; the rest is a draft for the owner.
- `sources.html` is made by `flare-release sources` (`NoticePage`); do not edit it by hand.
- `_headers` holds a Content-Security-Policy with `default-src 'self'`. The JSON-LD block of `index.html` is data, so the CSP does not block it.
- `404.html` is what Pages serves for an unknown address, at any depth: every local link in it starts with `/`, it has no script, it has `noindex`, and it is not in the sitemap.
- The canonical address of the sources page is `/sources` with no `.html`, because Pages redirects `/sources.html`. The Open Graph image address is absolute and names the host, so a change of host changes every file that names `https://flarescan.dev/`.
- `robots.txt` allows all and names the sitemap. `sitemap.xml` lists the two pages with no `lastmod`, which would go stale. `images/` is drawn from the app with test data: `make site-images` writes the seven pictures of the two-part panel (`panel.png`, `update.png` for the top of the page on a phone, `list.png`, `plan.png`, `network.png`, `agent.png`, `check.png`); `share.png` and `apple-touch-icon.png` come from `scripts/make-share-image.py`.
- `scripts/site_test.go` checks the links, the sitemap, the preview images, the equal descriptions and the 404 page.
