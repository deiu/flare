package engine

import (
	"encoding/json"
	"slices"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/guard"
	"github.com/deiu/flare/internal/inventory"
)

// fillGuard populates Output.Guard from the passive leak-surface checks of
// this scan. When no item is flagged, Guard stays nil so the JSON omits it and
// older readers see an unchanged payload.
func fillGuard(out *finding.Output, raw dockerRaw, home string) error {
	var items []guard.Item
	if raw.answered {
		items = append(items, guard.DockerExposure(raw.containers, home, out.Generated)...)
	}
	return setGuard(out, items)
}

// mergeGuard combines the saved Guard items with those of a one-area check. A
// failed area or a Docker check where Docker did not answer keeps the saved
// items so an unread place never erases an existing leak-surface finding
// (docs/conventions/hide-only-on-evidence.md).
func mergeGuard(out *finding.Output, savedRaw json.RawMessage, check finding.Output, area string, failed bool) error {
	if failed || (area == AreaDocker && dockerUnreadForGuard(check)) {
		out.Guard = savedRaw
		return nil
	}
	saved, err := decodeGuard(savedRaw)
	if err != nil {
		return err
	}
	fresh, err := decodeGuard(check.Guard)
	if err != nil {
		return err
	}
	return setGuard(out, guard.MergeByArea(saved, fresh, area))
}

func dockerUnreadForGuard(check finding.Output) bool {
	if check.DockerNotInstalled {
		return true
	}
	return slices.ContainsFunc(check.NotChecked, func(e inventory.NotChecked) bool {
		return e.Reason == inventory.ReasonDockerNotRunning
	})
}

func decodeGuard(raw json.RawMessage) ([]guard.Item, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var items []guard.Item
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func setGuard(out *finding.Output, items []guard.Item) error {
	if len(items) == 0 {
		out.Guard = nil
		return nil
	}
	guard.SortItems(items)
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	out.Guard = b
	return nil
}
