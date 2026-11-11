package feed

import "regexp"

// The values of AppGuide.Updates: how an app gets its updates (spec 5.1). An
// empty value means that the entry does not say.
const (
	UpdatesSelf           = "self"
	UpdatesAppStore       = "app_store"
	UpdatesHomebrewOnly   = "homebrew_only"
	UpdatesVendorDownload = "vendor_download"
	UpdatesMacOS          = "macos"
)

// The ids of the two fallback entries and the one placeholder of a step
// (spec 5.1, R504). A default holds only id, name and update_steps, so it
// never gives a description, a link or a cask to an app it does not know.
const (
	AppDefault         = "default"
	AppDefaultRelaunch = "default-relaunch"
	AppNamePlaceholder = "{name}"
)

// AppGuide is the guidance for one app, the payload of a put entry in the
// apps shard (spec 5.1). The steps are plain text: no field is ever run as a
// command (spec 5.4), the one command Flare makes is built in Go from a cask
// token that passes ValidCaskToken.
type AppGuide struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	BundleIDs       []string `json:"bundle_ids,omitempty"`
	Description     string   `json:"description,omitempty"`
	Updates         string   `json:"updates,omitempty"`
	UpdateSteps     []string `json:"update_steps"`
	RelaunchSteps   []string `json:"relaunch_steps,omitempty"`
	Casks           []string `json:"casks,omitempty"`
	ReleaseNotesURL string   `json:"release_notes_url,omitempty"`
	HomepageURL     string   `json:"homepage_url,omitempty"`
}

// caskTokenPattern is Homebrew's own cask token shape. It must start with a
// letter or digit and allows no space, slash or shell character, so a token
// that passes can sit in a command line as one safe word (spec 5.4).
var caskTokenPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]*$`)

// ValidCaskToken reports whether s may be put in a brew command. The pattern
// ends with "$", which in Go (without the m flag) matches only at the very end
// of the text, so a token with a trailing newline is refused.
func ValidCaskToken(s string) bool {
	return caskTokenPattern.MatchString(s)
}

// formulaNamePattern is the shape of a Homebrew formula name as the Cellar
// folder holds it: a lowercase letter or digit first, then lowercase letters,
// digits and "+", "-", "_", ".", "@". A name cannot start with a dash, so it
// never reads as an option, and none of its characters means anything to a
// shell, so a name that passes can sit in a command line as one safe word.
var formulaNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9@._+-]*$`)

// ValidFormulaName reports whether s may be put in a brew command. As for
// ValidCaskToken, the pattern ends with "$", which matches only at the very
// end, so a name with a trailing newline is refused.
func ValidFormulaName(s string) bool {
	return formulaNamePattern.MatchString(s)
}
