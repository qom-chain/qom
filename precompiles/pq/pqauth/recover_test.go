package pqauth_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/pq/pqauth"
)

func TestRecoverCompressedEthSecpPubKey(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	want := crypto.CompressPubkey(&key.PublicKey)
	addr := crypto.PubkeyToAddress(key.PublicKey)

	chainID := big.NewInt(99999)
	signer := ethtypes.LatestSignerForChainID(chainID)
	to := common.HexToAddress("0x0000000000000000000000000000000000000402")
	inner := ethtypes.NewTx(&ethtypes.LegacyTx{
		Nonce:    5,
		GasPrice: big.NewInt(1),
		Gas:      100_000,
		To:       &to,
		Value:    big.NewInt(0),
		Data:     []byte{0x56, 0x3b, 0x3e, 0x9e},
	})
	signed, err := ethtypes.SignTx(inner, signer, key)
	require.NoError(t, err)

	got, err := pqauth.RecoverCompressedEthSecpPubKey(signed, signer)
	require.NoError(t, err)
	require.Equal(t, want, got)

	from, err := ethtypes.Sender(signer, signed)
	require.NoError(t, err)
	require.Equal(t, addr, from)

	// EIP-1559 typed transaction
	dyn := ethtypes.NewTx(&ethtypes.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     6,
		GasTipCap: big.NewInt(1),
		GasFeeCap: big.NewInt(1),
		Gas:       100_000,
		To:        &to,
		Value:     big.NewInt(0),
	})
	signedDyn, err := ethtypes.SignTx(dyn, signer, key)
	require.NoError(t, err)
	gotDyn, err := pqauth.RecoverCompressedEthSecpPubKey(signedDyn, signer)
	require.NoError(t, err)
	require.Equal(t, want, gotDyn)
}
