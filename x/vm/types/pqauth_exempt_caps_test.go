package types_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func cappedABI(t testing.TB) abi.ABI {
	t.Helper()
	parsed, err := abi.JSON(stringsReader(pqABIJSON))
	require.NoError(t, err)
	return parsed
}

func packCapped(t testing.TB, sig []byte, maxTx uint64, maxValue, perTx *big.Int, targets []common.Address) []byte {
	t.Helper()
	bz, err := cappedABI(t).Pack("openEVMWindowCapped", sig, maxTx, maxValue, perTx, targets)
	require.NoError(t, err)
	return bz
}

func sortedTargets(n int) []common.Address {
	out := make([]common.Address, n)
	for i := range out {
		out[i] = common.BigToAddress(big.NewInt(int64(0x1000 + i)))
	}
	return out
}

func toReq(maxTx uint64, maxValue, perTx *big.Int, targets []common.Address) pqauthtypes.EVMWindowCapsRequest {
	r := pqauthtypes.EVMWindowCapsRequest{MaxTxCount: maxTx, MaxValue: maxValue, MaxValuePerTx: perTx}
	for _, a := range targets {
		r.AllowedTargets = append(r.AllowedTargets, [20]byte(a))
	}
	return r
}

func TestCappedSelectorsMatchABI(t *testing.T) {
	parsed := cappedABI(t)
	require.Equal(t, evmtypes.PQAuthOpenEVMWindowCappedSelector, beUint32(parsed.Methods["openEVMWindowCapped"].ID))
	require.Equal(t, evmtypes.PQAuthCloseEVMWindowSelector, beUint32(parsed.Methods["closeEVMWindow"].ID))
	cl, err := parsed.Pack("closeEVMWindow", make([]byte, pqauthtypes.MLDSA87SignatureSize))
	require.NoError(t, err)
	require.Len(t, cl, evmtypes.PQAuthCloseEVMWindowCalldataLen)
}

func beUint32(b []byte) uint32 {
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func TestDecodeOpenEVMWindowCappedCanonical(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	for i := range sig {
		sig[i] = byte(i * 7)
	}
	for n := 0; n <= pqauthtypes.MaxEVMWindowAllowedTargets; n++ {
		targets := sortedTargets(n)
		data := packCapped(t, sig, 5, big.NewInt(12345), pqauthtypes.MaxUint256, targets)
		require.Len(t, data, evmtypes.PQAuthOpenEVMWindowCappedBaseLen+32*n)
		gotSig, req := evmtypes.DecodeOpenEVMWindowCappedCalldata(data)
		require.NotNil(t, gotSig, "n=%d", n)
		require.Equal(t, sig, gotSig)
		require.Equal(t, uint64(5), req.MaxTxCount)
		require.Equal(t, int64(12345), req.MaxValue.Int64())
		require.Zero(t, req.MaxValuePerTx.Cmp(pqauthtypes.MaxUint256))
		require.Len(t, req.AllowedTargets, n)
		require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(data))
		c, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, data))
		require.True(t, ok)
		require.NotNil(t, c.Caps)
		_, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 1, data))
		require.False(t, ok, "non-zero value is never exempt")
	}

	// List too long (9) is not canonical.
	data9 := packCapped(t, sig, 5, big.NewInt(1), big.NewInt(1), sortedTargets(9))
	s, _ := evmtypes.DecodeOpenEVMWindowCappedCalldata(data9)
	require.Nil(t, s)
	require.False(t, evmtypes.IsCanonicalPQAuthTxCalldata(data9))

	base := packCapped(t, sig, 5, big.NewInt(1), big.NewInt(1), sortedTargets(2))
	mut := func(i int, b byte) []byte {
		c := append([]byte{}, base...)
		c[i] ^= b
		return c
	}
	targetsOff := 4 + 160 + 32 + 4640
	bad := map[string][]byte{
		"sig offset":      mut(4+31, 0x20),
		"maxTx high byte": mut(4+32+10, 0x01),
		"targets offset":  mut(4+128+31, 0x20),
		"sig length":      mut(4+160+31, 0x01),
		"sig padding":     mut(4+160+32+4627, 0x01),
		"array len":       mut(targetsOff+31, 0x01),
		"address high":    mut(targetsOff+32+3, 0x01),
		"trailing":        append(append([]byte{}, base...), 0),
		"truncated":       base[:len(base)-1],
		"extra word":      append(append([]byte{}, base...), make([]byte, 32)...),
		"selector":        mut(0, 0x01),
		"short sig":       packCapped(t, sig[:100], 5, big.NewInt(1), big.NewInt(1), nil),
	}
	for name, d := range bad {
		s, _ := evmtypes.DecodeOpenEVMWindowCappedCalldata(d)
		require.Nil(t, s, name)
		_, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, d))
		require.False(t, ok, name)
	}
}

