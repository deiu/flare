package agent

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// touch makes an empty file at path.
func touch(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestOnlyTheFlareBinaryNextToTheEngineIsTheApp checks the name part of
// ruling R189: only the program named Flare in the engine's own folder,
// after links are followed, is the app. Each row has its own folders,
// because the Mac's file system does not tell Flare from flare.
func TestOnlyTheFlareBinaryNextToTheEngineIsTheApp(t *testing.T) {
	rows := []struct {
		name  string
		setup func(t *testing.T) (engine, parent string)
		want  bool
	}{
		{"the Flare binary next to the engine is the app", func(t *testing.T) (string, string) {
			dir := t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			touch(t, filepath.Join(dir, "Flare"))
			return filepath.Join(dir, "flare-engine"), filepath.Join(dir, "Flare")
		}, true},
		{"a shell is not the app", func(t *testing.T) (string, string) {
			dir := t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			return filepath.Join(dir, "flare-engine"), "/bin/zsh"
		}, false},
		{"a Flare in another folder is not the app", func(t *testing.T) (string, string) {
			dir, other := t.TempDir(), t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			touch(t, filepath.Join(other, "Flare"))
			return filepath.Join(dir, "flare-engine"), filepath.Join(other, "Flare")
		}, false},
		{"a link elsewhere to the app binary is the app", func(t *testing.T) (string, string) {
			dir, other := t.TempDir(), t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			touch(t, filepath.Join(dir, "Flare"))
			if err := os.Symlink(filepath.Join(dir, "Flare"), filepath.Join(other, "link")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, "flare-engine"), filepath.Join(other, "link")
		}, true},
		{"a link named Flare next to the engine that points to another program is not the app", func(t *testing.T) (string, string) {
			dir, other := t.TempDir(), t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			touch(t, filepath.Join(other, "program"))
			if err := os.Symlink(filepath.Join(other, "program"), filepath.Join(dir, "Flare")); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(dir, "flare-engine"), filepath.Join(dir, "Flare")
		}, false},
		{"a file named flare in lower case is not the app", func(t *testing.T) (string, string) {
			dir := t.TempDir()
			touch(t, filepath.Join(dir, "flare-engine"))
			touch(t, filepath.Join(dir, "flare"))
			return filepath.Join(dir, "flare-engine"), filepath.Join(dir, "flare")
		}, false},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			engine, parent := r.setup(t)
			if got := parentIsApp(engine, parent); got != r.want {
				t.Errorf("parentIsApp(%s, %s) = %v, want %v", engine, parent, got, r.want)
			}
		})
	}
}

// signer is who signed a program in TestTheAppMustBeSignedByTheTeamOfTheEngine:
// its identifier and the team of its certificate ("" for ad hoc).
type signer struct{ id, team string }

// meets says whether a program of s satisfies req, for the requirements that
// fromApp builds: an ad hoc program meets none, the team requirement needs
// the team, and the app requirement also needs the app's identifier.
func (s signer) meets(req string) bool {
	if s.team == "" {
		return false
	}
	return req == teamRequirement(s.team) || (s.id == appIdentifier && req == appRequirement(s.team))
}

// TestTheAppMustBeSignedByTheTeamOfTheEngine checks the signature part of
// rulings R189, R232 and R236 with the codesign calls replaced: the parent
// passes only when it still runs, the engine has a well-formed team that its
// own signature proves, and the running parent process carries the app's
// identifier and is signed by that team.
func TestTheAppMustBeSignedByTheTeamOfTheEngine(t *testing.T) {
	errCodesign := errors.New("codesign failed")
	rows := []struct {
		name        string
		pid         int
		engineClaim string // the team that teamOf reads
		engineErr   error
		engine      signer // who really signed the engine
		parent      signer
		parentErr   error
		wantErr     bool
	}{
		{"the app of the same team passes", 4242, "ABCDE12345", nil, signer{"flare-engine", "ABCDE12345"}, signer{appIdentifier, "ABCDE12345"}, nil, false},
		{"another team is refused", 4242, "ABCDE12345", nil, signer{"flare-engine", "ABCDE12345"}, signer{appIdentifier, "ZZZZZ99999"}, nil, true},
		{"an engine with no team is refused", 4242, "", nil, signer{"flare-engine", ""}, signer{appIdentifier, ""}, nil, true},
		{"a team that is not 10 letters or digits is refused", 4242, `ABCDE" or true`, nil, signer{"flare-engine", `ABCDE" or true`}, signer{appIdentifier, `ABCDE" or true`}, nil, true},
		{"a false team line of an ad hoc engine is refused", 4242, "ABCDE12345", nil, signer{"flare-engine", ""}, signer{appIdentifier, "ABCDE12345"}, nil, true},
		{"a program of the same team with another identifier is refused", 4242, "ABCDE12345", nil, signer{"flare-engine", "ABCDE12345"}, signer{"flare-engine", "ABCDE12345"}, nil, true},
		{"a codesign error on the engine is refused", 4242, "ABCDE12345", errCodesign, signer{"flare-engine", "ABCDE12345"}, signer{appIdentifier, "ABCDE12345"}, nil, true},
		{"a codesign error on the parent is refused", 4242, "ABCDE12345", nil, signer{"flare-engine", "ABCDE12345"}, signer{appIdentifier, "ABCDE12345"}, errCodesign, true},
		{"a parent that exited, so launchd is the parent, is refused", 1, "ABCDE12345", nil, signer{"flare-engine", "ABCDE12345"}, signer{appIdentifier, "ABCDE12345"}, nil, true},
	}
	dir := t.TempDir()
	engine, parent := filepath.Join(dir, "flare-engine"), filepath.Join(dir, "Flare")
	touch(t, engine)
	touch(t, parent)
	oldTeam, oldMeets := teamOfProgram, meetsRequirement
	t.Cleanup(func() { teamOfProgram, meetsRequirement = oldTeam, oldMeets })
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			teamOfProgram = func(string) (string, error) { return r.engineClaim, r.engineErr }
			meetsRequirement = func(target, req string) error {
				var s signer
				switch target {
				case engine:
					s = r.engine
				case strconv.Itoa(r.pid):
					if r.parentErr != nil {
						return r.parentErr
					}
					s = r.parent
				default:
					return errors.New("another program was checked")
				}
				if !s.meets(req) {
					return errors.New("the requirement failed")
				}
				return nil
			}
			err := fromApp(engine, parent, r.pid)
			if r.wantErr && !errors.Is(err, ErrNotTheApp) {
				t.Errorf("fromApp = %v, want ErrNotTheApp", err)
			}
			if !r.wantErr && err != nil {
				t.Errorf("fromApp = %v, want nil", err)
			}
		})
	}
}

