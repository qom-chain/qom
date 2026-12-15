package keeper

import (
	"errors"
	"math/big"
	"sync/atomic"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
)

// QOM hardening v3 (QOM-SEC-33/34/37, node-local): bound what one trace can
// retain, and make a fired deadline actually stop the tracer work.
//
// geth tracers record whatever the EVM feeds them: callTracer keeps every
// CALL input, and the struct logger keeps memory/stack per opcode, so
// the retained size needs its own bound. Stopping a tracer
// only sets a flag, the EVM runs on until its gas is gone, and the keeper
// then marshalled the whole retained result anyway. traceBudget sits between
// the EVM and the tracer: it counts the bytes the tracer is handed, and once
// the budget is exceeded or the deadline fires it stops forwarding the heavy
// hooks and the keeper returns an error without building the result.
const MaxTraceRetainedBytes = 32 * 1024 * 1024

var (
	errTraceBudgetExceeded = errors.New("trace exceeded the node's retained-data budget")
	errTraceTimeout        = errors.New("execution timeout")
)

type traceBudget struct {
	used        int64
	limit       int64
	stopped     atomic.Bool
	reason      atomic.Value // error
	structLog   bool
	withMemory  bool
	withStack   bool
	withRetData bool
}

func (b *traceBudget) stop(err error) {
	if b.stopped.CompareAndSwap(false, true) {
		b.reason.Store(err)
	}
}

// Err returns why the trace was cut short, or nil.
func (b *traceBudget) Err() error {
	if !b.stopped.Load() {
		return nil
	}
	if err, ok := b.reason.Load().(error); ok {
		return err
	}
	return errTraceBudgetExceeded
}

// charge adds n bytes and reports whether forwarding may continue.
func (b *traceBudget) charge(n int) bool {
	if b.stopped.Load() {
		return false
	}
	b.used += int64(n)
	if b.used > b.limit {
		b.stop(errTraceBudgetExceeded)
		return false
	}
	return true
}

// wrap returns a copy of h whose heavy hooks are metered. All other hooks are
// forwarded unchanged, so a trace that stays within budget is identical.
func (b *traceBudget) wrap(h *tracing.Hooks) *tracing.Hooks {
	if h == nil {
		return nil
	}
	w := *h
	if h.OnEnter != nil {
		inner := h.OnEnter
		w.OnEnter = func(depth int, typ byte, from, to common.Address, input []byte, gas uint64, value *big.Int) {
			if b.charge(128 + len(input)) {
				inner(depth, typ, from, to, input, gas, value)
			}
		}
	}
	if h.OnExit != nil {
		inner := h.OnExit
		w.OnExit = func(depth int, output []byte, gasUsed uint64, err error, reverted bool) {
			if b.charge(64 + len(output)) {
				inner(depth, output, gasUsed, err, reverted)
			}
		}
	}
	if h.OnOpcode != nil {
		inner := h.OnOpcode
		w.OnOpcode = func(pc uint64, op byte, gas, cost uint64, scope tracing.OpContext, rData []byte, depth int, err error) {
			n := 0
			if b.structLog {
				n = 128
				if b.withMemory && scope != nil {
					n += len(scope.MemoryData())
				}
				if b.withStack && scope != nil {
					n += 32 * len(scope.StackData())
				}
				if b.withRetData {
					n += len(rData)
				}
			}
			if b.charge(n) {
				inner(pc, op, gas, cost, scope, rData, depth, err)
			}
		}
	}
	if h.OnFault != nil {
		inner := h.OnFault
		w.OnFault = func(pc uint64, op byte, gas, cost uint64, scope tracing.OpContext, depth int, err error) {
			if b.charge(64) {
				inner(pc, op, gas, cost, scope, depth, err)
			}
		}
	}
	if h.OnLog != nil {
		inner := h.OnLog
		w.OnLog = func(l *ethtypes.Log) {
			n := 128
			if l != nil {
				n += len(l.Data) + 32*len(l.Topics)
			}
			if b.charge(n) {
				inner(l)
			}
		}
	}
	return &w
}
