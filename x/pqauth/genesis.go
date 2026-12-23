package pqauth

import (
	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// InitGenesis stores the genesis account → ML-DSA public key bindings.
// Auth genesis must already have created the accounts.
func InitGenesis(ctx sdk.Context, k keeper.Keeper, gs types.GenesisState) {
	if err := k.InitGenesis(ctx, gs); err != nil {
		panic(errorsmod.Wrap(err, "could not init pqauth genesis"))
	}
}

// ExportGenesis returns the registered bindings in iteration order.
func ExportGenesis(ctx sdk.Context, k keeper.Keeper) *types.GenesisState {
	gs := types.DefaultGenesisState()
	gs.Params = k.GetParams(ctx)
	k.IterateMLDSAPubKeys(ctx, func(addr sdk.AccAddress, pubKey []byte) bool {
		copied := make([]byte, len(pubKey))
		copy(copied, pubKey)
		gs.Keys = append(gs.Keys, types.MLDSAKey{
			Account: addr.String(),
			PubKey:  copied,
		})
		return false
	})
	k.IterateEVMWindows(ctx, func(addr sdk.AccAddress, expiry int64) bool {
		// Capped windows are not exported: the genesis schema has no caps
		// field, and exporting the expiry alone would re-import the window
		// UNCAPPED. Leaving it out imports the account with a closed window
		// (fail closed); the owner reopens with the ML-DSA key.
		if k.IsEVMWindowCapped(ctx, addr) {
			return false
		}
		gs.Windows = append(gs.Windows, types.EVMWindow{
			Account:      addr.String(),
			ExpiryHeight: expiry,
		})
		return false
	})
	k.IterateValidatorMLDSAPubKeys(ctx, func(consAddr sdk.ConsAddress, pubKey []byte) bool {
		copied := make([]byte, len(pubKey))
		copy(copied, pubKey)
		address := make([]byte, len(consAddr))
		copy(address, consAddr)
		gs.ValidatorKeys = append(gs.ValidatorKeys, types.ValidatorMLDSAKey{
			ConsensusAddress: address,
			PubKey:           copied,
		})
		return false
	})
	k.IterateAccountRotationEpochs(ctx, func(addr sdk.AccAddress, epoch uint64) bool {
		if epoch > 0 {
			gs.AccountRotationEpochs = append(gs.AccountRotationEpochs, types.AccountRotationEpoch{
				Account: addr.String(),
				Epoch:   epoch,
			})
		}
		return false
	})
	k.IterateValidatorRotationEpochs(ctx, func(consAddr sdk.ConsAddress, epoch uint64) bool {
		if epoch > 0 {
			address := make([]byte, len(consAddr))
			copy(address, consAddr)
			gs.ValidatorRotationEpochs = append(gs.ValidatorRotationEpochs, types.ValidatorRotationEpoch{
				ConsensusAddress: address,
				Epoch:            epoch,
			})
		}
		return false
	})
	return gs
}
