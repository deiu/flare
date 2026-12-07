package cvelist

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/mapping"
)

// maxReleasePages bounds the listing of one repo. Ten pages of 100 hold every
// release VS Code has published; a longer list loses only its oldest
// releases, which can only make a bound higher, the safe side.
const maxReleasePages = 10

// fetchReleaseDates lists the published releases of each product that has a
// date rule. It never fails the run: a product whose fetch fails, or gives no
// release, keeps its list from old and adds a warning, so that a bad request
// does not turn the date-bound records back into "not sure" for one run. A
// product whose rule is gone from the mapping is dropped.
func (r *run) fetchReleaseDates(ctx context.Context, rules map[string]mapping.DateRule, old ReleaseDates) ReleaseDates {
	ids := make([]string, 0, len(rules))
	for id := range rules {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := ReleaseDates{}
	for _, id := range ids {
		rels, err := r.listRepoReleases(ctx, rules[id].GitHubRepo)
		if err == nil && len(rels) == 0 {
			err = fmt.Errorf("no published release")
		}
		if err != nil {
			kept := "no list is stored, so its records wait"
			if n := len(old[id]); n > 0 {
				kept = fmt.Sprintf("keeping the stored list of %d releases", n)
			}
			r.warn(fmt.Sprintf("release dates of %s (%s): %v; %s", id, rules[id].GitHubRepo, err, kept))
			if len(old[id]) > 0 {
				out[id] = old[id]
			}
			continue
		}
		out[id] = rels
	}
	return out
}

// listRepoReleases pages through the published releases of one GitHub repo.
// Drafts and pre-releases are not releases a person installs, so they are
// skipped. The tag is the version. The date is created_at, the date of the
// release's commit, when it is the earlier one: GitHub published VS Code
// 1.39.0 to 1.39.2 on 2019-10-24, up to 16 days late, and a late date can move
// a release that shipped without a fix to after the advisory, where it
// becomes the bound and looks fixed. A commit is never later than its
// release, so an early date can only raise the bound.
func (r *run) listRepoReleases(ctx context.Context, repo string) ([]Release, error) {
	hdr := http.Header{"Accept": {"application/vnd.github+json"}}
	// The token goes to the GitHub API only, as in listReleases.
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		if u, err := url.Parse(r.env.Cfg.Sources.GitHubAPI); err == nil && u.Host == githubAPIHost {
			hdr.Set("Authorization", "Bearer "+token)
		}
	}
	var out []Release
	for page := 1; page <= maxReleasePages; page++ {
		u := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", strings.TrimSuffix(r.env.Cfg.Sources.GitHubAPI, "/"), repo, releasesPerAPI, page)
		resp, err := r.env.Fetch.Get(ctx, u, fetch.Conditional{}, hdr)
		if err != nil {
			return nil, err
		}
		var items []struct {
			Tag        string `json:"tag_name"`
			Created    string `json:"created_at"`
			Published  string `json:"published_at"`
			Draft      bool   `json:"draft"`
			Prerelease bool   `json:"prerelease"`
		}
		err = json.NewDecoder(resp.Body).Decode(&items)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("parse releases of %s: %w", repo, err)
		}
		for _, it := range items {
			if it.Draft || it.Prerelease {
				continue
			}
			t, err := time.Parse(time.RFC3339, it.Published)
			if err != nil {
				continue
			}
			if c, cerr := time.Parse(time.RFC3339, it.Created); cerr == nil && c.Before(t) {
				t = c
			}
			out = append(out, Release{Version: it.Tag, Date: t.UTC()})
		}
		if len(items) < releasesPerAPI {
			break
		}
	}
	// A stable order keeps the stored state, and the check whether the list
	// changed, the same for the same releases.
	slices.SortStableFunc(out, func(a, b Release) int {
		if c := a.Date.Compare(b.Date); c != 0 {
			return c
		}
		return strings.Compare(a.Version, b.Version)
	})
	return out, nil
}
