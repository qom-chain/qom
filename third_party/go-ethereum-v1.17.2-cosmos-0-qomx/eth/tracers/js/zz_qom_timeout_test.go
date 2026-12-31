package js

import (
	"context"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/eth/tracers"
	"github.com/ethereum/go-ethereum/params"
)

// GHSA-2999-w3cc-ccf6: JS tracer constructors and setup() must respect
// tracers.Context.DeadlineCtx and interrupt the Goja VM promptly.
func TestQOMJSTracerConstructorTimeout(t *testing.T) {
	t.Run("infinite loop in constructor is interrupted", func(t *testing.T) {
		deadlineCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		start := time.Now()
		_, err := tracers.DefaultDirectory.New(
			"(function(){ while(true){} })()",
			&tracers.Context{DeadlineCtx: deadlineCtx},
			nil,
			params.MainnetChainConfig,
		)
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected error from timed-out JS tracer constructor")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("JS tracer constructor did not abort promptly: took %v", elapsed)
		}
	})

	t.Run("infinite loop in setup() is interrupted", func(t *testing.T) {
		deadlineCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		start := time.Now()
		_, err := tracers.DefaultDirectory.New(
			"{ setup: function(){ while(true){} }, result: function(){ return {}; }, fault: function(){} }",
			&tracers.Context{DeadlineCtx: deadlineCtx},
			nil,
			params.MainnetChainConfig,
		)
		elapsed := time.Since(start)
		if err == nil {
			t.Fatal("expected error from timed-out JS tracer setup()")
		}
		if elapsed > 2*time.Second {
			t.Fatalf("JS tracer setup() did not abort promptly: took %v", elapsed)
		}
	})

	t.Run("already expired context fails immediately", func(t *testing.T) {
		deadlineCtx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := tracers.DefaultDirectory.New(
			"{ result: function(){ return {}; }, fault: function(){} }",
			&tracers.Context{DeadlineCtx: deadlineCtx},
			nil,
			params.MainnetChainConfig,
		)
		if err == nil {
			t.Fatal("expected error for already-canceled DeadlineCtx")
		}
	})
}
