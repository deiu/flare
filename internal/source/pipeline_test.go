package source

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// A panic in a worker goroutine must come back as an error, not end the
// process.
func TestConsumeWorkerPanicIsError(t *testing.T) {
	jobs := []int{1, 2, 3, 4, 5, 6, 7, 8}
	var applied int
	err := Consume(context.Background(), 3, jobs, func(_ context.Context, j int) (int, error) {
		if j == 4 {
			var m map[string]int
			m["x"] = 1 // nil map write
		}
		return j, nil
	}, func(int) error { applied++; return nil })
	var pe *PanicError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %v, want a PanicError", err)
	}
	if !strings.Contains(pe.Error(), "assignment to entry in nil map") || !strings.Contains(string(pe.Stack), "pipeline_test.go") {
		t.Fatalf("panic error = %v, stack = %s", pe, pe.Stack)
	}
}

func TestConsumeAppliesAll(t *testing.T) {
	var sum int
	err := Consume(context.Background(), 2, []int{1, 2, 3}, func(_ context.Context, j int) (int, error) { return j, nil },
		func(r int) error { sum += r; return nil })
	if err != nil || sum != 6 {
		t.Fatalf("err %v sum %d", err, sum)
	}
}
