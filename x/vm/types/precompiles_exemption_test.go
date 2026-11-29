package types_test

import (
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	evmtypes "github.com/cosmos/evm/x/vm/types"
)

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

func legacyCall(to *common.Address, value int64, data []byte) *ethtypes.Transaction {
	return ethtypes.NewTx(&ethtypes.LegacyTx{
		To:       to,
		Value:    big.NewInt(value),
		Gas:      1_000_000,
		GasPrice: big.NewInt(1),
		Data:     data,
	})
}

func TestIsExemptPQAuthPrecompileCall(t *testing.T) {
	pq := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	openData := exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, make([]byte, 4627))
	rotateData := exactBytesCalldata(evmtypes.PQAuthRotateSelector, make([]byte, 2592), make([]byte, 4627), make([]byte, 4627))
	registerData := exactBytesCalldata(evmtypes.PQAuthRegisterSelector, make([]byte, 2592), make([]byte, 4627))
	require.Equal(t, evmtypes.PQAuthOpenEVMWindowCalldataLen, len(openData))
	require.Equal(t, evmtypes.PQAuthRotateCalldataLen, len(rotateData))

	require.True(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 0, openData)))
	require.True(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 0, rotateData)))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 0, registerData)))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 1, openData)))
	bank := common.HexToAddress(evmtypes.BankPrecompileAddress)
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&bank, 0, openData)))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 0, openData[:len(openData)-1])))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(&pq, 0, append(append([]byte{}, openData...), 0x00))))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(legacyCall(nil, 0, openData)))
	require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(nil))
}
