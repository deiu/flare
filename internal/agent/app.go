package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/sys/unix"
)

// ErrNotTheApp means `--app` was given, but the Flare app did not start the
// engine (ruling R189). The command then changes nothing.
var ErrNotTheApp = errors.New("agent: --app works only when the Flare app starts the engine")

// appName is the file name of the app's own program in Contents/MacOS. The
// engine sits next to it in the same folder of the bundle.
const appName = "Flare"

// appIdentifier is the code signing identifier of the app: CFBundleIdentifier
// in app/Info.plist, which codesign takes as the identifier of the bundle.
// The requirement pins it, so another program of the same team (the engine
// itself, whose identifier is flare-engine, copied and named Flare) does not
// pass as the app. Change it together with Info.plist.
const appIdentifier = "dev.deiu.flare"

// codesignPath is absolute, so a fake codesign that an agent puts first on
// PATH is never run.
const codesignPath = "/usr/bin/codesign"

// codesignTimeout bounds each codesign call, so a hung codesign never blocks
// the command. A check of a signed bundle takes well under a second.
var codesignTimeout = 10 * time.Second

// teamPattern is the form of an Apple TeamIdentifier. Any other value is
// refused before it goes into the code requirement, so a strange value can
// never change what the requirement says.
var teamPattern = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// errControlCharacter means a path holds a control character. codesign
// prints the path inside its text output, so a newline in it could add a
// false line to what teamOf reads.
var errControlCharacter = errors.New("the path holds a control character")

// The codesign calls. Tests replace them, so the signature rules can be
// checked without the owner's signing identity.
var (
	teamOfProgram    = teamOf
	meetsRequirement = satisfies
)

// FromApp returns nil when the parent process is the Flare app binary that
// sits next to this engine binary and is signed with the app's identifier by
// the same team as the engine, and ErrNotTheApp otherwise (rulings R189 and
// R236). `folders set --app` and `agent enable --app` act for the owner
// without a typed yes, so a flag that an honest agent can pass is not
// enough. The name check stops an honest agent. The signature check of the
// running parent stops a program that an agent writes, because that program
// is not signed with the owner's identity. It cannot stop an agent that signs
// its own program with that identity, which works when the keychain lets
// codesign use the key without asking. It cannot stop a program that
// starts the engine and then replaces itself with the real Flare by exec,
// which keeps the process ID: only a secret that the app alone holds could.
// A hostile agent can work around every guard of agent access, for example
// by writing the engine database (engine design 12.6).
func FromApp() error {
	engine, err := os.Executable()
	if err != nil {
		return fmt.Errorf("%w: cannot find the engine's path: %v", ErrNotTheApp, err)
	}
	// One read of the parent's process ID serves both checks, so the name
	// and the signature are those of the same process.
	pid := os.Getppid()
	parent, err := parentPath(pid)
	if err != nil {
		return fmt.Errorf("%w: cannot read the parent process: %v", ErrNotTheApp, err)
	}
	if err := fromApp(engine, parent, pid); err != nil {
		return err
	}
	// A parent that exited during the check could have given its process
	// ID to another program, which the checks then read. While the parent
	// lives, its ID stays its own, and the engine's parent ID stays the same.
	if os.Getppid() != pid {
		return fmt.Errorf("%w: the parent process exited during the check", ErrNotTheApp)
	}
	return nil
}

// fromApp checks the parent process against the engine program: parent is
// the program path of the process pid. The name check goes first, because
// it needs no other process.
func fromApp(engine, parent string, pid int) error {
	if pid <= 1 {
		// The parent exited and launchd took the engine as its child, so
		// no app is there to check.
		return fmt.Errorf("%w: the parent process has exited", ErrNotTheApp)
	}
	if !parentIsApp(engine, parent) {
		return fmt.Errorf("%w: the parent process is not the Flare app", ErrNotTheApp)
	}
	team, err := teamOfProgram(engine)
	if err != nil {
		return fmt.Errorf("%w: cannot read the engine's signature: %v", ErrNotTheApp, err)
	}
	if team == "" {
		// An ad hoc or unsigned engine has no team to compare with, so any
		// program could pass as its app.
		return fmt.Errorf("%w: this build of Flare is not signed", ErrNotTheApp)
	}
	if !teamPattern.MatchString(team) {
		return fmt.Errorf("%w: the engine's team %q is not a team identifier", ErrNotTheApp, team)
	}
	// teamOf reads codesign's text output, which also prints names that the
	// signer chose. The engine must meet the requirement of the team that
	// was read, so a false team line does not pass (ruling R232).
	if err := meetsRequirement(engine, teamRequirement(team)); err != nil {
		return fmt.Errorf("%w: the engine is not signed by team %s: %v", ErrNotTheApp, team, err)
	}
	if err := meetsRequirement(strconv.Itoa(pid), appRequirement(team)); err != nil {
		return fmt.Errorf("%w: the Flare app is not signed by team %s: %v", ErrNotTheApp, team, err)
	}
	return nil
}

