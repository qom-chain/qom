package types_test

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

func addr20(b byte) [20]byte {
	var a [20]byte
	for i := range a {
		a[i] = b
	}
	return a
}

func req(maxTx uint64, maxValue, perTx *big.Int, targets ...[20]byte) types.EVMWindowCapsRequest {
	return types.EVMWindowCapsRequest{MaxTxCount: maxTx, MaxValue: maxValue, MaxValuePerTx: perTx, AllowedTargets: targets}
}

func TestEVMWindowCapsRequestValidate(t *testing.T) {
	unl := types.MaxUint256
	require.NoError(t, req(1, big.NewInt(0), big.NewInt(0)).Validate(), "zero value caps are valid (no native spend)")
	require.NoError(t, req(types.UnlimitedTxCount, unl, unl).Validate())
	require.ErrorIs(t, req(0, unl, unl).Validate(), types.ErrInvalidEVMWindow, "zero tx count")
	require.ErrorIs(t, req(1, nil, unl).Validate(), types.ErrInvalidEVMWindow)
	require.ErrorIs(t, req(1, big.NewInt(-1), unl).Validate(), types.ErrInvalidEVMWindow)
	over := new(big.Int).Add(types.MaxUint256, big.NewInt(1))
	require.ErrorIs(t, req(1, over, unl).Validate(), types.ErrInvalidEVMWindow, "uint256 overflow")
	require.ErrorIs(t, req(1, unl, over).Validate(), types.ErrInvalidEVMWindow)

	eight := make([][20]byte, 8)
	for i := range eight {
		eight[i] = addr20(byte(i + 1))
	}
	require.NoError(t, req(1, unl, unl, eight...).Validate())
	nine := append(append([][20]byte{}, eight...), addr20(9))
	require.ErrorIs(t, req(1, unl, unl, nine...).Validate(), types.ErrInvalidEVMWindow, "list too long")
	require.ErrorIs(t, req(1, unl, unl, addr20(2), addr20(1)).Validate(), types.ErrInvalidEVMWindow, "unsorted")
	require.ErrorIs(t, req(1, unl, unl, addr20(1), addr20(1)).Validate(), types.ErrInvalidEVMWindow, "duplicate")
	require.ErrorIs(t, req(1, unl, unl, [20]byte{}).Validate(), types.ErrInvalidEVMWindow, "zero address")
}

func TestEVMWindowCapsEncodeDecode(t *testing.T) {
	c := types.NewEVMWindowCaps(120, req(5, big.NewInt(1e18), big.NewInt(3e17), addr20(1), addr20(7)))
	bz, err := types.EncodeEVMWindowCaps(c)
	require.NoError(t, err)
	require.Len(t, bz, 82+40)
	got, err := types.DecodeEVMWindowCaps(bz)
	require.NoError(t, err)
	require.Equal(t, c.Expiry, got.Expiry)
	require.Equal(t, c.TxRemaining, got.TxRemaining)
	require.Zero(t, c.ValueRemaining.Cmp(got.ValueRemaining))
	require.Zero(t, c.MaxValuePerTx.Cmp(got.MaxValuePerTx))
	require.Equal(t, c.AllowedTargets, got.AllowedTargets)

	// Max size record is bounded.
	eight := make([][20]byte, 8)
	for i := range eight {
		eight[i] = addr20(byte(i + 1))
	}
	bz8, err := types.EncodeEVMWindowCaps(types.NewEVMWindowCaps(1, req(1, types.MaxUint256, types.MaxUint256, eight...)))
	require.NoError(t, err)
	require.Len(t, bz8, 242)

	// Corrupt variants are rejected.
	for name, mut := range map[string]func([]byte) []byte{
		"empty":       func([]byte) []byte { return nil },
		"version":     func(b []byte) []byte { b[0] = 2; return b },
		"truncated":   func(b []byte) []byte { return b[:len(b)-1] },
		"trailing":    func(b []byte) []byte { return append(b, 0) },
		"count>8":     func(b []byte) []byte { b[81] = 9; return b },
		"zero expiry": func(b []byte) []byte { copy(b[1:9], make([]byte, 8)); return b },
		"unsorted":    func(b []byte) []byte { b[82], b[102] = 9, 1; return b },
	} {
		cp := append([]byte{}, bz...)
		_, err := types.DecodeEVMWindowCaps(mut(cp))
		require.Error(t, err, name)
	}
}

