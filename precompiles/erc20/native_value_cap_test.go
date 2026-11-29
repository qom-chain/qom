package erc20

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	erc20types "github.com/cosmos/evm/x/erc20/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

func init() {
	// The EVM coin is configured once per process, as the app does at start.
	if err := evmtypes.NewEVMConfigurator().WithEVMCoinInfo(evmtypes.EvmCoinInfo{Denom: "aqomx", ExtendedDenom: "aqomx", DisplayDenom: "qomx", Decimals: 18}).Configure(); err != nil {
		panic(err)
	}
}

// nativeFixture is gateFixture for a token pair of the given denom.
func nativeFixture(t *testing.T, denom string) (sdk.Context, *Precompile, *gateKeeper) {
	t.Helper()
	key := storetypes.NewKVStoreKey("erc20native")
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("erc20native_t"))
	pair := erc20types.NewTokenPair(common.HexToAddress("0xD4949664cD82660AaE99bEdc034a0deA8A0bd517"), denom, erc20types.OWNER_MODULE)
	gk := &gateKeeper{allowances: map[allowanceKey]*big.Int{}, closed: map[common.Address]bool{}, capped: map[common.Address]*big.Int{}, void: map[common.Address]bool{}}
	return ctx, NewPrecompile(pair, stubBank{}, gk, nil), gk
}

// Native QOMX moved through the QOMX ERC-20 is metered after execution on the
// sender's balance drop (x/vm). The precompile itself refuses a third-party
// transferFrom out of a value-capped owner and lets the owner's own
// transaction (tx.origin == owner, e.g. a Qomswap router swap) through.
func TestNativeTransferFromValueCappedOwner(t *testing.T) {
	ctx, p, gk := nativeFixture(t, evmtypes.GetEVMCoinDenom())
	owner, router, pair, attacker := a(0x21), a(0x22), a(0x23), a(0x25)
	method := p.Methods[TransferFromMethod]
	gk.allowances[allowanceKey{owner, router}] = big.NewInt(1000)
	gk.capped[owner] = big.NewInt(100)

	// Owner's own tx through the router: passes the rule (the stub bank then
	// fails the send, which shows the rule passed).
	_, err := p.TransferFrom(evmtypes.ContextWithEVMOrigin(ctx, owner), contractFrom(router, p.Address()), &logDB{}, &method, []interface{}{owner, pair, big.NewInt(60)})
	require.ErrorContains(t, err, "invalid keeper type")
	require.Equal(t, []nativeSpend{{owner, true}}, gk.spends)

	// Someone else's tx calling the router: refused before the allowance is spent.
	_, err = p.TransferFrom(evmtypes.ContextWithEVMOrigin(ctx, attacker), contractFrom(router, p.Address()), &logDB{}, &method, []interface{}{owner, pair, big.NewInt(1)})
	require.ErrorIs(t, err, errThirdParty)

	// An owner without a value-capped window (e.g. not registered) is unchanged.
	other := a(0x24)
	gk.allowances[allowanceKey{other, router}] = big.NewInt(1000)
	_, err = p.TransferFrom(evmtypes.ContextWithEVMOrigin(ctx, attacker), contractFrom(router, p.Address()), &logDB{}, &method, []interface{}{other, pair, big.NewInt(500)})
	require.ErrorContains(t, err, "invalid keeper type")
}

