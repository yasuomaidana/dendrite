package models

import (
	"context"
	"errors"
	"fmt"
)

// ErrNoCandidate is returned by Try when the ladder is empty.
var ErrNoCandidate = errors.New("testintel: no candidate to try")

// Try calls fn with each candidate in order and returns the first success with the Result that
// records it. Any failure (a timeout, a gateway budget error, a schema that still fails after
// its repair retry) moves on to the next candidate; fn decides what counts as failing. Try stops
// early only when ctx ends, and then returns every error it saw.
func Try[T any](ctx context.Context, cands []Candidate, fn func(context.Context, Candidate) (T, error)) (T, Result, error) {
	var zero T
	if len(cands) == 0 {
		return zero, Result{}, ErrNoCandidate
	}
	var errs []error
	for _, c := range cands {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		v, err := fn(ctx, c)
		if err == nil {
			return v, Result{ModelUsed: c.Model, Rung: c.Rung, Degraded: c.Rung == RungDegraded}, nil
		}
		errs = append(errs, fmt.Errorf("%s %s: %w", c.Rung, c.Model, err))
	}
	return zero, Result{}, errors.Join(errs...)
}
