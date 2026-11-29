package types_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func packSession(t testing.TB, sig []byte, dur, maxTx uint64, maxValue, perTx *big.Int, targets []common.Address) []byte {
	t.Helper()
	bz, err := cappedABI(t).Pack("openEVMWindowSession", sig, dur, maxTx, maxValue, perTx, targets)
	require.NoError(t, err)
	return bz
}

func TestSessionSelectorMatchesABI(t *testing.T) {
	require.Equal(t, evmtypes.PQAuthOpenEVMWindowSessionSelector, beUint32(cappedABI(t).Methods["openEVMWindowSession"].ID))
}

func TestDecodeOpenEVMWindowSessionCanonical(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	for i := range sig {
		sig[i] = byte(i * 3)
	}
	for n := 0; n <= pqauthtypes.MaxEVMWindowAllowedTargets; n++ {
		data := packSession(t, sig, 28800, 100, big.NewInt(777), pqauthtypes.MaxUint256, sortedTargets(n))
		require.Len(t, data, evmtypes.PQAuthOpenEVMWindowSessionBaseLen+32*n)
		gotSig, req := evmtypes.DecodeOpenEVMWindowSessionCalldata(data)
		require.Equal(t, sig, gotSig)
		require.Equal(t, uint64(28800), req.Duration)
		require.Equal(t, uint64(100), req.MaxTxCount)
		require.Equal(t, int64(777), req.MaxValue.Int64())
		require.Len(t, req.AllowedTargets, n)
		require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(data))
		c, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, data))
		require.True(t, ok)
		require.Equal(t, evmtypes.PQAuthOpenEVMWindowSessionSelector, c.Selector)
		require.Equal(t, uint64(28800), c.Caps.Duration)
		// a session is never decoded as a plain capped open, and vice versa
		s2, _ := evmtypes.DecodeOpenEVMWindowCappedCalldata(data)
		require.Nil(t, s2)
	}
	capped := packCapped(t, sig, 5, big.NewInt(1), pqauthtypes.MaxUint256, nil)
	s3, _ := evmtypes.DecodeOpenEVMWindowSessionCalldata(capped)
	require.Nil(t, s3)
	_, req := evmtypes.DecodeOpenEVMWindowCappedCalldata(capped)
	require.Zero(t, req.Duration)
}

func TestDecodeOpenEVMWindowSessionRejects(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	good := packSession(t, sig, 100, 5, big.NewInt(1), pqauthtypes.MaxUint256, sortedTargets(1))
	// duration 0 is not a session
	zero := packSession(t, sig, 0, 5, big.NewInt(1), pqauthtypes.MaxUint256, sortedTargets(1))
	s, _ := evmtypes.DecodeOpenEVMWindowSessionCalldata(zero)
	require.Nil(t, s)
	require.False(t, evmtypes.IsCanonicalPQAuthTxCalldata(zero))
	// non-canonical: dirty high bytes in the duration word, trailing byte, wrong sig offset
	dirty := append([]byte{}, good...)
	dirty[4+32] = 1
	s, _ = evmtypes.DecodeOpenEVMWindowSessionCalldata(dirty)
	require.Nil(t, s)
	s, _ = evmtypes.DecodeOpenEVMWindowSessionCalldata(append(append([]byte{}, good...), 0))
	require.Nil(t, s)
	off := append([]byte{}, good...)
	off[4+31] = 0xa0
	s, _ = evmtypes.DecodeOpenEVMWindowSessionCalldata(off)
	require.Nil(t, s)
	// selector/duration mismatch is refused by the verifier
	_, req := evmtypes.DecodeOpenEVMWindowSessionCalldata(good)
	bad := &evmtypes.PQAuthExemptCall{Selector: evmtypes.PQAuthOpenEVMWindowCappedSelector, Signature: sig, Caps: req}
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(bad, make([]byte, 20), "c", 0, 1, make([]byte, pqauthtypes.MLDSA87PubKeySize), nil))
}

// FuzzDecodeOpenEVMWindowSession: the strict session decoder must never panic, must only accept
// the session selector, and anything it accepts must re-encode byte-for-byte (canonical form).
func FuzzDecodeOpenEVMWindowSession(f *testing.F) {
	parsed := cappedABI(f)
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	f.Add(uint8(0), uint64(1), uint16(0), byte(0), uint16(0), byte(0), int16(0), []byte{})
	f.Add(uint8(3), uint64(100000), uint16(36), byte(1), uint16(4932), byte(0x80), int16(0), []byte{})
	f.Add(uint8(8), uint64(100001), uint16(4867), byte(0xff), uint16(4), byte(1), int16(-1), []byte{0})
	f.Add(uint8(9), ^uint64(0), uint16(40), byte(2), uint16(70), byte(3), int16(32), []byte{1, 2})
	f.Fuzz(func(t *testing.T, n uint8, dur uint64, p1 uint16, x1 byte, p2 uint16, x2 byte, resize int16, extra []byte) {
		targets := sortedTargets(int(n % 10))
		data, err := parsed.Pack("openEVMWindowSession", sig, dur, uint64(p1), big.NewInt(int64(p2)), big.NewInt(int64(x1)), targets)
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
		// neither decoder may panic on any input
		_, _ = evmtypes.DecodeOpenEVMWindowCappedCalldata(data)
		s, req := evmtypes.DecodeOpenEVMWindowSessionCalldata(data)
		if s == nil {
			return
		}
		m, err := parsed.MethodById(data[:4])
		if err != nil || m.Name != "openEVMWindowSession" {
			t.Fatalf("accepted wrong selector")
		}
		if req.Duration == 0 {
			t.Fatalf("session decoder accepted duration 0")
		}
		ts := make([]common.Address, len(req.AllowedTargets))
		for i, a := range req.AllowedTargets {
			ts[i] = common.Address(a)
		}
		re, err := parsed.Pack("openEVMWindowSession", s, req.Duration, req.MaxTxCount, req.MaxValue, req.MaxValuePerTx, ts)
		if err != nil || string(re) != string(data) {
			t.Fatalf("accepted non-canonical session calldata")
		}
	})
}
