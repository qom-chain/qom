package keeper_test

import (
	"crypto/rand"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

func TestQOMRotationReplayClosedAtH4(t *testing.T) {
	const h4 = 500
	defer types.SetHardeningV4ActivationHeightForTesting(h4)()

	ethPriv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	ethPub := ethPriv.PubKey()
	addr := sdk.AccAddress(ethPub.Address())
	ctx, k := setupKeeper(t, authtypes.NewBaseAccount(addr, ethPub, 1, 0))
	k.SetDelegationKeepers(nopAuthz{}, indexedNopFees{}, nil)

	p1, k1 := newMLDSAKey(t)
	p2, k2 := newMLDSAKey(t)
	p3, k3 := newMLDSAKey(t)

	below := ctx.WithBlockHeight(h4 - 1)
	_, err = k.RegisterMLDSAKey(below, &types.MsgRegisterMLDSAKey{Signer: addr.String(), PubKey: k1, PopSignature: accountPop(t, p1, addr, ethPub.Bytes(), k1)})
	require.NoError(t, err)

	// Below H4 the historical payload still rotates.
	require.NoError(t, qomRotate(t, below, k, addr, ethPub.Bytes(), p1, k1, p2, k2))

	at := ctx.WithBlockHeight(h4)
	epoch := k.GetAccountRotationEpoch(at, addr)
	require.Equal(t, uint64(0), epoch)
	payload, err := types.RotateSignBytesAtEpoch(addr, testChainID, ethPub.Bytes(), k2, k3, epoch)
	require.NoError(t, err)
	oldSig, err := p2.Sign(rand.Reader, payload, nil)
	require.NoError(t, err)
	newSig, err := p3.Sign(rand.Reader, payload, nil)
	require.NoError(t, err)
	_, err = k.RotateMLDSAKey(at, &types.MsgRotateMLDSAKey{Signer: addr.String(), NewPubKey: k3, OldSignature: oldSig, NewSignature: newSig})
	require.NoError(t, err)
	require.Equal(t, uint64(1), k.GetAccountRotationEpoch(at, addr))

	// Replaying the same epoch-0 signatures after the rotation must fail.
	_, err = k.RotateMLDSAKey(at, &types.MsgRotateMLDSAKey{Signer: addr.String(), NewPubKey: k3, OldSignature: oldSig, NewSignature: newSig})
	require.Error(t, err)

	// A pre-H4 payload must not verify at H4.
	legacy, err := types.RotateSignBytes(addr, testChainID, ethPub.Bytes(), k3, k1)
	require.NoError(t, err)
	legacyOld, err := p3.Sign(rand.Reader, legacy, nil)
	require.NoError(t, err)
	legacyNew, err := p1.Sign(rand.Reader, legacy, nil)
	require.NoError(t, err)
	_, err = k.RotateMLDSAKey(at, &types.MsgRotateMLDSAKey{Signer: addr.String(), NewPubKey: k1, OldSignature: legacyOld, NewSignature: legacyNew})
	require.Error(t, err)
}

func TestQOMRotationLegacyPayloadStillWorksBelowH4(t *testing.T) {
	const h4 = 500
	defer types.SetHardeningV4ActivationHeightForTesting(h4)()

	ethPriv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	ethPub := ethPriv.PubKey()
	addr := sdk.AccAddress(ethPub.Address())
	ctx, k := setupKeeper(t, authtypes.NewBaseAccount(addr, ethPub, 1, 0))
	k.SetDelegationKeepers(nopAuthz{}, indexedNopFees{}, nil)
	ctx = ctx.WithBlockHeight(h4 - 1)

	p1, k1 := newMLDSAKey(t)
	p2, k2 := newMLDSAKey(t)
	_, err = k.RegisterMLDSAKey(ctx, &types.MsgRegisterMLDSAKey{Signer: addr.String(), PubKey: k1, PopSignature: accountPop(t, p1, addr, ethPub.Bytes(), k1)})
	require.NoError(t, err)
	require.NoError(t, qomRotate(t, ctx, k, addr, ethPub.Bytes(), p1, k1, p2, k2))
	require.Equal(t, uint64(0), k.GetAccountRotationEpoch(ctx, addr), "epoch is not written below H4")
}
