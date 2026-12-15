package keeper

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	rpctypes "github.com/cosmos/evm/rpc/types"
	"github.com/cosmos/evm/x/vm/types"
)

// QOM hardening v3: limits on the EVM query service (EthCall, EstimateGas,
// TraceTx, TraceBlock, TraceCall). The service is reachable through the public
// CometBFT abci_query endpoint, where every request field is caller supplied,
// so the keeper enforces its own ceilings instead of trusting the JSON-RPC
// backend to have set them. All of these are node-local: queries never run in
// DeliverTx, so they cannot change consensus.
const (
	// QueryGasCeiling bounds the execution budget of one query call. It equals
	// the QOM consensus block gas limit (max_gas 100M): no on-chain tx can use
	// more, so no legitimate call or trace needs more. A gas cap of 0 (which
	// upstream turns into MaxUint64/2) is clamped to this value too.
	QueryGasCeiling = uint64(100_000_000)

	// MaxTraceTimeout bounds the caller-supplied trace timeout.
	MaxTraceTimeout = 30 * time.Second

	// MaxTracerConfigBytes bounds TraceConfig.TracerJsonConfig.
	MaxTracerConfigBytes = 8 * 1024

	// MaxTraceBlockTxs bounds TraceBlock's tx list: a 100M-gas block holds at
	// most 100M/21000 = 4762 transactions.
	MaxTraceBlockTxs = 5_000

	// State override bounds.
	MaxOverrideBytes = 2 * 1024 * 1024
	// QOM-SEC-C: Sei-style caps on eth_call / eth_estimateGas state
	// overrides (node-local; overrides exist only in queries).
	MaxOverrideAccounts = 100
	MaxOverrideSlots    = 1_000
	// MaxEstimateGasDuration bounds one RPC eth_estimateGas (all binary
	// search iterations). Internal estimates (DeliverTx callers) are not
	// affected: the limit is attached only on the RPC entry point.
	MaxEstimateGasDuration = 15 * time.Second
)

// allowedTracers lists the tracer names the query service will construct:
// geth's built-in native tracers, except muxTracer (whose config nests
// tracers recursively: quadratic construction, QOM-SEC-c6d9),
// keccak256PreimageTracer (no Stop, captures faulted KECCAK256 preimages up to
// 1 MiB each: QOM-SEC-34) and erc7562Tracer (uncapped stackTopItemsSize and
// ignoredOpcodes parsing, same preimage capture: QOM-SEC-755e/34/37; it is
// only used by ERC-4337 bundlers). Any other name is
// treated by geth's directory as JavaScript source and evaluated, so it is
// refused. An empty name selects the struct logger and is always allowed.
var allowedTracers = map[string]struct{}{
	"callTracer":     {},
	"flatCallTracer": {},
	"prestateTracer": {},
	"4byteTracer":    {},
	"noopTracer":     {},
}

// clampQueryGasCap returns the gas cap the keeper uses for a query.
func clampQueryGasCap(gasCap uint64) uint64 {
	if gasCap == 0 || gasCap > QueryGasCeiling {
		return QueryGasCeiling
	}
	return gasCap
}

// checkTraceConfig validates a caller-supplied trace config before any
// tracer is built.
func checkTraceConfig(cfg *types.TraceConfig) error {
	if cfg == nil {
		return nil
	}
	if cfg.Tracer != "" {
		if _, ok := allowedTracers[strings.TrimSpace(cfg.Tracer)]; !ok || strings.TrimSpace(cfg.Tracer) != cfg.Tracer {
			return status.Errorf(codes.InvalidArgument, "tracer %q is not allowed (native tracers only; JavaScript and muxTracer are disabled)", truncateForError(cfg.Tracer))
		}
	}
	if len(cfg.TracerJsonConfig) > MaxTracerConfigBytes {
		return status.Errorf(codes.InvalidArgument, "tracer config too large: %d bytes, limit %d", len(cfg.TracerJsonConfig), MaxTracerConfigBytes)
	}
	if cfg.Timeout != "" {
		d, err := time.ParseDuration(cfg.Timeout)
		if err != nil {
			return status.Errorf(codes.InvalidArgument, "timeout value: %s", err.Error())
		}
		if d > MaxTraceTimeout {
			return status.Errorf(codes.InvalidArgument, "trace timeout %s exceeds limit %s", d, MaxTraceTimeout)
		}
	}
	return nil
}

// checkStateOverrides bounds a decoded state override set.
func checkStateOverrides(raw []byte, o *rpctypes.StateOverride) error {
	if len(raw) > MaxOverrideBytes {
		return status.Errorf(codes.InvalidArgument, "state overrides too large: %d bytes, limit %d", len(raw), MaxOverrideBytes)
	}
	if o == nil {
		return nil
	}
	if len(*o) > MaxOverrideAccounts {
		return status.Errorf(codes.InvalidArgument, "too many state override accounts: %d, limit %d", len(*o), MaxOverrideAccounts)
	}
	slots := 0
	for _, acc := range *o {
		if acc.State != nil {
			slots += len(*acc.State)
		}
		if acc.StateDiff != nil {
			slots += len(*acc.StateDiff)
		}
		if slots > MaxOverrideSlots {
			return status.Errorf(codes.InvalidArgument, "too many state override slots, limit %d", MaxOverrideSlots)
		}
	}
	return nil
}

func truncateForError(s string) string {
	if len(s) > 64 {
		return fmt.Sprintf("%s... (%d bytes)", s[:64], len(s))
	}
	return s
}
