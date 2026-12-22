package statedb

import (
	"testing"

	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/types"
)

// stackSnapshotter pops every layer at or above the reverted index, matching
// snapshotkv.Store.
type stackSnapshotter struct {
	depth int
}

func (s *stackSnapshotter) Snapshot() int {
	id := s.depth
	s.depth++
	return id
}

func (s *stackSnapshotter) RevertToSnapshot(snapshot int) {
	s.depth = snapshot
}

func TestQOMRejectedPrecompileSnapshotCanRevert(t *testing.T) {
	defer pqauthtypes.SetHardeningV4ActivationHeightForTesting(10)()
	defer pqauthtypes.SetUpstreamFixesActivationHeightForTesting(1)()
	defer pqauthtypes.SetQcm4FixActivationHeightForTesting(1)()

	snap := &stackSnapshotter{}
	db, _ := newCounterTestDB(10)
	db.snapshotter = snap
	for i := 0; i < int(types.MaxPrecompileCalls); i++ {
		require.NoError(t, db.AddPrecompileFn(snap.Snapshot()))
	}
	before := snap.depth
	for i := 0; i < 8; i++ {
		rejected := snap.Snapshot()
		require.Error(t, db.AddPrecompileFn(rejected))
		db.RevertMultiStore(rejected)
	}
	require.Equal(t, before, snap.depth)
}
