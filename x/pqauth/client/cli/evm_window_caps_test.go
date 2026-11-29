package cli

import (
	"bytes"
	"crypto/rand"
	"math/big"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func TestParseAllowedTargetsSortsAndDedupes(t *testing.T) {
	got, err := parseAllowedTargets("0x00000000000000000000000000000000000000b2, 0x00000000000000000000000000000000000000a1;0x00000000000000000000000000000000000000B2")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, byte(0xa1), got[0][19])
	_, err = parseAllowedTargets("0x1234")
	require.Error(t, err)
}

func TestCLICappedCalldataPassesAnteVerification(t *testing.T) {
	pub, priv, err := mldsa87.GenerateKey(rand.Reader)
	require.NoError(t, err)
	pubBz, _ := pub.MarshalBinary()
	addr := bytes.Repeat([]byte{0x11}, 20)
	pc := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	targets, _ := parseAllowedTargets("0x0000000000000000000000000000000000000800,0x0000000000000000000000000000000000000801")
	req := types.EVMWindowCapsRequest{MaxTxCount: 3, MaxValue: big.NewInt(5e18), MaxValuePerTx: new(big.Int).Set(types.MaxUint256), AllowedTargets: targets}
	payload, err := types.OpenEVMWindowCappedSignBytes(addr, "qom_99999-1", 7, 99999, pc.Bytes(), req)
	require.NoError(t, err)
	sig, err := signMLDSA(priv, payload)
	require.NoError(t, err)
	for name, build := range map[string]func() ([]byte, error){
		"open":  func() ([]byte, error) { return buildCappedCalldata(sig, req) },
		"close": func() ([]byte, error) { return buildCloseCalldata(sig) },
	} {
		data, err := build()
		require.NoError(t, err, name)
		tx := ethtypes.NewTx(&ethtypes.LegacyTx{Nonce: 7, To: &pc, Value: big.NewInt(0), Gas: 700000, GasPrice: big.NewInt(1), Data: data})
		call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(tx)
		require.True(t, ok, name)
		verr := evmtypes.VerifyExemptPQAuthCall(call, addr, "qom_99999-1", 7, 99999, pubBz, nil)
		if name == "open" {
			require.NoError(t, verr)
		} else {
			require.Error(t, verr, "an open signature must not verify as close")
		}
	}
	// a close signature verifies as close
	cp, _ := types.CloseEVMWindowSignBytes(addr, "qom_99999-1", 7, 99999, pc.Bytes())
	csig, _ := signMLDSA(priv, cp)
	data, _ := buildCloseCalldata(csig)
	tx := ethtypes.NewTx(&ethtypes.LegacyTx{Nonce: 7, To: &pc, Value: big.NewInt(0), Gas: 660000, GasPrice: big.NewInt(1), Data: data})
	call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(tx)
	require.True(t, ok)
	require.NoError(t, evmtypes.VerifyExemptPQAuthCall(call, addr, "qom_99999-1", 7, 99999, pubBz, nil))
	_, err = parseCapValue("-1")
	require.Error(t, err)
	v, err := parseCapValue("unlimited")
	require.NoError(t, err)
	require.Equal(t, 0, v.Cmp(types.MaxUint256))
}

func TestBuildSessionCalldata(t *testing.T) {
	sig := make([]byte, types.MLDSA87SignatureSize)
	req := types.EVMWindowCapsRequest{MaxTxCount: 100, MaxValue: types.MaxUint256, MaxValuePerTx: types.MaxUint256, Duration: 28800}
	data, err := buildCappedCalldata(sig, req)
	require.NoError(t, err)
	require.Len(t, data, evmtypes.PQAuthOpenEVMWindowSessionBaseLen)
	_, got := evmtypes.DecodeOpenEVMWindowSessionCalldata(data)
	require.Equal(t, uint64(28800), got.Duration)
}
