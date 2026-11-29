package types_test

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

func TestSessionRequestValidate(t *testing.T) {
	base := types.EVMWindowCapsRequest{MaxTxCount: 100, MaxValue: types.MaxUint256, MaxValuePerTx: types.MaxUint256, Duration: 28800}
	require.NoError(t, base.Validate())
	r := base
	r.Duration = types.MaxSessionEVMWindowDuration
	require.NoError(t, r.Validate())
	r.Duration = types.MaxSessionEVMWindowDuration + 1
	require.ErrorContains(t, r.Validate(), "exceeds the maximum")
	r = base
	r.MaxTxCount = types.UnlimitedTxCount
	require.ErrorContains(t, r.Validate(), "needs a real transaction-count cap")
	r.MaxValue = big.NewInt(5)
	require.NoError(t, r.Validate(), "a value cap alone is enough")
	// plain capped (Duration 0) keeps the old rules: targets-only is fine
	r = types.EVMWindowCapsRequest{MaxTxCount: types.UnlimitedTxCount, MaxValue: types.MaxUint256, MaxValuePerTx: types.MaxUint256, AllowedTargets: [][20]byte{{1}}}
	require.NoError(t, r.Validate())
}

// Near-unlimited values do not count as a session cap.
func TestSessionRequestNearUnlimitedRefused(t *testing.T) {
	near := new(big.Int).Sub(types.MaxUint256, big.NewInt(1))
	r := types.EVMWindowCapsRequest{MaxTxCount: types.UnlimitedTxCount - 1, MaxValue: near, MaxValuePerTx: types.MaxUint256, Duration: 100_000}
	require.ErrorContains(t, r.Validate(), "needs a real transaction-count cap")
	r.MaxTxCount = types.MaxSessionTxCount + 1
	require.Error(t, r.Validate())
	r.MaxTxCount = types.MaxSessionTxCount
	require.NoError(t, r.Validate())
	r.MaxTxCount = types.UnlimitedTxCount - 1
	r.MaxValue = new(big.Int).Add(types.MaxSessionValue, big.NewInt(1))
	require.Error(t, r.Validate())
	r.MaxValue = new(big.Int).Set(types.MaxSessionValue)
	require.NoError(t, r.Validate())
	// Plain capped windows (Duration 0) are bounded by the module duration and keep the old rules.
	r = types.EVMWindowCapsRequest{MaxTxCount: types.UnlimitedTxCount - 1, MaxValue: near, MaxValuePerTx: types.MaxUint256}
	require.NoError(t, r.Validate())
}

func TestSessionSignBytesBindDuration(t *testing.T) {
	addr := bytes.Repeat([]byte{0x11}, 20)
	pc := bytes.Repeat([]byte{0x22}, 20)
	r := types.EVMWindowCapsRequest{MaxTxCount: 100, MaxValue: big.NewInt(9), MaxValuePerTx: types.MaxUint256, AllowedTargets: [][20]byte{{1}}}
	capped, err := types.OpenEVMWindowCappedSignBytes(addr, "c", 1, 2, pc, r)
	require.NoError(t, err)
	require.True(t, bytes.Contains(capped, []byte(types.OpenEVMWindowCappedDomain)))
	r.Duration = 3600
	s1, err := types.OpenEVMWindowCappedSignBytes(addr, "c", 1, 2, pc, r)
	require.NoError(t, err)
	require.True(t, bytes.Contains(s1, []byte(types.OpenEVMWindowSessionDomain)))
	require.NotEqual(t, capped, s1)
	r.Duration = 3601
	s2, err := types.OpenEVMWindowCappedSignBytes(addr, "c", 1, 2, pc, r)
	require.NoError(t, err)
	require.NotEqual(t, s1, s2, "duration is signed")
}
