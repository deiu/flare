package things

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheManifestLineMatchesTheWholeName(t *testing.T) {
	const packageJSON = `{
  "name": "app",
  "dependencies": {
    "react-dom": "^18.0.0",
    "react": "^18.0.0"
  },
  "devDependencies": {
    "vitest": "^1.0.0"
  },
  "scripts": {"lodash": "echo lodash"},
  "overrides": {"lodash": "4.17.21"}
}
`
	const pyproject = `[project]
name = "app"
description = """
dependencies = ["requests"]
"""
dependencies = [
  # "requests>=2",
  "foo-bar[extra]>=1.0; python_version < '3.12'",
]

[tool.poetry.dependencies]
Django = "^4.2"
`
	const requirements = "# requests==2.31.0\nflask==2.0.0  # web\n"
	const goMod = `module example.com/app

go 1.22

require (
	golang.org/x/net v0.30.0
	golang.org/x/text v0.3.0 // indirect
)

// require golang.org/x/old v1.0.0
replace golang.org/x/crypto => ../crypto
`
	const pipfile = "[packages]\nrequests = \"*\"\n\n[dev-packages]\n\"py-test\" = \"*\"\n"
	tests := []struct {
		name     string
		file     string // the manifest written in the folder
		content  string
		lock     string // the lock file base name
		tool     string
		pkg      string
		want     int
		wantPath bool // the manifest path comes back
	}{
		{"react is not react-dom", "package.json", packageJSON, "package-lock.json", "npm", "react", 5, true},
		{"react-dom is not react", "package.json", packageJSON, "pnpm-lock.yaml", "pnpm", "react-dom", 4, true},
		{"a devDependencies key", "package.json", packageJSON, "yarn.lock", "yarn", "vitest", 8, true},
		{"a name only in scripts and overrides", "package.json", packageJSON, "package-lock.json", "npm", "lodash", 0, true},
		{"pyproject Foo_Bar is foo-bar", "pyproject.toml", pyproject, "uv.lock", "uv", "Foo_Bar", 8, true},
		{"pyproject foo is not foo-bar", "pyproject.toml", pyproject, "uv.lock", "uv", "foo", 0, true},
		{"a pyproject name in a comment or a string", "pyproject.toml", pyproject, "uv.lock", "uv", "requests", 0, true},
		{"a poetry dependency table", "pyproject.toml", pyproject, "poetry.lock", "poetry", "django", 12, true},
		{"a commented requirement", "requirements.txt", requirements, "requirements.txt", "pip", "requests", 0, true},
		{"a requirement with a comment after it", "requirements.txt", requirements, "requirements.txt", "pip", "flask", 2, true},
		{"go.mod require block", "go.mod", goMod, "go.mod", "go", "golang.org/x/net", 6, true},
		{"go.mod comment and replace", "go.mod", goMod, "go.mod", "go", "golang.org/x/old", 0, true},
		{"go.mod replace only", "go.mod", goMod, "go.mod", "go", "golang.org/x/crypto", 0, true},
		{"a Pipfile dev package with a quoted key", "Pipfile", pipfile, "Pipfile.lock", "pipenv", "py_test", 5, true},
		{"no manifest", "other.txt", "", "package-lock.json", "npm", "react", 0, false},
		// A manifest over the limit is not read at all.
		{"a manifest over 1 MB", "package.json", `{"dependencies": {"react": "1"}, "description": "` + strings.Repeat("x", maxLocalFile) + `"}`,
			"package-lock.json", "npm", "react", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tt.file), []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			path, lines := manifestLines(filepath.Join(dir, tt.lock), tt.tool)
			if line := lines[manifestKey(tt.tool, tt.pkg)]; line != tt.want {
				t.Errorf("line = %d, want %d", line, tt.want)
			}
			if (path == filepath.Join(dir, tt.file)) != tt.wantPath {
				t.Errorf("path = %q, want the manifest: %v", path, tt.wantPath)
			}
		})
	}
}

// TestAManifestThatIsALinkIsNotRead checks the walker rule: Flare never
// follows a link, so a package.json that points elsewhere gives no line.
func TestAManifestThatIsALinkIsNotRead(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	target := filepath.Join(other, "package.json")
	if err := os.WriteFile(target, []byte(`{"dependencies": {"react": "1"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "package.json")); err != nil {
		t.Fatal(err)
	}
	if path, lines := manifestLines(filepath.Join(dir, "package-lock.json"), "npm"); path != "" || len(lines) != 0 {
		t.Errorf("manifestLines through a link = %q, %v; want nothing", path, lines)
	}
}

func TestDependabotURLFromTheRemote(t *testing.T) {
	const want = "https://github.com/deiu/flare/security/dependabot"
	remote := func(name, url string) string { return "[remote \"" + name + "\"]\n\turl = " + url + "\n" }
	tests := []struct {
		name   string
		config string // "" for no .git folder
		gitDir bool   // .git is a folder; else a file, as in a worktree
		want   string
	}{
		{"https", "[core]\n\tbare = false\n" + remote("origin", "https://github.com/deiu/flare.git"), true, want},
		{"ssh in the scp form", remote("origin", "git@github.com:deiu/flare.git"), true, want},
		{"ssh URL", remote("origin", "ssh://git@github.com/deiu/flare"), true, want},
		{"a remote that is not GitHub", remote("origin", "https://gitlab.com/deiu/flare.git"), true, ""},
		{"origin wins over an earlier GitHub remote", remote("fork", "https://github.com/bob/flare.git") + remote("origin", "https://github.com/deiu/flare.git"), true, want},
		{"a GitHub remote that is not origin", remote("origin", "https://gitlab.com/x/y.git") + remote("upstream", "https://github.com/deiu/flare"), true, want},
		{"a path with more than owner and repo", remote("origin", "https://github.com/deiu/flare/extra"), true, ""},
		{"no .git", "", true, ""},
		{".git is a file", "gitdir: /elsewhere\n", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := t.TempDir()
			switch {
			case tt.config == "":
			case tt.gitDir:
				if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(repo, ".git", "config"), []byte(tt.config), 0o644); err != nil {
					t.Fatal(err)
				}
			default:
				if err := os.WriteFile(filepath.Join(repo, ".git"), []byte(tt.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := DependabotURL(repo); got != tt.want {
				t.Errorf("DependabotURL = %q, want %q", got, tt.want)
			}
		})
	}
}
