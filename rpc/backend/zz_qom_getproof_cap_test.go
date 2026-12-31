package backend

import (
	"context"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"

	"cosmossdk.io/log/v2"

	rpctypes "github.com/cosmos/evm/rpc/types"
)

// GHSA-wprr-wxv3-pj87: eth_getProof must reject > maxProofStorageKeys before
// allocating storage proof slices or touching the backend RPC client.
func TestQOMGetProofStorageKeysCap(t *testing.T) {
	b := &Backend{Logger: log.NewNopLogger()} // nil ClientCtx: reaching backend panics
	addr := common.HexToAddress("0x000000000000000000000000000000000000dead")
	bn := rpctypes.BlockNumberOrHash{}

	tooMany := make([]string, maxProofStorageKeys+1)
	res, err := b.GetProof(context.Background(), addr, tooMany, bn)
	if res != nil || err == nil {
		t.Fatalf("expected error for %d storage keys, got res=%v err=%v", len(tooMany), res, err)
	}
	if !strings.Contains(err.Error(), "too many storage keys") {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify exactly maxProofStorageKeys passes the cap check (and then hits nil ClientCtx).
	atLimit := make([]string, maxProofStorageKeys)
	passedCap := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				passedCap = true
			}
		}()
		_, err = b.GetProof(context.Background(), addr, atLimit, bn)
		if err == nil || !strings.Contains(err.Error(), "too many storage keys") {
			passedCap = true
		}
	}()
	if !passedCap {
		t.Fatalf("exactly %d storage keys should not be rejected by the cap", maxProofStorageKeys)
	}
}
