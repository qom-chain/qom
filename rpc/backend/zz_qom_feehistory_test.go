package backend

import (
	"context"
	"errors"
	gomath "math"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/rpc"
)

// 47 and GHSA-gmmv-9r53-wg5g: input checks that run before any block is read.
func TestQOMFeeHistoryInputChecks(t *testing.T) {
	b := &Backend{}
	b.Cfg.JSONRPC.FeeHistoryCap = 100
	ctx := context.Background()
	for _, n := range []uint64{101, uint64(gomath.MaxInt64) + 1, uint64(gomath.MaxInt64) + 2, gomath.MaxUint64} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("blockCount %d panicked: %v", n, r)
				}
			}()
			_, err := b.FeeHistory(ctx, math.HexOrDecimal64(n), rpc.LatestBlockNumber, nil)
			if err == nil || !strings.Contains(err.Error(), "higher than 100") {
				t.Fatalf("blockCount %d: %v", n, err)
			}
		}()
	}
	many := make([]float64, maxFeeHistoryPercentiles+1)
	for i := range many {
		many[i] = float64(i) * 0.5
	}
	if _, err := b.FeeHistory(ctx, 1, rpc.LatestBlockNumber, many); !errors.Is(err, errInvalidPercentile) {
		t.Fatalf("101 percentiles: %v", err)
	}
	if _, err := b.FeeHistory(ctx, 1, rpc.LatestBlockNumber, []float64{50, 50}); !errors.Is(err, errInvalidPercentile) {
		t.Fatalf("non-increasing percentiles: %v", err)
	}
	if _, err := b.FeeHistory(ctx, 1, rpc.LatestBlockNumber, []float64{101}); !errors.Is(err, errInvalidPercentile) {
		t.Fatalf("out of range percentile: %v", err)
	}
}
