package common

import (
	"testing"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/store/snapshotmulti"
)

// GHSA-jm8v-28c7-5pf6: QueryContext isolates non-transaction precompile queries
// at H5+ on BOTH standard Cosmos multistores and StateDB's *snapshotmulti.Store,
// preventing store mutations and events from leaking while charging exact gas on
// the parent GasMeter.
func TestQOMQueryContextH5Isolation(t *testing.T) {
	defer pqauthtypes.SetHardeningV5ActivationHeightForTesting(100)()

	key := storetypes.NewKVStoreKey("test")
	tkey := storetypes.NewTransientStoreKey("transient_test")
	baseCtx := testutil.DefaultContext(key, tkey)

	// 1. Pre-H5 (height 99): live context returned directly
	preCtx := baseCtx.WithBlockHeader(cmtproto.Header{Height: 99}).
		WithGasMeter(storetypes.NewGasMeter(100_000))
	preQ, preCleanup := QueryContext(preCtx)
	preQ.KVStore(key).Set([]byte("k"), []byte("v-pre"))
	preCleanup()
	if got := string(preCtx.KVStore(key).Get([]byte("k"))); got != "v-pre" {
		t.Fatalf("pre-H5 QueryContext must preserve legacy live ctx, got %q", got)
	}

	// 2. Post-H5 (height 100) on standard MultiStore: discarded CacheContext isolates writes & events
	postCtx := baseCtx.WithBlockHeader(cmtproto.Header{Height: 100}).
		WithGasMeter(storetypes.NewGasMeter(100_000))
	postCtx.KVStore(key).Set([]byte("vote"), []byte("yes"))
	gasBefore := postCtx.GasMeter().GasConsumed()

	func() {
		postQ, cleanup := QueryContext(postCtx)
		defer cleanup()
		postQ.KVStore(key).Delete([]byte("vote"))
		postQ.KVStore(key).Set([]byte("mutated"), []byte("bad"))
		postQ.EventManager().EmitEvent(sdk.NewEvent("should_not_leak"))
	}()

	if got := string(postCtx.KVStore(key).Get([]byte("vote"))); got != "yes" {
		t.Fatalf("post-H5 QueryContext leaked Delete to parent store: got %q", got)
	}
	if postCtx.KVStore(key).Has([]byte("mutated")) {
		t.Fatal("post-H5 QueryContext leaked Set to parent store")
	}
	if len(postCtx.EventManager().Events()) != 0 {
		t.Fatalf("post-H5 QueryContext leaked events: %v", postCtx.EventManager().Events())
	}
	if postCtx.GasMeter().GasConsumed() <= gasBefore {
		t.Fatalf("post-H5 QueryContext did not charge parent GasMeter: before=%d after=%d",
			gasBefore, postCtx.GasMeter().GasConsumed())
	}

	// 3. Post-H5 (height 100) on StateDB's *snapshotmulti.Store (live EVM tx path):
	// CacheMultiStore() returns the store in-place, so QueryContext MUST push a
	// snapshot and revert it in cleanup (even across panics) so Commit/Write does
	// not persist query-induced mutations.
	cms := baseCtx.MultiStore().CacheMultiStore()
	snapStore := snapshotmulti.NewStore(cms, map[string]storetypes.StoreKey{
		key.Name(): key,
	})
	snapCtx := baseCtx.WithMultiStore(snapStore).
		WithBlockHeader(cmtproto.Header{Height: 100}).
		WithGasMeter(storetypes.NewGasMeter(100_000)).
		WithEventManager(sdk.NewEventManager())
	snapCtx.KVStore(key).Set([]byte("live_vote"), []byte("yes"))
	versionBefore := snapStore.LatestVersion()
	snapGasBefore := snapCtx.GasMeter().GasConsumed()

	func() {
		qCtx, cleanup := QueryContext(snapCtx)
		defer cleanup()
		qCtx.KVStore(key).Delete([]byte("live_vote"))
		qCtx.KVStore(key).Set([]byte("period"), []byte("mutated"))
		qCtx.EventManager().EmitEvent(sdk.NewEvent("should_not_leak_snap"))
	}()

	if snapStore.LatestVersion() != versionBefore {
		t.Fatalf("snapshotmulti.Store version leaked: before=%d after=%d", versionBefore, snapStore.LatestVersion())
	}
	if got := string(snapCtx.KVStore(key).Get([]byte("live_vote"))); got != "yes" {
		t.Fatalf("post-H5 snapshotmulti QueryContext leaked Delete: got %q", got)
	}
	if snapCtx.KVStore(key).Has([]byte("period")) {
		t.Fatal("post-H5 snapshotmulti QueryContext leaked Set")
	}
	if len(snapCtx.EventManager().Events()) != 0 {
		t.Fatalf("post-H5 snapshotmulti QueryContext leaked events: %v", snapCtx.EventManager().Events())
	}
	if snapCtx.GasMeter().GasConsumed() <= snapGasBefore {
		t.Fatalf("post-H5 snapshotmulti QueryContext did not charge parent GasMeter: before=%d after=%d",
			snapGasBefore, snapCtx.GasMeter().GasConsumed())
	}

	// Panic safety: defer cleanup() must revert snapshot even when query panics (e.g. OutOfGas)
	func() {
		defer func() { _ = recover() }()
		qCtx, cleanup := QueryContext(snapCtx)
		defer cleanup()
		qCtx.KVStore(key).Delete([]byte("live_vote"))
		panic("simulated out-of-gas")
	}()
	snapStore.Write()
	cms.Write()
	if got := string(baseCtx.KVStore(key).Get([]byte("live_vote"))); got != "yes" {
		t.Fatalf("post-H5 snapshotmulti QueryContext leaked Delete across panic + Write: got %q", got)
	}
}
