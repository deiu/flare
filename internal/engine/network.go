package engine

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/network"
)

// fillNetwork populates Output.Network from the automatic leak-surface checks
// of this scan. When no item is flagged, Network stays nil so the JSON omits it
// and older readers see an unchanged payload.
func fillNetwork(out *finding.Output, raw dockerRaw, portsRaw macPortsRaw, areaItems []network.Item, home string) error {
	var items []network.Item
	if raw.answered {
		items = append(items, network.DockerExposure(raw.containers, home, out.Generated)...)
	}
	if portsRaw.answered {
		items = append(items, network.MacPortExposure(portsRaw.listeners, portsRaw.execPath, raw.containers, out.Generated)...)
	}
	for _, it := range areaItems {
		if it.SeenAt == nil && !out.Generated.IsZero() {
			t := out.Generated.UTC()
			it.SeenAt = &t
		}
		items = append(items, it)
	}
	return setNetwork(out, items)
}

// mergeNetwork combines the saved Network items with those of a one-area
// check. A failed area, a Docker check where Docker did not answer, a Mac check
// whose port list failed, or a code check whose folder could not be read keeps
// the affected saved items so an unread place never erases an existing
// leak-surface finding (docs/conventions/hide-only-on-evidence.md).
func mergeNetwork(out *finding.Output, savedRaw json.RawMessage, check finding.Output, area string, failed bool) error {
	if failed ||
		(area == AreaDocker && dockerUnreadForNetwork(check)) ||
		(area == AreaMac && macPortsFailedForNetwork(check)) ||
		(area == AreaCode && codeNotCoveredForNetwork(check)) {
		out.Network = savedRaw
		return nil
	}
	saved, err := decodeNetwork(savedRaw)
	if err != nil {
		return err
	}
	fresh, err := decodeNetwork(check.Network)
	if err != nil {
		return err
	}
	merged := network.MergeByArea(saved, fresh, area)
	if area == AreaCode {
		merged = carryUnreadCodeNetwork(merged, saved, check.NotChecked)
	}
	return setNetwork(out, merged)
}

func macPortsFailedForNetwork(check finding.Output) bool {
	return slices.ContainsFunc(check.Errors, func(e string) bool {
		return strings.HasPrefix(e, "ports: ")
	})
}

func dockerUnreadForNetwork(check finding.Output) bool {
	if check.DockerNotInstalled {
		return true
	}
	return slices.ContainsFunc(check.NotChecked, func(e inventory.NotChecked) bool {
		return e.Reason == inventory.ReasonDockerNotRunning
	})
}

func codeNotCoveredForNetwork(check finding.Output) bool {
	return slices.ContainsFunc(check.NotChecked, func(e inventory.NotChecked) bool {
		return e.Reason == inventory.ReasonNoCodeFolders
	})
}

// carryUnreadCodeNetwork keeps saved code-exposure items whose path sits under
// a folder that the code check could not read, so missing or unreadable
// folders never silently clear an existing passive finding.
func carryUnreadCodeNetwork(merged, saved []network.Item, notChecked []inventory.NotChecked) []network.Item {
	have := map[string]bool{}
	for _, it := range merged {
		have[it.ID] = true
	}
	for _, it := range saved {
		if it.Area != network.AreaCode || have[it.ID] {
			continue
		}
		path, ok := network.CodeExposurePath(it.ID)
		if !ok {
			continue
		}
		if slices.ContainsFunc(notChecked, func(e inventory.NotChecked) bool {
			return keepsPlace(e.Reason) && overlaps(e.Location, path)
		}) {
			merged = append(merged, it)
			have[it.ID] = true
		}
	}
	return merged
}

func decodeNetwork(raw json.RawMessage) ([]network.Item, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var items []network.Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func setNetwork(out *finding.Output, items []network.Item) error {
	if len(items) == 0 {
		out.Network = nil
		return nil
	}
	network.SortItems(items)
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	out.Network = b
	return nil
}
