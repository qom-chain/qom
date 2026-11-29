package backend

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

type fakeCapsLookup struct {
	open, capped bool
	caps         pqauthtypes.EVMWindowCaps
	err          error
	calls        int
	precompiles  map[common.Address]bool
	erc20        map[common.Address]bool
	erc20Err     error
	code         map[common.Address][]byte
}

func (f *fakeCapsLookup) IsStaticPrecompile(_ context.Context, a common.Address) (bool, error) {
	return f.precompiles[a], nil
}

func (f *fakeCapsLookup) IsERC20Precompile(_ context.Context, a common.Address) (bool, error) {
	return f.erc20[a], f.erc20Err
}

func (f *fakeCapsLookup) Code(_ context.Context, a common.Address) ([]byte, error) {
	return f.code[a], nil
}

func (f *fakeCapsLookup) WindowCaps(context.Context, common.Address) (bool, bool, pqauthtypes.EVMWindowCaps, error) {
	f.calls++
	return f.open, f.capped, f.caps, f.err
}

func legacyTo(to *common.Address, value int64, gas uint64) *ethtypes.Transaction {
	return ethtypes.NewTx(&ethtypes.LegacyTx{To: to, Value: big.NewInt(value), Gas: gas, GasPrice: big.NewInt(1)})
}

func TestCheckPQAuthWindowCaps(t *testing.T) {
	from := common.HexToAddress("0x1111111111111111111111111111111111111111")
	allowed := common.HexToAddress("0x00000000000000000000000000000000000000a1")
	other := common.HexToAddress("0x00000000000000000000000000000000000000b2")
	caps := pqauthtypes.EVMWindowCaps{TxRemaining: 2, ValueRemaining: big.NewInt(50_000), MaxValuePerTx: pqauthtypes.MaxUint256, AllowedTargets: [][20]byte{[20]byte(allowed)}}
	ctx := context.Background()

	plain := common.HexToAddress("0x00000000000000000000000000000000000000c3")
	l := &fakeCapsLookup{open: true, capped: true, caps: caps, code: map[common.Address][]byte{allowed: {0x60}, other: {0x60}}}
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, l, from, legacyTo(&allowed, 1000, 21000)))
	require.Error(t, checkPQAuthWindowCapsWith(ctx, l, from, legacyTo(&other, 0, 21000)), "contract not allowed")
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, l, from, legacyTo(&plain, 1000, 21000)), "Safe mode: plain account allowed")
	require.Error(t, checkPQAuthWindowCapsWith(ctx, l, from, legacyTo(nil, 0, 21000)), "creation refused with targets")
	require.Error(t, checkPQAuthWindowCapsWith(ctx, l, from, legacyTo(&allowed, 30_000, 21000)), "value + fee over remaining")
	setCode := ethtypes.NewTx(&ethtypes.SetCodeTx{ChainID: uint256.NewInt(1), Gas: 21000, GasFeeCap: uint256.NewInt(1), GasTipCap: uint256.NewInt(1), To: allowed, Value: uint256.NewInt(0)})
	require.Error(t, checkPQAuthWindowCapsWith(ctx, l, from, setCode))

	// Exempt 0x0402 management calls skip the caps lookup entirely.
	pq := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	calls := l.calls
	closeData := make([]byte, evmtypes.PQAuthCloseEVMWindowCalldataLen)
	copy(closeData, []byte{0xe0, 0x05, 0xee, 0x18})
	closeData[4+31] = 0x20
	closeData[4+32+30], closeData[4+32+31] = 0x12, 0x13 // 4627
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, l, from, ethtypes.NewTx(&ethtypes.LegacyTx{To: &pq, Value: big.NewInt(0), Gas: 700000, GasPrice: big.NewInt(1), Data: closeData})))
	require.Equal(t, calls, l.calls)

	// Fail open: lookup error, closed window, uncapped window.
	for _, f := range []*fakeCapsLookup{{err: errors.New("boom")}, {open: false, capped: true, caps: caps}, {open: true, capped: false}} {
		require.NoError(t, checkPQAuthWindowCapsWith(ctx, f, from, legacyTo(&other, 1e9, 21000)))
	}
}

func TestDecodeWindowCaps(t *testing.T) {
	ret, err := windowCapsABI.Methods["windowCaps"].Outputs.Pack(true, true, uint64(9), uint64(2), big.NewInt(5), pqauthtypes.MaxUint256, []common.Address{{1}, {2}})
	require.NoError(t, err)
	open, capped, caps, err := decodeWindowCaps(ret)
	require.NoError(t, err)
	require.True(t, open)
	require.True(t, capped)
	require.Equal(t, uint64(2), caps.TxRemaining)
	require.Equal(t, int64(5), caps.ValueRemaining.Int64())
	require.Len(t, caps.AllowedTargets, 2)
	_, _, _, err = decodeWindowCaps(ret[:40])
	require.Error(t, err)
}

