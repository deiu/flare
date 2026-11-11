package finding

import (
	"path/filepath"

	"github.com/deiu/flare/internal/feed"
	"github.com/deiu/flare/internal/inventory"
)

// CellarFormula returns the name of the Homebrew formula that a component is,
// read from the folder that the scan found it in (<prefix>/Cellar/<name>/
// <version>), and false for any other component. It holds only for a formula
// and for a runtime that Homebrew installed, and only when the name passes
// feed.ValidFormulaName: the name in the command is a folder name of this
// Mac, never text of the feed (commands are never data, R650). The product
// mapping renames a formula component to its upstream product, so the folder
// is the one place that still holds the formula name.
func CellarFormula(c inventory.Component) (string, bool) {
	if !isBrewFormula(c) {
		return "", false
	}
	nameDir := filepath.Dir(filepath.ToSlash(c.Location.Path))
	if filepath.Base(filepath.Dir(nameDir)) != "Cellar" {
		return "", false
	}
	name := filepath.Base(nameDir)
	if !feed.ValidFormulaName(name) {
		return "", false
	}
	return name, true
}

// isBrewFormula reports whether brew upgrade is how a component is updated:
// a formula, or a runtime that Homebrew installed.
func isBrewFormula(c inventory.Component) bool {
	return c.Kind == inventory.KindFormula ||
		c.Kind == inventory.KindRuntime && c.Runtime != nil && c.Runtime.Manager == "homebrew"
}

// brewUpgradeAction gives a formula action its fix: brew upgrade of its
// Cellar folder name. With no name that is safe to paste, the one step names
// the plain command that has no name in it, so that the person can still act
// (dry run 2, P19, R650).
func brewUpgradeAction(c inventory.Component, a Action) Action {
	if name, ok := CellarFormula(c); ok {
		a.Command = "brew upgrade " + name
		return a
	}
	return brewNoCommand(a)
}

// BrewNoCommandStep says what to do for a Homebrew package whose name is not
// safe to paste in a command. The name is not in it.
const BrewNoCommandStep = "Flare gives no command for a package whose name is not safe to paste in a shell. Run brew upgrade in a terminal with no name: it updates every Homebrew package that has a newer version."

func brewNoCommand(a Action) Action {
	a.Command = ""
	a.Steps = []string{BrewNoCommandStep}
	return a
}

// brewCaskAction is brewUpgradeAction for a cask, whose name is the token of
// its Caskroom folder (SourceID).
func brewCaskAction(c inventory.Component, a Action) Action {
	if token := sourceOr(c); feed.ValidCaskToken(token) {
		a.Command = "brew upgrade --cask " + token
		return a
	}
	return brewNoCommand(a)
}
