package common

import (
	"testing"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// GHSA-jm8v-28c7-5pf6: QueryContext isolates non-transaction precompile queries
// on a discarded CacheContext at H5+, preventing store mutations and events from
// leaking while charging exact gas on the parent GasMeter.
func TestQOMQueryContextH5Isolation(t *testing.T) {
	defer pqauthtypes.SetHardeningV5ActivationHeightForTesting(100)()

	key := storetypes.NewKVStoreKey("test")
	tkey := storetypes.NewTransientStoreKey("transient_test")
	baseCtx := testutil.DefaultContext(key, tkey)

	// Pre-H5 (height 99): live context returned directly
	preCtx := baseCtx.WithBlockHeader(cmtproto.Header{Height: 99}).
		WithGasMeter(storetypes.NewGasMeter(100_000))
	preQ := QueryContext(preCtx)
	preQ.KVStore(key).Set([]byte("k"), []byte("v-pre"))
	if got := string(preCtx.KVStore(key).Get([]byte("k"))); got != "v-pre" {
		t.Fatalf("pre-H5 QueryContext must preserve legacy live ctx, got %q", got)
	}

	// Post-H5 (height 100): discarded CacheContext isolates writes and events, shares GasMeter
	postCtx := baseCtx.WithBlockHeader(cmtproto.Header{Height: 100}).
		WithGasMeter(storetypes.NewGasMeter(100_000))
	postCtx.KVStore(key).Set([]byte("vote"), []byte("yes"))
	gasBefore := postCtx.GasMeter().GasConsumed()

	postQ := QueryContext(postCtx)
	postQ.KVStore(key).Delete([]byte("vote"))
	postQ.KVStore(key).Set([]byte("mutated"), []byte("bad"))
	postQ.EventManager().EmitEvent(sdk.NewEvent("should_not_leak"))

	// Parent store must still have the original vote and no mutated key
	if got := string(postCtx.KVStore(key).Get([]byte("vote"))); got != "yes" {
		t.Fatalf("post-H5 QueryContext leaked Delete to parent store: got %q", got)
	}
	if postCtx.KVStore(key).Has([]byte("mutated")) {
		t.Fatal("post-H5 QueryContext leaked Set to parent store")
	}
	if len(postCtx.EventManager().Events()) != 0 {
		t.Fatalf("post-H5 QueryContext leaked events: %v", postCtx.EventManager().Events())
	}
	// Parent GasMeter must have charged gas consumed on postQ
	if postCtx.GasMeter().GasConsumed() <= gasBefore {
		t.Fatalf("post-H5 QueryContext did not charge parent GasMeter: before=%d after=%d",
			gasBefore, postCtx.GasMeter().GasConsumed())
	}
}
