// Package source defines the interface every data source implements.
package source

import (
	"context"
	"log/slog"

	"github.com/deiu/flare/internal/appguide"
	"github.com/deiu/flare/internal/config"
	"github.com/deiu/flare/internal/fetch"
	"github.com/deiu/flare/internal/mapping"
	"github.com/deiu/flare/internal/store"
)

// Env is everything a source needs for one run.
type Env struct {
	Store   *store.Store
	Fetch   *fetch.Client
	Cfg     config.Config
	Mapping *mapping.Mapping
	Apps    *appguide.Guides // the app guidance of this run, loaded before any source
	Seq     int64            // sequence number of this run, from Store.BeginRun
	Full    bool             // force a full sync
	Log     *slog.Logger
	Workers int // decode worker count
}

// Stats counts what one sync changed. Puts and Deletes count only writes that
// changed the store.
type Stats struct {
	Puts, Deletes, Warnings int
	// RateLimitStop is true when the source stopped its work early because the
	// upstream answered with a rate limit, and Skipped is the number of items
	// it did not look up for that reason. Both stay zero for a source that
	// does not stop this way.
	RateLimitStop bool
	Skipped       int
}

// Source syncs one upstream feed into the store.
type Source interface {
	Name() string
	Sync(ctx context.Context, env *Env) (Stats, error)
}
