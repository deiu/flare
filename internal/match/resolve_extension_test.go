package match

import (
	"testing"

	"github.com/deiu/flare/internal/inventory"
)

func TestResolveKeepsAnExtensionThatHasAnEcosystem(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: "VSCode", Name: "ms-python.python", Version: "2024.2.1",
		SourceID: "ms-python.python", Location: inventory.Location{Path: "/h/.vscode/extensions/extensions.json"},
	}
	out, nc := Resolve(nil, map[string]bool{"VSCode": true}, []inventory.Component{c})
	if len(out) != 1 || out[0] != c || len(nc) != 0 {
		t.Errorf("a VS Code extension needs no product: out %+v, not checked %+v", out, nc)
	}
	out, nc = Resolve(nil, map[string]bool{}, []inventory.Component{c})
	if len(out) != 0 || len(nc) != 1 || nc[0].Reason != inventory.ReasonEcosystemNotInFeed {
		t.Errorf("without a vscode shard it is not checked: out %+v, not checked %+v", out, nc)
	}
}
