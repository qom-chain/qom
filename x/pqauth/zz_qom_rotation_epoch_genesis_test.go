package pqauth_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/x/pqauth"
	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

type rotationEpochAccounts struct{}

func (rotationEpochAccounts) GetAccount(context.Context, sdk.AccAddress) sdk.AccountI {
	return nil
}

func TestQOMRotationEpochProtoCodecGenesisRoundTrip(t *testing.T) {
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())

	ethPriv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	addr := sdk.AccAddress(ethPriv.PubKey().Address())
	cons := sdk.ConsAddress(bytes.Repeat([]byte{0x11}, 20))

	srcKey := storetypes.NewKVStoreKey(types.StoreKey)
	srcTKey := storetypes.NewTransientStoreKey("transient_epoch_src")
	srcCtx := testutil.DefaultContext(srcKey, srcTKey)
	src := keeper.NewKeeper(srcKey, rotationEpochAccounts{})
	src.SetAccountRotationEpoch(srcCtx, addr, 3)
	src.SetValidatorRotationEpoch(srcCtx, cons, 2)

	exported := pqauth.NewAppModule(src).ExportGenesis(srcCtx, cdc)
	require.Contains(t, string(exported), "account_rotation_epochs")
	require.Contains(t, string(exported), "validator_rotation_epochs")
	require.NoError(t, pqauth.AppModuleBasic{}.ValidateGenesis(cdc, nil, exported))

	dstKey := storetypes.NewKVStoreKey(types.StoreKey)
	dstTKey := storetypes.NewTransientStoreKey("transient_epoch_dst")
	dstCtx := testutil.DefaultContext(dstKey, dstTKey)
	dst := keeper.NewKeeper(dstKey, rotationEpochAccounts{})
	pqauth.NewAppModule(dst).InitGenesis(dstCtx, cdc, exported)
	require.Equal(t, uint64(3), dst.GetAccountRotationEpoch(dstCtx, addr))
	require.Equal(t, uint64(2), dst.GetValidatorRotationEpoch(dstCtx, cons))

	res, err := dst.RotationEpoch(dstCtx, &types.QueryRotationEpochRequest{Account: addr.String()})
	require.NoError(t, err)
	require.Equal(t, uint64(3), res.Epoch)
	vres, err := dst.ValidatorRotationEpoch(dstCtx, &types.QueryValidatorRotationEpochRequest{ConsensusAddress: cons})
	require.NoError(t, err)
	require.Equal(t, uint64(2), vres.Epoch)

	legacy := []byte(`{"keys":[],"windows":[],"params":{"evm_window_duration":100},"validator_keys":[]}`)
	require.NoError(t, pqauth.AppModuleBasic{}.ValidateGenesis(cdc, nil, legacy))
	legacyKey := storetypes.NewKVStoreKey(types.StoreKey)
	legacyTKey := storetypes.NewTransientStoreKey("transient_epoch_legacy")
	legacyCtx := testutil.DefaultContext(legacyKey, legacyTKey)
	legacyKeeper := keeper.NewKeeper(legacyKey, rotationEpochAccounts{})
	pqauth.NewAppModule(legacyKeeper).InitGenesis(legacyCtx, cdc, legacy)
	require.Equal(t, uint64(0), legacyKeeper.GetAccountRotationEpoch(legacyCtx, addr))
	require.Equal(t, uint64(0), legacyKeeper.GetValidatorRotationEpoch(legacyCtx, cons))
}
