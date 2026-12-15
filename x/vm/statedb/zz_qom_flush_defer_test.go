package statedb_test

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/holiman/uint256"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/statedb"
	"github.com/cosmos/evm/x/vm/types/mocks"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// 43: the pre-precompile flush skips fresh empty objects from H3 (and in
// query contexts); below H3 in DeliverTx it rewrites them exactly as v1.1.0.
// The final Commit writes them in every case.
func TestQOMFlushDefersFreshEmptyBoundary(t *testing.T) {
	const h3 = 100
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(h3)()
	fresh := common.HexToAddress("0x000000000000000000000000000000000000f43a")
	funded := common.HexToAddress("0x000000000000000000000000000000000000f43b")
	for _, c := range []struct {
		h        int64
		deferred bool
	}{{h3 - 1, false}, {h3, true}} {
		keeper := mocks.NewEVMKeeper()
		ctx := testutil.DefaultContext(storetypes.NewKVStoreKey("qom43"), storetypes.NewTransientStoreKey("qom43t")).
			WithEventManager(sdk.NewEventManager()).WithBlockHeight(c.h)
		db := statedb.New(ctx, keeper, emptyTxConfig)
		if _, err := db.GetCacheContext(); err != nil {
			t.Fatal(err)
		}
		db.AddBalance(fresh, uint256.NewInt(0), tracing.BalanceChangeUnspecified)
		db.AddBalance(funded, uint256.NewInt(7), tracing.BalanceChangeUnspecified)
		if err := db.FlushBeforePrecompileCall(); err != nil {
			t.Fatal(err)
		}
		if keeper.GetAccount(ctx, funded) == nil {
			t.Fatalf("h=%d: a non-empty object must always be flushed", c.h)
		}
		if got := keeper.GetAccount(ctx, fresh) == nil; got != c.deferred {
			t.Fatalf("h=%d: fresh empty deferred=%v want %v", c.h, got, c.deferred)
		}
		if err := db.Commit(); err != nil {
			t.Fatal(err)
		}
		if keeper.GetAccount(ctx, fresh) == nil {
			t.Fatalf("h=%d: Commit must write the fresh object", c.h)
		}
	}
}