// teamRequirement is the code requirement of a program that a certificate
// of team signed. Apple puts the team in the OU of the leaf certificate of
// Apple Development and Developer ID identities.
func teamRequirement(team string) string {
	return fmt.Sprintf(`=anchor apple generic and certificate leaf[subject.OU] = "%s"`, team)
}

// appRequirement is the code requirement of the Flare app of team.
func appRequirement(team string) string {
	return fmt.Sprintf(`=identifier "%s" and anchor apple generic and certificate leaf[subject.OU] = "%s"`, appIdentifier, team)
}

// parentIsApp reports whether parent is the app binary next to engine. Both
// paths go through filepath.EvalSymlinks, so a link named Flare next to the
// engine that points to another program does not pass, and a link elsewhere
// that points to the real app binary does.
func parentIsApp(engine, parent string) bool {
	e, err := filepath.EvalSymlinks(engine)
	if err != nil {
		return false
	}
	p, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return false
	}
	return filepath.Dir(p) == filepath.Dir(e) && filepath.Base(p) == appName
}

// parentPath returns the program path of the process pid, as
// kern.procargs2 gives it: 4 bytes of argument count, then the path up to
// the first NUL. The path is the one given to exec, kept in the process's
// own memory: it can be relative, and the process can change it. So the
// name check that uses it is only a cheap first check; the signature check
// of the running process by its ID does the real work (ruling R236). This
// needs no cgo, which the engine does not use.
func parentPath(pid int) (string, error) {
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", err
	}
	return execPathOf(buf)
}

// execPathOf reads the program path from a kern.procargs2 buffer.
func execPathOf(buf []byte) (string, error) {
	if len(buf) < 5 {
		return "", errors.New("kern.procargs2 is too short")
	}
	rest := buf[4:]
	end := bytes.IndexByte(rest, 0)
	if end <= 0 {
		return "", errors.New("kern.procargs2 has no program path")
	}
	return string(rest[:end]), nil
}

// teamOf returns the TeamIdentifier of a signed program, or "" when it has
// none (an ad hoc signature says "not set"). codesign -dv writes it on
// standard error, among lines that hold the path and the identifier that
// the signer chose. A path with a control character is refused, and the
// output must hold exactly one TeamIdentifier line, so a newline in a name
// cannot add a second one. The caller still checks the team against the
// signature (fromApp). It is a local check and makes no network request.
func teamOf(path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if strings.ContainsFunc(path, unicode.IsControl) {
		return "", errControlCharacter
	}
	out, err := runCodesign("-dv", "--", path)
	if err != nil {
		return "", err
	}
	var teams []string
	for line := range strings.Lines(out) {
		if team, ok := strings.CutPrefix(strings.TrimRight(line, "\n"), "TeamIdentifier="); ok {
			teams = append(teams, team)
		}
	}
	switch {
	case len(teams) != 1:
		return "", fmt.Errorf("codesign printed %d TeamIdentifier lines, want 1", len(teams))
	case teams[0] == "not set":
		return "", nil
	}
	return teams[0], nil
}

// satisfies returns nil when target meets the code requirement req. A
// target that is a decimal number is a process ID: codesign then checks the
// code that runs, not only the file at its program path, and --strict also
// checks the program on disk (ruling R236). Any other target is made an
// absolute path, so a path that starts with a digit is never read as a
// process ID. --verify without --check-notarization stays on the Mac.
func satisfies(target, req string) error {
	if _, err := strconv.Atoi(target); err != nil {
		if target, err = filepath.Abs(target); err != nil {
			return err
		}
	}
	_, err := runCodesign("--verify", "--strict", "-R", req, "--", target)
	return err
}

// runCodesign runs codesign with a time limit and an empty environment, so
// neither a hang nor a variable that the caller set changes the answer. It
// returns standard error, where codesign writes its details.
func runCodesign(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), codesignTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, codesignPath, args...)
	cmd.Env = []string{}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("codesign took longer than %v", codesignTimeout)
		}
		return "", fmt.Errorf("codesign: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stderr.String(), nil
}
