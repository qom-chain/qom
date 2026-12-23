package pqauth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/x/pqauth"
	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func TestQOMRotationEpochGenesisRoundTripAndQuery(t *testing.T) {
	ethPriv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	addr := sdk.AccAddress(ethPriv.PubKey().Address())
	cons := sdk.ConsAddress(bytes.Repeat([]byte{0x11}, 20))

	key := storetypes.NewKVStoreKey(types.StoreKey)
	tkey := storetypes.NewTransientStoreKey("transient_epoch")
	ctx := testutil.DefaultContext(key, tkey)
	k := keeper.NewKeeper(key, epochAccountKeeper{})

	k.SetAccountRotationEpoch(ctx, addr, 3)
	k.SetValidatorRotationEpoch(ctx, cons, 2)

	raw, err := json.Marshal(map[string]any{
		"account_rotation_epochs":   []map[string]any{{"account": addr.String(), "epoch": 3}},
		"validator_rotation_epochs": []map[string]any{{"consensus_address": []byte(cons), "epoch": 2}},
	})
	require.NoError(t, err)

	key2 := storetypes.NewKVStoreKey(types.StoreKey)
	tkey2 := storetypes.NewTransientStoreKey("transient_epoch2")
	ctx2 := testutil.DefaultContext(key2, tkey2)
	k2 := keeper.NewKeeper(key2, epochAccountKeeper{})
	require.NoError(t, k2.InitGenesis(ctx2, *types.DefaultGenesisState()))
	require.Equal(t, uint64(0), k2.GetAccountRotationEpoch(ctx2, addr))
	require.NoError(t, pqauth.ImportRotationEpochs(ctx2, k2, raw))
	require.Equal(t, uint64(3), k2.GetAccountRotationEpoch(ctx2, addr))
	require.Equal(t, uint64(2), k2.GetValidatorRotationEpoch(ctx2, cons))

	// A genesis document that omits the epoch fields imports cleanly.
	require.NoError(t, pqauth.ImportRotationEpochs(ctx2, k2, []byte(`{"keys":[],"windows":[],"params":{}}`)))

	res, err := k2.RotationEpoch(ctx2, &types.QueryRotationEpochRequest{Account: addr.String()})
	require.NoError(t, err)
	require.Equal(t, uint64(3), res.Epoch)
	vres, err := k2.ValidatorRotationEpoch(ctx2, &types.QueryValidatorRotationEpochRequest{ConsensusAddress: cons})
	require.NoError(t, err)
	require.Equal(t, uint64(2), vres.Epoch)
}

type epochAccountKeeper struct{}

func (epochAccountKeeper) GetAccount(_ context.Context, _ sdk.AccAddress) sdk.AccountI {
	return nil
}
