package things

import (
	"slices"
	"strings"
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/inventory"
)

// TestTheRefreshOfAHolderIsInTheGroupOfItsOwnRowAndNeverTwice checks the
// pnpm group and the order of ruling R646. pnpm 10 updates only the direct
// names of a command that lists one, so a holder that an importer lists must
// not go in the indirect command. The group comes from the holder's own row
// in the folder, and a holder that Flare knows nothing about gets a command
// of its own. A holder that is also a row of the step has one command
// whatever the order of the rows, which the names of the held package set.
func TestTheRefreshOfAHolderIsInTheGroupOfItsOwnRowAndNeverTwice(t *testing.T) {
	const repo = "/r/app"
	parent := inventory.Requirer{Name: "framework-core", Version: "2.0.0", Range: "1.0.0"}
	held := func(name string, lock string, workspace bool) finding.Finding {
		d := inventory.DepInfo{DirectKnown: true, Workspace: workspace, Chain: []string{"top", "framework-core", name},
			Requirers: []inventory.Requirer{parent}}
		return fnd(dep(repo, lock, name, "1.0.0", d), "CVE-1", feed.SeverityHigh, bump("1.0.5"))
	}
	holderRow := func(lock string, nameDirect bool) finding.Finding {
		d := inventory.DepInfo{DirectKnown: true, Workspace: true, NameDirect: nameDirect, Chain: []string{"top", "framework-core"}}
		return fnd(dep(repo, lock, "framework-core", "2.0.0", d), "CVE-2", feed.SeverityHigh, bump("2.0.4"))
	}
	count := func(cmds []string, arg string) int {
		n := 0
		for _, c := range cmds {
			n += strings.Count(c, arg)
		}
		return n
	}
	for _, order := range []struct{ name, held string }{{"the held package comes first", "aaa-held"}, {"the held package comes last", "zzz-held"}} {
		t.Run("pnpm, a holder that an importer lists, "+order.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, held(order.held, "pnpm-lock.yaml", true), holderRow("pnpm-lock.yaml", true))[0], StepRefresh)
			if want := []string{"pnpm update -r 'framework-core'"}; !slices.Equal(s.Commands, want) {
				t.Errorf("commands = %q, want one command for the holder", s.Commands)
			}
		})
		t.Run("pnpm, a holder that no importer lists, "+order.name, func(t *testing.T) {
			other := fnd(dep(repo, "pnpm-lock.yaml", "free", "1.0.0", inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"top", "free"}}),
				"CVE-3", feed.SeverityHigh, bump("1.0.5"))
			s := stepOf(t, planOf(t, held(order.held, "pnpm-lock.yaml", true), holderRow("pnpm-lock.yaml", false), other)[0], StepRefresh)
			if count(s.Commands, "'framework-core'") != 1 {
				t.Errorf("commands = %q, want the holder once", s.Commands)
			}
			// It stays with the indirect name, in one command.
			if !slices.Contains(s.Commands, "pnpm update -r 'free' 'framework-core'") && !slices.Contains(s.Commands, "pnpm update -r 'framework-core' 'free'") {
				t.Errorf("commands = %q, want the indirect holder with the other indirect name", s.Commands)
			}
		})
		t.Run("npm, "+order.name, func(t *testing.T) {
			s := stepOf(t, planOf(t, held(order.held, "package-lock.json", false), holderRow("package-lock.json", false))[0], StepRefresh)
			if want := []string{"npm update 'framework-core'"}; !slices.Equal(s.Commands, want) {
				t.Errorf("commands = %q, want one command for the holder", s.Commands)
			}
		})
	}
	t.Run("pnpm, a holder that Flare knows nothing about, gets a command of its own", func(t *testing.T) {
		other := fnd(dep(repo, "pnpm-lock.yaml", "free", "1.0.0", inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"top", "free"}}),
			"CVE-3", feed.SeverityHigh, bump("1.0.5"))
		s := stepOf(t, planOf(t, held("zzz-held", "pnpm-lock.yaml", true), other)[0], StepRefresh)
		want := []string{"pnpm update -r 'free'", "pnpm update -r 'framework-core'"}
		if !slices.Equal(s.Commands, want) {
			t.Errorf("commands = %q, want %q", s.Commands, want)
		}
	})
	t.Run("pnpm, a holder at the head of the chain is a direct name", func(t *testing.T) {
		d := inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"framework-core", "shortid"}, Requirers: []inventory.Requirer{parent}}
		other := fnd(dep(repo, "pnpm-lock.yaml", "free", "1.0.0", inventory.DepInfo{DirectKnown: true, Workspace: true, Chain: []string{"top", "free"}}),
			"CVE-3", feed.SeverityHigh, bump("1.0.5"))
		direct := fnd(dep(repo, "pnpm-lock.yaml", "lib-x", "1.0.0", inventory.DepInfo{DirectKnown: true, Workspace: true, NameDirect: true, Chain: []string{"top", "lib-x"}}),
			"CVE-4", feed.SeverityHigh, bump("1.0.5"))
		s := stepOf(t, planOf(t, fnd(dep(repo, "pnpm-lock.yaml", "shortid", "1.0.0", d), "CVE-1", feed.SeverityHigh, bump("1.0.5")), other, direct)[0], StepRefresh)
		want := []string{"pnpm update -r 'free'", "pnpm update -r 'lib-x' 'framework-core'"}
		if !slices.Equal(s.Commands, want) || !slices.Contains(s.Notes, PnpmSplitNote) {
			t.Errorf("commands = %q, notes = %q, want the direct name apart and the note of the split", s.Commands, s.Notes)
		}
	})
}
