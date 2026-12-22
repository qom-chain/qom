package cli

import (
	"context"

	"github.com/cosmos/evm/x/pqauth/types"

	"github.com/cosmos/cosmos-sdk/client"
)

// cliRotationEpoch is set by --rotation-epoch on rotate commands. From H4 the
// signed payload binds this epoch. The default 0 is correct until the first
// H4 rotation.
var cliRotationEpoch uint64

func rotationEpochIfH4(clientCtx client.Context, _ []byte) (int64, uint64, error) {
	if clientCtx.Client == nil {
		return 0, cliRotationEpoch, nil
	}
	status, err := clientCtx.Client.Status(context.Background())
	if err != nil {
		return 0, 0, err
	}
	height := status.SyncInfo.LatestBlockHeight + 1
	if !types.HardeningV4Active(height) {
		return height, 0, nil
	}
	return height, cliRotationEpoch, nil
}
