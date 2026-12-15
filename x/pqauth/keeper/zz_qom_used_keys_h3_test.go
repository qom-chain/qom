package keeper_test

import (
	"context"
	"crypto/rand"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// indexedNopFees is nopFees plus the granter index the production feegrant
// adapter exposes (required from H3).
type indexedNopFees struct{ nopFees }

func (indexedNopFees) IterateGranteesByGranter(context.Context, sdk.AccAddress, func(sdk.AccAddress) (bool, error)) error {
	return nil
}
func (indexedNopFees) BackfillGranterIndex(context.Context) error { return nil }

func qomRotate(t *testing.T, ctx sdk.Context, k keeper.Keeper, addr sdk.AccAddress, secp []byte, oldPriv *mldsa87.PrivateKey, oldPub []byte, newPriv *mldsa87.PrivateKey, newPub []byte) error {
	t.Helper()
	payload, err := types.RotateSignBytes(addr, testChainID, secp, oldPub, newPub)
	require.NoError(t, err)
	oldSig, err := oldPriv.Sign(rand.Reader, payload, nil)
	require.NoError(t, err)
	newSig, err := newPriv.Sign(rand.Reader, payload, nil)
	require.NoError(t, err)
	_, err = k.RotateMLDSAKey(ctx, &types.MsgRotateMLDSAKey{Signer: addr.String(), NewPubKey: newPub, OldSignature: oldSig, NewSignature: newSig})
	return err
}

// 04: rotating back to a previously used key (k1 -> k2 -> k1) is refused
// from H3 and still allowed below H3 (consensus parity with v1.1.0).
func TestQOMRotateBackToUsedKeyBoundary(t *testing.T) {
	const h3 = 100
	defer types.SetHardeningV3ActivationHeightForTesting(h3)()
	for _, c := range []struct {
		height  int64
		refused bool
	}{{h3 - 1, false}, {h3, true}} {
		ethPriv, err := ethsecp256k1.GenerateKey()
		require.NoError(t, err)
		ethPub := ethPriv.PubKey()
		addr := sdk.AccAddress(ethPub.Address())
		ctx, k := setupKeeper(t, authtypes.NewBaseAccount(addr, ethPub, 1, 0))
		k.SetDelegationKeepers(nopAuthz{}, indexedNopFees{}, nil)
		ctx = ctx.WithBlockHeight(c.height)
		p1, k1 := newMLDSAKey(t)
		p2, k2 := newMLDSAKey(t)
		_, err = k.RegisterMLDSAKey(ctx, &types.MsgRegisterMLDSAKey{Signer: addr.String(), PubKey: k1, PopSignature: accountPop(t, p1, addr, ethPub.Bytes(), k1)})
		require.NoError(t, err)
		require.NoError(t, qomRotate(t, ctx, k, addr, ethPub.Bytes(), p1, k1, p2, k2))
		err = qomRotate(t, ctx, k, addr, ethPub.Bytes(), p2, k2, p1, k1)
		if c.refused {
			require.ErrorIs(t, err, types.ErrMLDSAKeyReused, "height %d", c.height)
			got, _ := k.GetMLDSAPubKey(ctx, addr)
			require.Equal(t, k2, got)
		} else {
			require.NoError(t, err, "height %d", c.height)
		}
	}
}
