package dryrun

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// gitEnv is the environment of every git command: the process environment
// without the variables that point git at a repo, so that a harness started
// from a git hook cannot aim a command at the wrong repo, and with optional
// locks off, so that a status of a source repo never rewrites its index.
func gitEnv() []string {
	drop := []string{"GIT_DIR=", "GIT_WORK_TREE=", "GIT_INDEX_FILE=", "GIT_COMMON_DIR=",
		"GIT_OBJECT_DIRECTORY=", "GIT_ALTERNATE_OBJECT_DIRECTORIES=", "GIT_PREFIX=", "GIT_NAMESPACE="}
	var env []string
next:
	for _, e := range os.Environ() {
		for _, d := range drop {
			if strings.HasPrefix(e, d) {
				continue next
			}
		}
		env = append(env, e)
	}
	return append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
}

// git runs a git command in dir and returns its standard output.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-C", dir}, args...)...)
	cmd.Env = gitEnv()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// repoState is what the isolation proof compares for one source repo.
type repoState struct{ Head, Status string }

// stateOf reads HEAD and `git status --porcelain=v1`. With optional locks
// off, git does not refresh the index of a source repo, so reading it
// changes nothing. A repo with no commit has an empty HEAD.
func stateOf(ctx context.Context, dir string) (repoState, error) {
	head, err := git(ctx, dir, "rev-parse", "--verify", "-q", "HEAD")
	if err != nil {
		// rev-parse -q exits 1 with no output for a repo without a commit.
		head = ""
		if _, e := git(ctx, dir, "rev-parse", "--git-dir"); e != nil {
			return repoState{}, e
		}
	}
	status, err := git(ctx, dir, "status", "--porcelain=v1")
	if err != nil {
		return repoState{}, err
	}
	return repoState{Head: strings.TrimSpace(head), Status: status}, nil
}
