package types

import (
	"sync"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// QOM hardening v3 (QOM-SEC-40/42): helpers for the per-execution caches and
// for cancelling a running EVM from a query deadline.

type queryCtxKey struct{}

// MarkQueryContext tags a context built by an EVM gRPC query handler
// (EthCall, EstimateGas, TraceTx, TraceBlock, TraceCall). Only these contexts
// get the per-execution caches below the hardening v3 height, so DeliverTx
// (where Cosmos-side KV gas of internal EVM calls is metered) is unchanged
// until activation.
func MarkQueryContext(ctx sdk.Context) sdk.Context {
	if ctx.Context() == nil {
		return ctx
	}
	return ctx.WithValue(queryCtxKey{}, true)
}

// IsQueryContext reports whether ctx was tagged by MarkQueryContext.
func IsQueryContext(ctx sdk.Context) bool {
	if ctx.Context() == nil {
		return false
	}
	v, _ := ctx.Value(queryCtxKey{}).(bool)
	return v
}

// EVMCancelSlot collects the Cancel functions of every EVM created under a
// query context so a deadline can abort them (the interpreter checks the
// abort flag on JUMP/JUMPI, so every loop stops).
type EVMCancelSlot struct {
	mu        sync.Mutex
	cancels   []func()
	cancelled bool
}

type evmCancelKey struct{}

// WithEVMCancelSlot attaches a new cancel slot to ctx.
func WithEVMCancelSlot(ctx sdk.Context) (sdk.Context, *EVMCancelSlot) {
	slot := &EVMCancelSlot{}
	if ctx.Context() == nil {
		return ctx, slot
	}
	return ctx.WithValue(evmCancelKey{}, slot), slot
}

// EVMCancelSlotFrom returns the slot attached to ctx, or nil.
func EVMCancelSlotFrom(ctx sdk.Context) *EVMCancelSlot {
	if ctx.Context() == nil {
		return nil
	}
	s, _ := ctx.Value(evmCancelKey{}).(*EVMCancelSlot)
	return s
}

// Register records an EVM's cancel function; if the slot was already
// cancelled the EVM is cancelled at once.
func (s *EVMCancelSlot) Register(cancel func()) {
	if s == nil || cancel == nil {
		return
	}
	s.mu.Lock()
	if s.cancelled {
		s.mu.Unlock()
		cancel()
		return
	}
	s.cancels = append(s.cancels, cancel)
	s.mu.Unlock()
}

// Cancel aborts every registered EVM and any registered later.
func (s *EVMCancelSlot) Cancel() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.cancelled = true
	cancels := s.cancels
	s.cancels = nil
	s.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// Cancelled reports whether Cancel was called.
func (s *EVMCancelSlot) Cancelled() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cancelled
}
