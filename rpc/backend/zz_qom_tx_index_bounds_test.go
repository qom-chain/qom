package backend

import (
	"context"
	gomath "math"
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"

	"cosmossdk.io/log/v2"

	cmtrpctypes "github.com/cometbft/cometbft/rpc/core/types"
	cmttypes "github.com/cometbft/cometbft/types"

	servertypes "github.com/cosmos/evm/server/types"
)

// tx0Indexer returns tx 0 for index 0 of any block and nil otherwise.
type tx0Indexer struct {
	servertypes.EVMTxIndexer
	asked []int32
}

func (f *tx0Indexer) GetByBlockAndIndex(_ int64, i int32) (*servertypes.TxResult, error) {
	f.asked = append(f.asked, i)
	if i == 0 {
		return &servertypes.TxResult{TxIndex: 0, EthTxIndex: 0}, nil
	}
	return nil, nil
}

// 50: an index of 2^32 (or anything above MaxInt32) must never resolve to tx 0.
func TestQOMGetTxByTxIndexNoInt32Truncation(t *testing.T) {
	idx := &tx0Indexer{}
	b := &Backend{Indexer: idx, Logger: log.NewNopLogger()}
	ctx := context.Background()
	if res, err := b.GetTxByTxIndex(ctx, 1, 0); err != nil || res == nil {
		t.Fatalf("index 0 must still resolve: %v %v", res, err)
	}
	for _, i := range []uint64{gomath.MaxInt32 + 1, 1 << 32, 1<<32 + 5, 1 << 63, gomath.MaxUint64} {
		res, err := b.GetTxByTxIndex(ctx, 1, uint(i))
		if res != nil || err == nil {
			t.Fatalf("index %d returned %+v, %v (must be not found)", i, res, err)
		}
	}
	if len(idx.asked) != 1 || idx.asked[0] != 0 {
		t.Fatalf("out-of-range indexes must not reach the indexer: %v", idx.asked)
	}
}

// 50: eth_getTransactionByBlock{Number,Hash}AndIndex with idx >= 2^63 (or
// above MaxInt32) returns null without touching the block or panicking.
func TestQOMGetTransactionByBlockAndIndexBounds(t *testing.T) {
	b := &Backend{Logger: log.NewNopLogger()} // nil RPC client: any lookup would panic
	blk := &cmtrpctypes.ResultBlock{Block: &cmttypes.Block{Header: cmttypes.Header{Height: 1}}}
	for _, i := range []uint64{gomath.MaxInt32 + 1, 1 << 32, 1 << 63, 1<<63 + 1, gomath.MaxUint64} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("index %d panicked: %v", i, r)
				}
			}()
			res, err := b.GetTransactionByBlockAndIndex(context.Background(), blk, hexutil.Uint(i))
			if res != nil || err != nil {
				t.Fatalf("index %d: %v %v (want null)", i, res, err)
			}
		}()
	}
}
