package source

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
)

// PanicError is a recovered panic, with the stack of the goroutine that
// panicked.
type PanicError struct {
	Value any
	Stack []byte
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Recovered returns a *PanicError for a value returned by recover. Call it in
// the deferred function, so the stack is the one of the panic.
func Recovered(v any) *PanicError { return &PanicError{Value: v, Stack: debug.Stack()} }

// safeWork calls work and turns a panic into a *PanicError.
func safeWork[J, R any](ctx context.Context, work func(context.Context, J) (R, error), j J) (res R, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = Recovered(v)
		}
	}()
	return work(ctx, j)
}

// Consume runs work on every job with n goroutines and passes each result to
// apply on the calling goroutine, the only one that should write to the store.
// The first error from work or apply stops the run and is returned; a panic
// in work is returned as a *PanicError. When the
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
				res, err := safeWork(ctx, work, j)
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