func TestCheckPQAuthWindowCapsTargetRules(t *testing.T) {
	from := common.HexToAddress("0x1111111111111111111111111111111111111111")
	staking := common.HexToAddress("0x0000000000000000000000000000000000000800")
	delegated := common.HexToAddress("0x00000000000000000000000000000000000000d7")
	plain := common.HexToAddress("0x00000000000000000000000000000000000000c3")
	ctx := context.Background()
	desig := ethtypes.AddressToDelegation(common.HexToAddress("0x00000000000000000000000000000000000000ee"))
	base := fakeCapsLookup{open: true, capped: true, precompiles: map[common.Address]bool{staking: true}, code: map[common.Address][]byte{delegated: desig}}

	// value cap set: static precompile refused, plain target fine
	vc := base
	vc.caps = pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: big.NewInt(1_000_000), MaxValuePerTx: pqauthtypes.MaxUint256}
	require.ErrorContains(t, checkPQAuthWindowCapsWith(ctx, &vc, from, legacyTo(&staking, 0, 50_000)), "precompile")
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &vc, from, legacyTo(&plain, 0, 21_000)))
	// delegation alone is fine without a target list
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &vc, from, legacyTo(&delegated, 0, 21_000)))

	// value cap + staking listed: allowed
	lc := base
	lc.caps = pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: big.NewInt(1_000_000), MaxValuePerTx: pqauthtypes.MaxUint256, AllowedTargets: [][20]byte{[20]byte(staking)}}
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &lc, from, legacyTo(&staking, 0, 50_000)))
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &lc, from, legacyTo(&plain, 0, 21_000)))

	// count-only caps: precompile allowed (no value cap)
	cc := base
	cc.caps = pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: pqauthtypes.MaxUint256, MaxValuePerTx: pqauthtypes.MaxUint256}
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &cc, from, legacyTo(&staking, 0, 50_000)))

	// target list including a delegated account: refused
	tc := base
	tc.caps = pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: pqauthtypes.MaxUint256, MaxValuePerTx: pqauthtypes.MaxUint256, AllowedTargets: [][20]byte{[20]byte(delegated), [20]byte(plain)}}
	require.ErrorContains(t, checkPQAuthWindowCapsWith(ctx, &tc, from, legacyTo(&delegated, 0, 21_000)), "delegation")
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, &tc, from, legacyTo(&plain, 0, 21_000)))
}

// An ERC-20 token-pair precompile (0xD494 or a dynamic one) is a precompile for the RPC pre-check, like in
// the ante handler, so a capped owner gets an error at submit time instead of a hash that never mines.
func TestCheckPQAuthWindowCapsERC20Precompile(t *testing.T) {
	from := common.HexToAddress("0x1111111111111111111111111111111111111111")
	qomx := common.HexToAddress("0xD4949664cD82660AaE99bEdc034a0deA8A0bd517")
	ibc := common.HexToAddress("0x00000000000000000000000000000000000000f1")
	external := common.HexToAddress("0x00000000000000000000000000000000000000e5")
	ctx := context.Background()
	mk := func(caps pqauthtypes.EVMWindowCaps) *fakeCapsLookup {
		return &fakeCapsLookup{open: true, capped: true, caps: caps,
			erc20: map[common.Address]bool{qomx: true, ibc: true}, // the external ERC-20 is not module-owned: not a precompile
			code:  map[common.Address][]byte{qomx: {0x60}, ibc: {0x60}, external: {0x60}}}
	}
	valueCap := pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: big.NewInt(1_000_000), MaxValuePerTx: pqauthtypes.MaxUint256}
	// value cap, no target list: the top-level 0xD494 call is refused (this was the silent drop)
	require.ErrorContains(t, checkPQAuthWindowCapsWith(ctx, mk(valueCap), from, legacyTo(&qomx, 0, 80_000)), "precompile")
	require.ErrorContains(t, checkPQAuthWindowCapsWith(ctx, mk(valueCap), from, legacyTo(&ibc, 0, 80_000)), "precompile")
	// an externally owned ERC-20 contract is an ordinary contract: allowed without a list
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, mk(valueCap), from, legacyTo(&external, 0, 80_000)))
	// value cap + 0xD494 listed: allowed (the post-execution meter bounds it)
	listed := valueCap
	listed.AllowedTargets = [][20]byte{[20]byte(qomx)}
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, mk(listed), from, legacyTo(&qomx, 0, 80_000)))
	// listed another contract only: still refused
	other := valueCap
	other.AllowedTargets = [][20]byte{[20]byte(external)}
	require.ErrorContains(t, checkPQAuthWindowCapsWith(ctx, mk(other), from, legacyTo(&qomx, 0, 80_000)), "precompile")
	// count-only caps (no value cap): allowed, same as the ante handler
	count := pqauthtypes.EVMWindowCaps{TxRemaining: 5, ValueRemaining: pqauthtypes.MaxUint256, MaxValuePerTx: pqauthtypes.MaxUint256}
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, mk(count), from, legacyTo(&qomx, 0, 80_000)))
	// a lookup error fails open (the ante handler decides)
	le := mk(valueCap)
	le.erc20Err = errors.New("grpc unavailable")
	require.NoError(t, checkPQAuthWindowCapsWith(ctx, le, from, legacyTo(&qomx, 0, 80_000)))
}
