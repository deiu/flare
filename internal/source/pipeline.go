package source

import (
	"context"
	"sync"
)

// Consume runs work on every job with n goroutines and passes each result to
// apply on the calling goroutine, the only one that should write to the store.
// The first error from work or apply stops the run and is returned. When the
// run ends because ctx was cancelled, the context's cause (or error) is
// returned.
func Consume[J, R any](ctx context.Context, n int, jobs []J,
	work func(context.Context, J) (R, error), apply func(R) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	n = max(1, n)
	type out struct {
		res R
		err error
	}
	in := make(chan J)
	results := make(chan out)
	go func() {
		defer close(in)
		for _, j := range jobs {
			select {
			case in <- j:
			case <-ctx.Done():
				return
			}
		}
	}()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range in {
				res, err := work(ctx, j)
				select {
				case results <- out{res, err}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(results) }()

	var first error
	for o := range results {
		if first != nil {
			continue // drain
		}
		if o.err != nil {
			first = o.err
			cancel()
			continue
		}
		if err := apply(o.res); err != nil {
			first = err
			cancel()
		}
	}
	if first == nil {
		first = ctx.Err()
		if first != nil && context.Cause(ctx) != nil {
			first = context.Cause(ctx)
		}
	}
	return first
}