// signAdHoc copies /usr/bin/true to path and signs the copy ad hoc, with the
// identifier id when it is not empty.
func signAdHoc(t *testing.T, path, id string) {
	t.Helper()
	src, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Skip("no /usr/bin/true to copy:", err)
	}
	if err := os.WriteFile(path, src, 0o755); err != nil {
		t.Fatal(err)
	}
	args := []string{"--force", "--sign", "-"}
	if id != "" {
		args = append(args, "--identifier", id)
	}
	if out, err := exec.Command(codesignPath, append(args, "--", path)...).CombinedOutput(); err != nil {
		t.Fatalf("codesign -s -: %v: %s", err, out)
	}
}

// TestAnAdHocBinaryHasNoTeam runs the real codesign on a copy that the test
// signs ad hoc, as `go build` and `make engine` sign the engine: such an
// engine has no team, so it can never accept --app.
func TestAnAdHocBinaryHasNoTeam(t *testing.T) {
	program := filepath.Join(t.TempDir(), "program")
	signAdHoc(t, program, "")
	team, err := teamOf(program)
	if err != nil {
		t.Fatal(err)
	}
	if team != "" {
		t.Errorf("team = %q, want no team", team)
	}
}

// TestAFalseTeamLineIsRefused runs the real codesign on ad hoc copies whose
// folder name or identifier holds a newline. codesign prints both in the
// text that teamOf reads, so a newline could add a false TeamIdentifier
// line before the real one (ruling R232). teamOf must refuse each, and the
// false team must also fail the requirement check of the program itself.
func TestAFalseTeamLineIsRefused(t *testing.T) {
	const falseLine = "\nTeamIdentifier=ABCDE12345\n"
	rows := []struct {
		name, folder, id string
	}{
		{"a folder name with a false team line", "x" + falseLine + "y", ""},
		{"an identifier with a false team line", "plain", "x" + falseLine + "y"},
		{"a folder name with a newline alone", "a\nb", ""},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), r.folder)
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			program := filepath.Join(dir, "program")
			signAdHoc(t, program, r.id)
			if team, err := teamOf(program); err == nil {
				t.Errorf("teamOf = %q, want an error", team)
			}
			if err := satisfies(program, teamRequirement("ABCDE12345")); err == nil {
				t.Error("the ad hoc program met the requirement of team ABCDE12345")
			}
		})
	}
}

// TestAnAdHocProcessFailsTheTeamRequirement runs the real codesign on the
// running test process, which `go test` signs ad hoc: the check by process
// ID must apply the team requirement and refuse it. The requirement that is
// always true passes, so the check surely reaches the process.
func TestAnAdHocProcessFailsTheTeamRequirement(t *testing.T) {
	// The Go linker signs a test binary ad hoc only on arm64; on Intel the
	// test process has no signature to check.
	if runtime.GOARCH != "arm64" {
		t.Skip("the Go linker signs ad hoc only on arm64")
	}
	pid := strconv.Itoa(os.Getpid())
	if err := satisfies(pid, "=always"); err != nil {
		t.Fatalf("the check by process ID failed on its own: %v", err)
	}
	if err := satisfies(pid, appRequirement("ABCDE12345")); err == nil {
		t.Error("an ad hoc process passed the app requirement")
	}
}

// TestTheParentPathOfThisTestIsAnAbsolutePath proves the read of
// kern.procargs2: the parent of the test binary (the go command) has an
// absolute program path that exists.
func TestTheParentPathOfThisTestIsAnAbsolutePath(t *testing.T) {
	path, err := parentPath(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(path) {
		t.Fatalf("parent path %q is not absolute", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("parent path %q: %v", path, err)
	}
}
