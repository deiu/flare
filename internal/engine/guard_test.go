package engine

import (
	"encoding/json"
	"testing"

	"github.com/deiu/flare/internal/finding"
	"github.com/deiu/flare/internal/guard"
	"github.com/deiu/flare/internal/inventory"
	"github.com/deiu/flare/internal/inventory/docker"
)

func TestFillGuardBuildsDockerExposureAndOmitsWhenClean(t *testing.T) {
	out := finding.NewOutput()
	out.Generated = savedAt
	raw := dockerRaw{
		answered: true,
		containers: []docker.Container{
			{
				Name: "dev-toolbox", State: "running", ImageRef: "local/dev-toolbox:latest",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/Users/alice/.ssh", Destination: "/root/.ssh", RW: false},
				},
			},
			{
				Name: "clean-web", State: "running", ImageRef: "node:22",
				Mounts: []docker.Mount{
					{Type: "bind", Source: "/Users/alice/dev/app", Destination: "/app", RW: true},
				},
			},
		},
	}
	if err := fillGuard(&out, raw, "/Users/alice"); err != nil {
		t.Fatal(err)
	}
	items, err := decodeGuard(out.Guard)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "docker-exposure|dev-toolbox" || items[0].Target != "~/.ssh" {
		t.Fatalf("guard items = %+v, want one item for dev-toolbox mounting ~/.ssh", items)
	}

	clean := finding.NewOutput()
	if err := fillGuard(&clean, dockerRaw{answered: true}, "/Users/alice"); err != nil {
		t.Fatal(err)
	}
	if len(clean.Guard) != 0 {
		t.Fatalf("clean guard = %s, want empty", clean.Guard)
	}
}

func TestMergeAreaKeepsGuardItemsOnFailedOrDockerOffCheckAndReplacesOnFreshCheck(t *testing.T) {
	saved := scanOf{at: savedAt}.output(t)
	dockerItem := guard.Item{ID: "docker-exposure|dev-toolbox", Kind: guard.KindExposure, Area: guard.AreaDocker, Verdict: guard.VerdictPassive, Target: "~/.ssh", Origin: "container · dev-toolbox", Badge: "Advisory"}
	codeItem := guard.Item{ID: "code-event|1", Kind: guard.KindEvent, Area: guard.AreaCode, Verdict: guard.VerdictBlocked, Urgent: true, Target: "~/.ssh/id_ed25519", Origin: "npm install · web", Badge: "Blocked"}
	rawSaved, err := json.Marshal([]guard.Item{codeItem, dockerItem})
	if err != nil {
		t.Fatal(err)
	}
	saved.Guard = rawSaved

	// Checking another area keeps Docker's Guard items untouched.
	codeCheck := scanOf{at: checkAt}.output(t)
	codeCheck.Guard, _ = json.Marshal([]guard.Item{codeItem})
	afterCode := merged(t, saved, codeCheck, AreaCode)
	got, err := decodeGuard(afterCode.Guard)
	if err != nil || len(got) != 2 {
		t.Fatalf("after code merge = %+v, err = %v; want both code and docker items", got, err)
	}

	// A Docker check while Docker is off keeps saved Docker Guard items.
	dockerOff := scanOf{at: checkAt}.output(t)
	dockerOff.NotChecked = []inventory.NotChecked{{Kind: inventory.KindImagePackage, Name: "Docker", Reason: inventory.ReasonDockerNotRunning}}
	afterOff := merged(t, saved, dockerOff, AreaDocker)
	got, err = decodeGuard(afterOff.Guard)
	if err != nil || len(got) != 2 {
		t.Fatalf("after docker-off merge = %+v, err = %v; want saved docker item kept", got, err)
	}

	// A fresh clean Docker check clears Docker exposure while keeping code items.
	cleanDocker := scanOf{at: checkAt}.output(t)
	afterClean := merged(t, saved, cleanDocker, AreaDocker)
	got, err = decodeGuard(afterClean.Guard)
	if err != nil || len(got) != 1 || got[0].ID != codeItem.ID {
		t.Fatalf("after clean docker merge = %+v, err = %v; want only code item", got, err)
	}
}