func TestVerifyExemptCappedAndClose(t *testing.T) {
	priv, pub := mldsaKey(t)
	sender := common.HexToAddress("0x1111111111111111111111111111111111111111").Bytes()
	const chain = "qom_33303-1"
	const evmChain = uint64(33303)
	const nonce = uint64(9)
	targets := sortedTargets(2)
	r := toReq(3, big.NewInt(1e18), pqauthtypes.MaxUint256, targets)

	payload, err := pqauthtypes.OpenEVMWindowCappedSignBytes(sender, chain, nonce, evmChain, pq0402.Bytes(), r)
	require.NoError(t, err)
	sig := mldsaSign(t, priv, payload)
	call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, packCapped(t, sig, 3, big.NewInt(1e18), pqauthtypes.MaxUint256, targets)))
	require.True(t, ok)
	require.NoError(t, evmtypes.VerifyExemptPQAuthCall(call, sender, chain, nonce, evmChain, pub, nil))
	// Replay with another nonce / chain fails.
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, chain, nonce+1, evmChain, pub, nil))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, "qom_99999-1", nonce, evmChain, pub, nil))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, chain, nonce, 99999, pub, nil))

	// Same signature, caps stripped or loosened: rejected.
	for name, d := range map[string][]byte{
		"targets stripped": packCapped(t, sig, 3, big.NewInt(1e18), pqauthtypes.MaxUint256, nil),
		"more txs":         packCapped(t, sig, 4, big.NewInt(1e18), pqauthtypes.MaxUint256, targets),
		"more value":       packCapped(t, sig, 3, pqauthtypes.MaxUint256, pqauthtypes.MaxUint256, targets),
		"per-tx changed":   packCapped(t, sig, 3, big.NewInt(1e18), big.NewInt(1), targets),
	} {
		c, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, d))
		require.True(t, ok, name)
		require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil), name)
	}
	// An uncapped open signature cannot open a capped window and vice versa.
	openPayload, err := pqauthtypes.OpenEVMWindowSignBytes(sender, chain, nonce, evmChain, pq0402.Bytes())
	require.NoError(t, err)
	openSig := mldsaSign(t, priv, openPayload)
	c, _ := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, packCapped(t, openSig, 3, big.NewInt(1e18), pqauthtypes.MaxUint256, targets)))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))
	c, _ = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, sig)))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))

	// closeEVMWindow: own domain; open signature does not close.
	closePayload, err := pqauthtypes.CloseEVMWindowSignBytes(sender, chain, nonce, evmChain, pq0402.Bytes())
	require.NoError(t, err)
	closeSig := mldsaSign(t, priv, closePayload)
	c, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, exactBytesCalldata(evmtypes.PQAuthCloseEVMWindowSelector, closeSig)))
	require.True(t, ok)
	require.NoError(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))
	c, _ = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, exactBytesCalldata(evmtypes.PQAuthCloseEVMWindowSelector, openSig)))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))
	c, _ = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, closeSig)))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))

	// Invalid caps (unsorted targets) never verify even with a matching signature domain.
	unsorted := []common.Address{targets[1], targets[0]}
	c, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, packCapped(t, sig, 3, big.NewInt(1e18), pqauthtypes.MaxUint256, unsorted)))
	require.True(t, ok)
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(c, sender, chain, nonce, evmChain, pub, nil))
}

func FuzzDecodeOpenEVMWindowCapped(f *testing.F) {
	parsed, err := abi.JSON(stringsReader(pqABIJSON))
	require.NoError(f, err)
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	f.Add(uint8(0), uint16(0), byte(0), uint16(0), byte(0), int16(0), []byte{})
	f.Add(uint8(3), uint16(36), byte(1), uint16(4900), byte(0x80), int16(0), []byte{})
	f.Add(uint8(8), uint16(4835), byte(0xff), uint16(4), byte(1), int16(-1), []byte{0})
	f.Add(uint8(1), uint16(40), byte(2), uint16(70), byte(3), int16(32), []byte{1, 2})
	f.Fuzz(func(t *testing.T, n uint8, p1 uint16, x1 byte, p2 uint16, x2 byte, resize int16, extra []byte) {
		targets := sortedTargets(int(n % 10))
		data, err := parsed.Pack("openEVMWindowCapped", sig, uint64(p1), big.NewInt(int64(p2)), big.NewInt(int64(x1)), targets)
		if err != nil {
			t.Fatal(err)
		}
		data[int(p1)%len(data)] ^= x1
		data[int(p2)%len(data)] ^= x2
		switch {
		case resize < 0 && -int(resize) < len(data):
			data = data[:len(data)+int(resize)]
		case resize > 0:
			data = append(data, extra...)
		}
		s, req := evmtypes.DecodeOpenEVMWindowCappedCalldata(data)
		if s == nil {
			return
		}
		m, err := parsed.MethodById(data[:4])
		if err != nil || m.Name != "openEVMWindowCapped" {
			t.Fatalf("accepted wrong selector")
		}
		args, err := m.Inputs.Unpack(data[4:])
		if err != nil {
			t.Fatalf("accepted input that ABI decoding rejects: %v", err)
		}
		ts := make([]common.Address, len(req.AllowedTargets))
		for i, a := range req.AllowedTargets {
			ts[i] = common.Address(a)
		}
		re, err := parsed.Pack("openEVMWindowCapped", s, req.MaxTxCount, req.MaxValue, req.MaxValuePerTx, ts)
		if err != nil || string(re) != string(data) {
			t.Fatalf("accepted non-canonical encoding")
		}
		if string(args[0].([]byte)) != string(s) || args[1].(uint64) != req.MaxTxCount {
			t.Fatalf("decoded fields differ from ABI decoding")
		}
		if len(req.AllowedTargets) > pqauthtypes.MaxEVMWindowAllowedTargets {
			t.Fatalf("accepted list longer than the maximum")
		}
	})
}
