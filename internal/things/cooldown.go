package things

// This file holds the words of an npm or pnpm step about the age of the
// versions that its command takes (dry run 4, P2, ruling R722). The commands
// name the fixed version of each direct package, but npm and pnpm take the
// newest version that the ranges allow for everything else, and a repo can
// ask for a cooldown: Dependabot waits that many days before it proposes a
// release. Flare reads no registry, so it cannot see the release dates; it
// says what the command does, and the cooldown that the repo asks for. The
// commands do not change; an npm step gets a second form of them that keeps
// the cooldown with --before (owner, 2026-11-17, R728).

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/deiu/flare/internal/finding"
)

// maxCooldownDays is the highest number of days that counts. The options
// reference of Dependabot (read on 2026-11-17) names no maximum for the
// cooldown days, only a default of 3. A wait of more than a year is not a
// cooldown that Flare repeats in a note or a --before date (R722, R728).
const maxCooldownDays = 365

// newestNote is the general note of an npm or pnpm update or refresh step,
// "" for any other step or tool.
func newestNote(kind, tool string) string {
	var install, update string
	switch tool {
	case finding.ToolNPM:
		install, update = "npm install", "npm update"
	case finding.ToolPnpm:
		install, update = "pnpm update", "pnpm update"
	default:
		return ""
	}
	switch kind {
	case StepUpdate:
		return install + " sets each package that it names to the version of this step, and it can take the newest version that the ranges allow for a package that they bring in. That version can be newer than the version that this plan names, and only days old."
	case StepRefresh:
		return update + " takes the newest version inside the ranges, which can be newer than the version that this plan names, and only days old."
	}
	return ""
}

// cooldown is what a folder asks for the age of the versions that it takes:
// the days of the npm entries of the Dependabot file of the repo (file is
// the name that was read), and the min-release-age and before settings of
// the .npmrc of the folder, which npm reads for npm only.
type cooldown struct {
	days        int
	file        string
	npmrcDays   int
	npmrcBefore bool
}

// cooldownOf reads the cooldown of a folder of an npm or pnpm lock file. A
// file that is missing, too big or does not parse gives nothing.
func cooldownOf(tool, repo, folder string) cooldown {
	var c cooldown
	if tool != finding.ToolNPM && tool != finding.ToolPnpm {
		return c
	}
	c.days, c.file = dependabotDays(repo)
	if tool == finding.ToolNPM {
		c.npmrcDays, c.npmrcBefore = npmrcAge(folder)
	}
	return c
}

// notes gives the sentences about the cooldown. Only a number of days and
// the presence of before go into a sentence, never other text of a file.
func (c cooldown) notes() []string {
	var out []string
	// The lock file holds no release dates, so the sentence points at the
	// registry. The file name is the one that was read, a fixed name.
	if c.days > 0 {
		out = append(out, "This repo asks for a cooldown of "+strconv.Itoa(c.days)+
			" days in .github/"+c.file+", and a version that the command takes can be younger than that. Check the release dates in the registry (for example on the npm page of each package) before you commit.")
	}
	// npm reads min-release-age in days: it installs only versions that were
	// available more than that many days ago, and the command stops with an
	// error when no version is (npm 11.20.0, docs/content/using-npm/config.md,
	// "min-release-age").
	if c.npmrcDays > 0 {
		out = append(out, "The .npmrc of this folder sets min-release-age to "+strconv.Itoa(c.npmrcDays)+
			" days, so npm takes no version younger than that. A version that this plan names can be younger, and npm then stops with an error.")
	}
	if c.npmrcBefore {
		out = append(out, "The .npmrc of this folder sets before, so npm takes no version published after that date. A version that this plan names can be newer, and npm then stops with an error.")
	}
	return out
}

// beforeDate gives the date of the --before option that keeps the cooldown
// of the Dependabot file in an npm command, or "" when no command gets one
// (R728): only npm has the option, an .npmrc that sets min-release-age or
// before already keeps a wait, and with no scan time there is no date. The
// date is the UTC date of the scan minus the days, built from a number of 1
// to 365 and never from text of a file.
func (c cooldown) beforeDate(tool string, now time.Time) string {
	if tool != finding.ToolNPM || c.days <= 0 || c.npmrcDays > 0 || c.npmrcBefore || now.IsZero() {
		return ""
	}
	return now.UTC().AddDate(0, 0, -c.days).Format("2006-01-02")
}

// cooldownCommandNote is the note of a step that has CooldownCommands. With
// before, npm installs only versions available on or before the date, and
// the command stops with an error when none is (npm 11.20.0,
// docs/content/using-npm/config.md, "before"); an update can also find the
// old version the newest one that is old enough.
func cooldownCommandNote(days int, file, date string) string {
	return "The cooldown commands of this step keep the cooldown of " + strconv.Itoa(days) + " days of .github/" + file +
		": each is a command of this step with --before=" + date + ", the date of the scan minus " + strconv.Itoa(days) +
		" days, so a later run keeps a longer wait. Run one form, not both. With --before, npm install and npm update stop with \"No matching version found\" when no version that they need is old enough, and npm update can also keep the old version, which still has the flaw, with no error. In both cases run the plain command and check the release dates in the registry; after a cooldown command, scan again to see whether the flaw is gone."
}

// dependabotDays gives the highest cooldown in days of the npm entries of the
// Dependabot file of a repo (default-days and the semver days), or 0, and the
// name of the file that it read. The
// highest is the safe side: the person checks the dates against the longest
// wait that the repo asks for.
func dependabotDays(repo string) (int, string) {
	if repo == "" {
		return 0, ""
	}
	for _, name := range []string{"dependabot.yml", "dependabot.yaml"} {
		data, ok := readLocal(filepath.Join(repo, ".github", name))
		if !ok {
			continue
		}
		var cfg struct {
			Updates []struct {
				Ecosystem string `yaml:"package-ecosystem"`
				Cooldown  struct {
					Default *int `yaml:"default-days"`
					Major   *int `yaml:"semver-major-days"`
					Minor   *int `yaml:"semver-minor-days"`
					Patch   *int `yaml:"semver-patch-days"`
				} `yaml:"cooldown"`
			} `yaml:"updates"`
		}
		if yaml.Unmarshal(data, &cfg) != nil {
			return 0, ""
		}
		most := 0
		for _, u := range cfg.Updates {
			// Dependabot uses the ecosystem npm for npm, pnpm and Yarn.
			if u.Ecosystem != "npm" {
				continue
			}
			for _, d := range []*int{u.Cooldown.Default, u.Cooldown.Major, u.Cooldown.Minor, u.Cooldown.Patch} {
				if d != nil && *d > most && *d <= maxCooldownDays {
					most = *d
				}
			}
		}
		return most, name
	}
	return 0, ""
}

// npmrcAge reads min-release-age (days) and whether before is set from the
// .npmrc of a folder. A line that is a comment, or a value that is not a
// whole number of days in bounds, counts as no setting.
func npmrcAge(folder string) (days int, before bool) {
	if folder == "" {
		return 0, false
	}
	data, ok := readLocal(filepath.Join(folder, ".npmrc"))
	if !ok {
		return 0, false
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64<<10), maxLocalFile)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "min-release-age":
			if n, err := strconv.Atoi(value); err == nil && n > 0 && n <= maxCooldownDays {
				days = n
			}
		case "before":
			before = value != ""
		}
	}
	return days, before
}
