package sandbox

import (
	"context"
	"sync/atomic"
)

// Production startup binds a remote runner once. Neither serialized workflows
// nor tool inputs can set a runner or choose a host.
var configured atomic.Pointer[Runner]

func Configure(r Runner) error {
	if r == nil || !configured.CompareAndSwap(nil, &r) {
		return ErrUnavailable
	}
	return nil
}

type runnerKey struct{}

// WithRunner binds a trusted execution capability to one server-side context.
func WithRunner(ctx context.Context, r Runner) context.Context {
	return context.WithValue(ctx, runnerKey{}, &r)
}

func Execute(ctx context.Context, req Request) (Result, error) {
	r, ok := ctx.Value(runnerKey{}).(*Runner)
	if !ok {
		r = configured.Load()
	}
	if r == nil || *r == nil {
		return Result{}, ErrUnavailable
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	req, err := req.Validated()
	if err != nil {
		return Result{}, err
	}
	return (*r).Run(ctx, req)
}
