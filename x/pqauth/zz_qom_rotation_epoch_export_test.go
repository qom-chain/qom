package pqauth

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

type exportAccounts struct{}

func (exportAccounts) GetAccount(context.Context, sdk.AccAddress) sdk.AccountI { return nil }

func TestQOMExportGenesisIncludesRotationEpochs(t *testing.T) {
	key := storetypes.NewKVStoreKey(types.StoreKey)
	tkey := storetypes.NewTransientStoreKey("transient_export")
	ctx := testutil.DefaultContext(key, tkey)
	k := keeper.NewKeeper(key, exportAccounts{})

	addr := sdk.AccAddress(bytes.Repeat([]byte{0x22}, 20))
	cons := sdk.ConsAddress(bytes.Repeat([]byte{0x33}, 20))
	k.SetAccountRotationEpoch(ctx, addr, 4)
	k.SetValidatorRotationEpoch(ctx, cons, 5)

	base, err := json.Marshal(ExportGenesis(ctx, k))
	require.NoError(t, err)
	require.NotContains(t, string(base), "account_rotation_epochs")

	merged, err := mergeRotationEpochsJSON(base, exportRotationEpochs(ctx, k))
	require.NoError(t, err)
	require.Contains(t, string(merged), "account_rotation_epochs")
	require.Contains(t, string(merged), "validator_rotation_epochs")

	key2 := storetypes.NewKVStoreKey(types.StoreKey)
	tkey2 := storetypes.NewTransientStoreKey("transient_export2")
	ctx2 := testutil.DefaultContext(key2, tkey2)
	k2 := keeper.NewKeeper(key2, exportAccounts{})
	require.NoError(t, ImportRotationEpochs(ctx2, k2, merged))
	require.Equal(t, uint64(4), k2.GetAccountRotationEpoch(ctx2, addr))
	require.Equal(t, uint64(5), k2.GetValidatorRotationEpoch(ctx2, cons))
}
