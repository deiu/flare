package source

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/deiu/flare/internal/source/gitsync"
	"github.com/deiu/flare/internal/store"
)

// Cursor values in the source state of a Git-backed source. A run that stops
// between the Git update and the last write leaves gitDirty, and the next run
// starts from a new clone, because the clone is already ahead of the store.
const (
	gitDirty  = "applying"
	gitSynced = "synced"
)

// SyncGit updates the clone in dir and calls apply with the changes. The
// source state is marked before Git moves the clone, so a run that stops
// anywhere after that starts from a new clone next time. A Git error restores
// the previous state. apply may change st (for example ETag or Extra); the
// state is saved, with the cursor set to synced, only when apply succeeds.
// An error from apply leaves the marker. Errors are prefixed with name, except
// a failure to read or save the state.
func SyncGit(ctx context.Context, env *Env, name, url, dir, subdir string,
	apply func(ch gitsync.Changes, st *store.State) error) (gitsync.Changes, error) {
	st, err := env.Store.SourceState(name)
	if err != nil {
		return gitsync.Changes{}, err
	}
	prev := st
	forceClone := env.Full || st.Cursor != gitSynced
	st.Cursor = gitDirty
	if err := env.Store.SetSourceState(name, st); err != nil {
		return gitsync.Changes{}, err
	}
	fail := func(err error) (gitsync.Changes, error) {
		if rerr := env.Store.SetSourceState(name, prev); rerr != nil {
			err = errors.Join(err, rerr)
		}
		return gitsync.Changes{}, fmt.Errorf("%s: %w", name, err)
	}
	if forceClone {
		if err := os.RemoveAll(dir); err != nil {
			return fail(err)
		}
	}
	ch, err := gitsync.Sync(ctx, url, dir, subdir)
	if err != nil {
		return fail(err)
	}
	if err := apply(ch, &st); err != nil {
		return ch, fmt.Errorf("%s: %w", name, err)
	}
	st.Cursor = gitSynced
	if err := env.Store.SetSourceState(name, st); err != nil {
		return ch, err
	}
	return ch, nil
}