// A void allowance (granted in an earlier capped window) cannot be
// spent and reads as zero.
func TestNativeVoidAllowance(t *testing.T) {
	ctx, p, gk := nativeFixture(t, evmtypes.GetEVMCoinDenom())
	owner, router, to := a(0x51), a(0x52), a(0x53)
	gk.allowances[allowanceKey{owner, router}] = big.NewInt(1000)
	gk.void[owner] = true

	m := p.Methods[TransferFromMethod]
	_, err := p.TransferFrom(evmtypes.ContextWithEVMOrigin(ctx, a(0x99)), contractFrom(router, p.Address()), &logDB{}, &m, []interface{}{owner, to, big.NewInt(1)})
	require.ErrorIs(t, err, errVoid)
	require.Equal(t, int64(1000), gk.allowances[allowanceKey{owner, router}].Int64())

	q := p.Methods[AllowanceMethod]
	bz, err := p.Allowance(ctx, nil, nil, &q, []interface{}{owner, router})
	require.NoError(t, err)
	out, err := q.Outputs.Unpack(bz)
	require.NoError(t, err)
	require.Zero(t, out[0].(*big.Int).Sign())

	gk.void[owner] = false
	bz, err = p.Allowance(ctx, nil, nil, &q, []interface{}{owner, router})
	require.NoError(t, err)
	out, _ = q.Outputs.Unpack(bz)
	require.Equal(t, int64(1000), out[0].(*big.Int).Int64())
}

// Approve under a value cap is clamped to the remaining value
// (approve-max front-ends keep working), unlimited otherwise.
func TestNativeApproveClampedToRemainingValue(t *testing.T) {
	ctx, p, gk := nativeFixture(t, evmtypes.GetEVMCoinDenom())
	owner, router := a(0x61), a(0x62)
	m := p.Methods[ApproveMethod]
	maxU := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	gk.capped[owner] = big.NewInt(250)

	_, err := p.Approve(ctx, contractFrom(owner, p.Address()), &logDB{}, &m, []interface{}{router, maxU})
	require.NoError(t, err)
	require.Equal(t, int64(250), gk.allowances[allowanceKey{owner, router}].Int64())
	_, err = p.Approve(ctx, contractFrom(owner, p.Address()), &logDB{}, &m, []interface{}{router, big.NewInt(100)})
	require.NoError(t, err)
	require.Equal(t, int64(100), gk.allowances[allowanceKey{owner, router}].Int64())
	require.Equal(t, []common.Address{owner, owner}, gk.prepared)

	free := a(0x63)
	_, err = p.Approve(ctx, contractFrom(free, p.Address()), &logDB{}, &m, []interface{}{router, maxU})
	require.NoError(t, err)
	require.Equal(t, 0, gk.allowances[allowanceKey{free, router}].Cmp(maxU))
}

func TestNativeDirectTransferByOwnerPasses(t *testing.T) {
	ctx, p, gk := nativeFixture(t, evmtypes.GetEVMCoinDenom())
	user, to := a(0x31), a(0x32)
	method := p.Methods[TransferMethod]
	gk.capped[user] = big.NewInt(5)
	// The amount is not refused here: the post-execution meter does it.
	_, err := p.Transfer(evmtypes.ContextWithEVMOrigin(ctx, user), contractFrom(user, p.Address()), &logDB{}, &method, []interface{}{to, big.NewInt(6)})
	require.ErrorContains(t, err, "invalid keeper type")
	require.Equal(t, []nativeSpend{{user, false}}, gk.spends)
}

// A token pair for another denom (IBC token) is not QOMX and is not affected.
func TestNonNativeDenomIsNotCounted(t *testing.T) {
	ctx, p, gk := nativeFixture(t, "ibc/ABCDEF")
	user, to := a(0x41), a(0x42)
	method := p.Methods[TransferMethod]
	gk.capped[user] = big.NewInt(1)
	_, err := p.Transfer(ctx, contractFrom(user, p.Address()), &logDB{}, &method, []interface{}{to, big.NewInt(1000)})
	require.ErrorContains(t, err, "invalid keeper type")
	require.Empty(t, gk.spends)
	am := p.Methods[ApproveMethod]
	_, err = p.Approve(ctx, contractFrom(user, p.Address()), &logDB{}, &am, []interface{}{to, big.NewInt(1000)})
	require.NoError(t, err)
	require.Empty(t, gk.prepared)
	require.Equal(t, int64(1000), gk.allowances[allowanceKey{user, to}].Int64())
}
