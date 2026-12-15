package mempool

import (
	"context"
	"fmt"
	"runtime/debug"

	"cosmossdk.io/log/v2"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// insertCosmosTxRecovered inserts one Cosmos tx and turns a panic in the pool
// (for example signer extraction on a malformed signer info) into an error
// for that tx only. Before this, the queue's batch-wide recover failed every
// honest tx that shared the batch with the bad one (QOM-SEC-41). Node-local.
func insertCosmosTxRecovered(logger log.Logger, pool interface {
	Insert(context.Context, sdk.Tx) error
}, tx sdk.Tx,
) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Debug("panic inserting cosmos tx", "err", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic inserting cosmos tx: %v", r)
		}
	}()
	return pool.Insert(context.Background(), tx)
}
