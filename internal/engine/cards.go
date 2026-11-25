package engine

import (
	"encoding/json"
)

// cardsByKey maps each finding key of the things of an output to the ID of
// its card in the Urgent tab, so that the banner counts what the person
// sees (ruling R788). It reads the things after Compose: the Docker group
// thing lists the keys of all its entries, so an entry's key maps to the
// group, which is one card.
func cardsByKey(raw json.RawMessage) (map[string]string, error) {
	out := map[string]string{}
	if len(raw) == 0 {
		return out, nil
	}
	var list []struct {
		ID          string   `json:"id"`
		FindingKeys []string `json:"finding_keys"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	for _, t := range list {
		for _, k := range t.FindingKeys {
			out[k] = t.ID
		}
	}
	return out, nil
}
