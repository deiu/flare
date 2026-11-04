package match

import (
	"testing"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

func TestResolveKeepsAnExtensionThatHasAnEcosystem(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: "VSCode", Name: "ms-python.python", Version: "2024.2.1",
		SourceID: "ms-python.python", Location: inventory.Location{Path: "/h/.vscode/extensions/extensions.json"},
	}
	out, nc := Resolve(nil, map[string]bool{"VSCode": true}, nil, []inventory.Component{c})
	if len(out) != 1 || out[0] != c || len(nc) != 0 {
		t.Errorf("a VS Code extension needs no product: out %+v, not checked %+v", out, nc)
	}
	out, nc = Resolve(nil, map[string]bool{}, nil, []inventory.Component{c})
	if len(out) != 0 || len(nc) != 1 || nc[0].Reason != inventory.ReasonEcosystemNotInFeed {
		t.Errorf("without a vscode shard it is not checked: out %+v, not checked %+v", out, nc)
	}
}

func TestResolveMapsABrowserExtensionWithAnEmptyEcosystem(t *testing.T) {
	products := []feed.Product{{ID: "ublock", Kind: "browser_extension", ExtensionIDs: []string{"cjpalhdlnbpafiamejdnhcphjbkeiagm"}}}
	c := inventory.Component{
		Kind: inventory.KindExtension, Name: "cjpalhdlnbpafiamejdnhcphjbkeiagm", Version: "1.5",
		SourceID: "cjpalhdlnbpafiamejdnhcphjbkeiagm", Location: inventory.Location{Path: "/h/Chrome/Default/Extensions/x"},
	}
	out, nc := Resolve(products, map[string]bool{feed.EcoBrowserExt: true}, nil, []inventory.Component{c})
	if len(nc) != 0 || len(out) != 1 || out[0].Ecosystem != feed.EcoBrowserExt || out[0].Name != "ublock" {
		t.Errorf("a mapped browser extension must resolve through the mapping: out %+v, not checked %+v", out, nc)
	}
}

func TestResolveDoesNotTrustAnotherEcosystemOnAnExtension(t *testing.T) {
	c := inventory.Component{
		Kind: inventory.KindExtension, Ecosystem: feed.EcoBrowserExt, Name: "abc", Version: "1",
		SourceID: "abc", Location: inventory.Location{Path: "/h/Chrome/Default/Extensions/abc"},
	}
	out, nc := Resolve(nil, map[string]bool{feed.EcoBrowserExt: true}, nil, []inventory.Component{c})
	if len(out) != 0 || len(nc) != 1 || nc[0].Reason != inventory.ReasonNotInMapping {
		t.Errorf("only VSCode skips the mapping: out %+v, not checked %+v", out, nc)
	}
}
