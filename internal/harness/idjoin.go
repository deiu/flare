package harness

import "strings"

// IDSets is the join of vulnerability IDs across naming schemes: one
// vulnerability can be a CVE, a GHSA and an OSV ID, and two tools that use
// different names for it still agree (engine design 4.3).
type IDSets struct {
	parent map[string]string
}

func idKey(id string) string { return strings.ToUpper(strings.TrimSpace(id)) }

// Joining is transitive on purpose: a broad GHSA that lists two CVEs as
// aliases joins both CVEs into one set, so two findings for those CVEs agree
// with each other. That can hide a real difference; it is accepted because
// the databases disagree on how they split one problem.

// JoinIDs makes one set of every group: the groups are the IDs that appear
// together in one record (its ID, record ID and aliases) or in one tool
// finding. Groups that share an ID become one set, so a chain of aliases
// joins up.
func JoinIDs(groups ...[]string) *IDSets {
	s := &IDSets{parent: map[string]string{}}
	s.add(groups)
	return s
}

func (s *IDSets) add(groups [][]string) {
	for _, g := range groups {
		first := ""
		for _, id := range g {
			k := idKey(id)
			if k == "" {
				continue
			}
			if first == "" {
				first = k
				s.find(k)
				continue
			}
			s.union(first, k)
		}
	}
}

// with returns a copy of s that also joins the groups. A nil s is an empty set.
func (s *IDSets) with(groups ...[]string) *IDSets {
	n := &IDSets{parent: map[string]string{}}
	if s != nil {
		for k, p := range s.parent {
			n.parent[k] = p
		}
	}
	n.add(groups)
	return n
}

func (s *IDSets) find(k string) string {
	p, ok := s.parent[k]
	if !ok {
		s.parent[k] = k
		return k
	}
	if p == k {
		return k
	}
	root := s.find(p)
	s.parent[k] = root
	return root
}

func (s *IDSets) union(a, b string) {
	ra, rb := s.find(a), s.find(b)
	if ra != rb {
		s.parent[rb] = ra
	}
}

// Same reports whether some ID of a and some ID of b name one vulnerability.
// An ID that no group mentioned is only the same as itself. A nil set joins
// nothing.
func (s *IDSets) Same(a, b []string) bool {
	for _, x := range a {
		kx := idKey(x)
		if kx == "" {
			continue
		}
		for _, y := range b {
			ky := idKey(y)
			if ky == "" {
				continue
			}
			if kx == ky {
				return true
			}
			if s != nil {
				if _, ok := s.parent[kx]; !ok {
					continue
				}
				if _, ok := s.parent[ky]; !ok {
					continue
				}
				if s.find(kx) == s.find(ky) {
					return true
				}
			}
		}
	}
	return false
}
