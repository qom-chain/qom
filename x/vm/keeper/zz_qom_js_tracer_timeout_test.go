package keeper

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/eth/tracers"
	"github.com/ethereum/go-ethereum/params"
)

// GHSA-2999-w3cc-ccf6: verify tracers.Context carries DeadlineCtx into
// tracers.DefaultDirectory.New so constructors observe the trace timeout.
func TestQOMTracerContextCarriesDeadline(t *testing.T) {
	const name = "qomTestDeadlineTracer"
	var gotDeadline bool
	tracers.DefaultDirectory.Register(name, func(ctx *tracers.Context, _ json.RawMessage, _ *params.ChainConfig) (*tracers.Tracer, error) {
		if ctx == nil || ctx.DeadlineCtx == nil {
			return nil, errors.New("missing DeadlineCtx")
		}
		_, gotDeadline = ctx.DeadlineCtx.Deadline()
		<-ctx.DeadlineCtx.Done()
		return nil, ctx.DeadlineCtx.Err()
	}, false)

	deadlineCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := tracers.DefaultDirectory.New(name, &tracers.Context{DeadlineCtx: deadlineCtx}, nil, params.MainnetChainConfig)
	elapsed := time.Since(start)
	if !gotDeadline {
		t.Fatal("tracer constructor did not receive DeadlineCtx with deadline")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("constructor did not respect deadline: took %v", elapsed)
	}
}
