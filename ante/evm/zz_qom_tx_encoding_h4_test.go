package evm_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/ante/evm"
	utiltx "github.com/cosmos/evm/testutil/tx"
)

func TestQOMValidateTxEncodingMatchesPreparedTx(t *testing.T) {
	env := setupMonoEnv(t)
	msg := signMsgEthereumTx(t, env.privKey, defaultEthTxArgs())
	tx, err := utiltx.PrepareEthTx(env.cfg.TxConfig, env.privKey, msg)
	require.NoError(t, err)
	bz, err := env.cfg.TxConfig.TxEncoder()(tx)
	require.NoError(t, err)
	require.NoError(t, evm.ValidateTxEncoding(msg, bz))

	padded := append(append([]byte{}, bz...), 0x0a, 0x01, 0x00)
	require.Error(t, evm.ValidateTxEncoding(msg, padded))
}
