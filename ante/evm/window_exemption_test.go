package evm_test

import (
	"bytes"
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/ante/evm"
	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/x/pqauth/keeper"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// activeCode is memCode plus EVM params, so the decorator can see whether
// 0x0402 is an active static precompile.
type activeCode struct {
	memCode
	active bool
}

func (c activeCode) GetParams(_ sdk.Context) evmtypes.Params {
	p := evmtypes.DefaultParams()
	p.ActiveStaticPrecompiles = nil
	if c.active {
		p.ActiveStaticPrecompiles = []string{evmtypes.PQAuthPrecompileAddress}
	}
	return p
}

func ensureEthChainConfig(t *testing.T) uint64 {
	t.Helper()
	if evmtypes.GetChainConfig() == nil {
		require.NoError(t, evmtypes.SetChainConfig(evmtypes.DefaultChainConfig(33303)))
	}
	return evmtypes.GetEthChainConfig().ChainID.Uint64()
}

func signMLDSA87(t *testing.T, priv *mldsa87.PrivateKey, msg []byte) []byte {
	t.Helper()
	sig := make([]byte, mldsa87.SignatureSize)
	require.NoError(t, mldsa87.SignTo(priv, msg, nil, false, sig))
	return sig
}

func TestClosedWindowExemptionForPQAuthPrecompile(t *testing.T) {
	evmChainID := ensureEthChainConfig(t)
	user := sdk.AccAddress(bytes.Repeat([]byte{0x11}, 20))
	pub, priv, err := mldsa87.GenerateKey(nil)
	require.NoError(t, err)
	pubBz, err := pub.MarshalBinary()
	require.NoError(t, err)
	secpKey, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	acc := authtypes.NewBaseAccountWithAddress(user)
	require.NoError(t, acc.SetPubKey(secpKey.PubKey()))

	ak := windowAccountKeeper{accs: map[string]sdk.AccountI{user.String(): acc}}
	storeKey := storetypes.NewKVStoreKey(pqauthtypes.StoreKey)
	ctx := testutil.DefaultContext(storeKey, storetypes.NewTransientStoreKey("transient-exemption")).WithBlockHeight(50).WithChainID("qom_33303-1")
	pq := keeper.NewKeeper(storeKey, ak)
	require.NoError(t, pq.SetMLDSAPubKey(ctx, user, pubBz))
	// Window closed (no expiry / expiry in the past).
	require.NoError(t, pq.SetEVMWindowExpiry(ctx, user, ctx.BlockHeight()))
	dec := evm.NewEVMWindowDecorator(ak, pq, activeCode{active: true})
	inactive := evm.NewEVMWindowDecorator(ak, pq, activeCode{active: false})
	legacy := evm.NewEVMWindowDecorator(ak, pq, memCode{}) // no GetParams: fail closed

	openPayload, err := pqauthtypes.OpenEVMWindowSignBytes(user, ctx.ChainID(), 0, evmChainID, common.HexToAddress(evmtypes.PQAuthPrecompileAddress).Bytes())
	require.NoError(t, err)
	openData := exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, signMLDSA87(t, priv, openPayload))
	require.Equal(t, evmtypes.PQAuthOpenEVMWindowCalldataLen, len(openData))
	garbageOpen := exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, make([]byte, pqauthtypes.MLDSA87SignatureSize))

	newPub, newPriv, err := mldsa87.GenerateKey(nil)
	require.NoError(t, err)
	newPubBz, err := newPub.MarshalBinary()
	require.NoError(t, err)
	rotPayload, err := pqauthtypes.RotateSignBytes(user, ctx.ChainID(), secpKey.PubKey().Bytes(), pubBz, newPubBz)
	require.NoError(t, err)
	rotateData := exactBytesCalldata(evmtypes.PQAuthRotateSelector, newPubBz, signMLDSA87(t, priv, rotPayload), signMLDSA87(t, newPriv, rotPayload))
	require.Equal(t, evmtypes.PQAuthRotateCalldataLen, len(rotateData))
	garbageRotate := exactBytesCalldata(
		evmtypes.PQAuthRotateSelector,
		make([]byte, pqauthtypes.MLDSA87PubKeySize),
		make([]byte, pqauthtypes.MLDSA87SignatureSize),
		make([]byte, pqauthtypes.MLDSA87SignatureSize),
	)
	registerData := exactBytesCalldata(
		evmtypes.PQAuthRegisterSelector,
		make([]byte, pqauthtypes.MLDSA87PubKeySize),
		make([]byte, pqauthtypes.MLDSA87SignatureSize),
	)
	run := func(d evm.EVMWindowDecorator, to string, data []byte, value int64) (bool, error) {
		return runWindow(d, ctx, msgsTx{msgs: []sdk.Msg{ethCallData(user, to, data, value)}})
	}

	// Valid ML-DSA-authorised openEVMWindow and rotate at 0x0402 are exempt.
	called, err := run(dec, evmtypes.PQAuthPrecompileAddress, openData, 0)
	require.NoError(t, err)
	require.True(t, called)
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, rotateData, 0)
	require.NoError(t, err)
	require.True(t, called)

	// Secp256k1-only (garbage ML-DSA) exempt calls are rejected in
	// ante, so they cannot be included and cannot burn fees or nonces.
	for name, d := range map[string][]byte{"garbage open": garbageOpen, "garbage rotate": garbageRotate} {
		called, err = run(dec, evmtypes.PQAuthPrecompileAddress, d, 0)
		require.ErrorIs(t, err, sdkerrors.ErrUnauthorized, name)
		require.False(t, called, name)
	}
	// A signature for a different nonce is rejected (tx nonce is 0 here).
	otherNonce, err := pqauthtypes.OpenEVMWindowSignBytes(user, ctx.ChainID(), 5, evmChainID, common.HexToAddress(evmtypes.PQAuthPrecompileAddress).Bytes())
	require.NoError(t, err)
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, signMLDSA87(t, priv, otherNonce)), 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// Exemption only while 0x0402 is active (and fails closed).
	for _, d := range []evm.EVMWindowDecorator{inactive, legacy} {
		called, err = run(d, evmtypes.PQAuthPrecompileAddress, openData, 0)
		require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
		require.False(t, called)
	}

	// Non-canonical (non-zero padding) valid calldata is not exempt.
	padBad := append([]byte{}, openData...)
	padBad[len(padBad)-1] = 0xff
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, padBad, 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// register is not exempt (account is already registered; window still closed).
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, registerData, 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// Non-zero value is not exempt.
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, openData, 1)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// Wrong destination is not exempt.
	called, err = run(dec, evmtypes.BankPrecompileAddress, openData, 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// Truncated or padded calldata is not exempt.
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, openData[:len(openData)-1], 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)
	called, err = run(dec, evmtypes.PQAuthPrecompileAddress, append(append([]byte{}, openData...), 0x00), 0)
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// A regular transfer is still blocked while the window is closed.
	called, err = runWindow(dec, ctx, msgsTx{msgs: []sdk.Msg{ethCall(user, "0x000000000000000000000000000000000000dEaD")}})
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.False(t, called)

	// Unregistered accounts are unaffected by any of this.
	other := sdk.AccAddress(bytes.Repeat([]byte{0x22}, 20))
	called, err = runWindow(dec, ctx, msgsTx{msgs: []sdk.Msg{ethCallData(other, evmtypes.PQAuthPrecompileAddress, garbageOpen, 0)}})
	require.NoError(t, err)
	require.True(t, called)
}

func ethCallData(from sdk.AccAddress, to string, data []byte, value int64) *evmtypes.MsgEthereumTx {
	target := common.HexToAddress(to)
	msg := evmtypes.NewTx(&evmtypes.EvmTxArgs{
		To:       &target,
		Amount:   big.NewInt(value),
		GasLimit: 1_000_000,
		GasPrice: big.NewInt(1),
		Input:    data,
	})
	msg.From = from.Bytes()
	return msg
}

func exactBytesCalldata(sel uint32, payloads ...[]byte) []byte {
	out := make([]byte, 4)
	binary.BigEndian.PutUint32(out, sel)
	n := len(payloads)
	offset := 32 * n
	for _, p := range payloads {
		word := make([]byte, 32)
		binary.BigEndian.PutUint64(word[24:], uint64(offset))
		out = append(out, word...)
		offset += 32 + ((len(p)+31)/32)*32
	}
	for _, p := range payloads {
		word := make([]byte, 32)
		binary.BigEndian.PutUint64(word[24:], uint64(len(p)))
		out = append(out, word...)
		out = append(out, p...)
		if pad := (32 - len(p)%32) % 32; pad > 0 {
			out = append(out, make([]byte, pad)...)
		}
	}
	return out
}
