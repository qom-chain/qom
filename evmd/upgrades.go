package evmd

import (
	"context"
	"slices"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"

	evmtypes "github.com/cosmos/evm/x/vm/types"
)

// UpgradeName defines the on-chain upgrade name for the sample EVMD upgrade
// from v0.6.0 to v0.7.0.
//
// NOTE: This upgrade defines a reference implementation of what an upgrade
// could look like when an application is migrating from EVMD version
// v0.6.x to v0.7.0.
const UpgradeName = "v0.6.0-to-v0.7.0"

// QuantumVaultUpgradeName is the on-chain software-upgrade plan name that
// activates the pqauth EVM precompile at 0x0402. It is added to
// evm params ActiveStaticPrecompiles (sorted) and does not add a store.
const QuantumVaultUpgradeName = "v1.1.0-quantum-vault"

func (app EVMD) RegisterUpgradeHandlers() {
	app.UpgradeKeeper.SetUpgradeHandler(
		UpgradeName,
		func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
			sdkCtx := sdk.UnwrapSDKContext(ctx)
			sdkCtx.Logger().Debug("this is a debug level message to test that verbose logging mode has properly been enabled during a chain upgrade")
			return app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
		},
	)

	app.UpgradeKeeper.SetUpgradeHandler(
		QuantumVaultUpgradeName,
		func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
			sdkCtx := sdk.UnwrapSDKContext(ctx)
			params := app.EVMKeeper.GetParams(sdkCtx)
			addr := evmtypes.PQAuthPrecompileAddress
			found := false
			for _, existing := range params.ActiveStaticPrecompiles {
				if existing == addr {
					found = true
					break
				}
			}
			if !found {
				params.ActiveStaticPrecompiles = append(params.ActiveStaticPrecompiles, addr)
				slices.Sort(params.ActiveStaticPrecompiles)
				if err := app.EVMKeeper.SetParams(sdkCtx, params); err != nil {
					return nil, err
				}
				sdkCtx.Logger().Info("activated pqauth precompile", "address", addr, "upgrade", QuantumVaultUpgradeName)
			}
			return app.ModuleManager.RunMigrations(ctx, app.Configurator(), fromVM)
		},
	)

	upgradeInfo, err := app.UpgradeKeeper.ReadUpgradeInfoFromDisk()
	if err != nil {
		panic(err)
	}

	if upgradeInfo.Name == UpgradeName && !app.UpgradeKeeper.IsSkipHeight(upgradeInfo.Height) {
		storeUpgrades := storetypes.StoreUpgrades{
			Added: []string{},
		}
		// configure store loader that checks if version == upgradeHeight and applies store upgrades
		app.SetStoreLoader(upgradetypes.UpgradeStoreLoader(upgradeInfo.Height, &storeUpgrades))
	}
}