func TestEVMWindowCapsConsume(t *testing.T) {
	unl := types.MaxUint256
	to := addr20(0xaa)

	// Tx count: decremented per tx; exhausted at zero.
	c := types.NewEVMWindowCaps(10, req(2, unl, unl))
	c, err := c.Consume(&to, big.NewInt(5))
	require.NoError(t, err)
	require.Equal(t, uint64(1), c.TxRemaining)
	c, err = c.Consume(&to, big.NewInt(5))
	require.NoError(t, err)
	require.True(t, c.Exhausted())
	_, err = c.Consume(&to, big.NewInt(0))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)

	// Unlimited tx count stays unlimited.
	u := types.NewEVMWindowCaps(10, req(types.UnlimitedTxCount, unl, unl))
	u, err = u.Consume(nil, big.NewInt(1))
	require.NoError(t, err)
	require.Equal(t, types.UnlimitedTxCount, u.TxRemaining)
	require.True(t, types.IsUnlimitedValue(u.ValueRemaining), "unlimited value is not decremented")

	// Cumulative value: exact remaining is allowed, one more wei is not.
	v := types.NewEVMWindowCaps(10, req(10, big.NewInt(100), unl))
	v, err = v.Consume(&to, big.NewInt(60))
	require.NoError(t, err)
	require.Equal(t, int64(40), v.ValueRemaining.Int64())
	_, err = v.Consume(&to, big.NewInt(41))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	v2, err := v.Consume(&to, big.NewInt(40))
	require.NoError(t, err)
	require.Zero(t, v2.ValueRemaining.Sign())
	// Receiver is not mutated on success or failure.
	require.Equal(t, int64(40), v.ValueRemaining.Int64())
	require.Equal(t, uint64(9), v.TxRemaining)

	// Zero value cap: only zero-cost txs (none in practice, fees count).
	z := types.NewEVMWindowCaps(10, req(10, big.NewInt(0), unl))
	_, err = z.Consume(&to, big.NewInt(1))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)

	// Huge cost never overflows: it is compared, never added.
	huge := new(big.Int).Set(types.MaxUint256)
	_, err = v.Consume(&to, huge)
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	_, err = v.Consume(&to, big.NewInt(-1))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)

	// Per-tx cap.
	p := types.NewEVMWindowCaps(10, req(10, unl, big.NewInt(50)))
	_, err = p.Consume(&to, big.NewInt(51))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	_, err = p.Consume(&to, big.NewInt(50))
	require.NoError(t, err)

	// Targets: listed ok, unlisted refused, contract creation refused.
	tg := types.NewEVMWindowCaps(10, req(10, unl, unl, addr20(1), to))
	_, err = tg.Consume(&to, big.NewInt(1))
	require.NoError(t, err)
	other := addr20(0xbb)
	_, err = tg.Consume(&other, big.NewInt(1))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	_, err = tg.Consume(nil, big.NewInt(1))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	// Without targets, creation is allowed (value still counted).
	_, err = v.Consume(nil, big.NewInt(1))
	require.NoError(t, err)
}

func TestOpenEVMWindowCappedSignBytesBindsEverything(t *testing.T) {
	sender := bytes.Repeat([]byte{0x11}, 20)
	pc := bytes.Repeat([]byte{0x04}, 20)
	base := req(5, big.NewInt(1000), big.NewInt(100), addr20(1))
	ref, err := types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, base)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(ref, []byte(types.OpenEVMWindowCappedDomain)))

	uncapped, err := types.OpenEVMWindowSignBytes(sender, "qom_33303-1", 7, 33303, pc)
	require.NoError(t, err)
	require.NotEqual(t, uncapped, ref, "capped and uncapped payloads differ (domain)")
	require.False(t, bytes.HasPrefix(ref, uncapped), "uncapped payload is not a prefix of the capped one")

	variants := map[string]func() ([]byte, error){
		"sender": func() ([]byte, error) {
			return types.OpenEVMWindowCappedSignBytes(bytes.Repeat([]byte{0x12}, 20), "qom_33303-1", 7, 33303, pc, base)
		},
		"chain": func() ([]byte, error) {
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_99999-1", 7, 33303, pc, base)
		},
		"nonce": func() ([]byte, error) {
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 8, 33303, pc, base)
		},
		"evmchain": func() ([]byte, error) {
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 99999, pc, base)
		},
		"maxTx": func() ([]byte, error) {
			r := base
			r.MaxTxCount = 6
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, r)
		},
		"maxValue": func() ([]byte, error) {
			r := base
			r.MaxValue = big.NewInt(1001)
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, r)
		},
		"perTx": func() ([]byte, error) {
			r := base
			r.MaxValuePerTx = types.MaxUint256
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, r)
		},
		"targets stripped": func() ([]byte, error) {
			r := base
			r.AllowedTargets = nil
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, r)
		},
		"targets changed": func() ([]byte, error) {
			r := base
			r.AllowedTargets = [][20]byte{addr20(2)}
			return types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, r)
		},
	}
	for name, f := range variants {
		got, err := f()
		require.NoError(t, err, name)
		require.NotEqual(t, ref, got, name)
	}
	// Invalid requests do not produce a payload.
	_, err = types.OpenEVMWindowCappedSignBytes(sender, "qom_33303-1", 7, 33303, pc, req(0, big.NewInt(1), big.NewInt(1)))
	require.Error(t, err)

	cl, err := types.CloseEVMWindowSignBytes(sender, "qom_33303-1", 7, 33303, pc)
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(cl, []byte(types.CloseEVMWindowDomain)))
	require.NotEqual(t, uncapped, cl)
}

func TestConsumeTxSafeMode(t *testing.T) {
	listed, other := [20]byte{0xa1}, [20]byte{0xb2}
	c := types.EVMWindowCaps{TxRemaining: 3, ValueRemaining: big.NewInt(100), MaxValuePerTx: types.MaxUint256, AllowedTargets: [][20]byte{listed}}
	// plain account (no code): any address, counted
	c2, err := c.ConsumeTx(&other, false, big.NewInt(10))
	require.NoError(t, err)
	require.Equal(t, uint64(2), c2.TxRemaining)
	require.Equal(t, int64(90), c2.ValueRemaining.Int64())
	// contract not listed: refused; listed: allowed
	_, err = c2.ConsumeTx(&other, true, big.NewInt(1))
	require.Error(t, err)
	_, err = c2.ConsumeTx(&listed, true, big.NewInt(1))
	require.NoError(t, err)
	// creation refused with a list, whatever contractTarget says
	_, err = c2.ConsumeTx(nil, false, big.NewInt(1))
	require.Error(t, err)
	// value cap still applies to plain sends
	_, err = c2.ConsumeTx(&other, false, big.NewInt(91))
	require.Error(t, err)
	// Consume is the fail-closed (contract) form
	_, err = c2.Consume(&other, big.NewInt(1))
	require.Error(t, err)
}
