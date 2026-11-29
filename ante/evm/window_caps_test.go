package evm_test

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/ante/evm"
	"github.com/cosmos/evm/crypto/ethsecp256k1"
	"github.com/cosmos/evm/precompiles/pq/pqauth"
	"github.com/cosmos/evm/x/pqauth/keeper"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

// Production keepers must implement the capped-window interfaces.
var _ evm.PQAuthCapsKeeper = keeper.Keeper{}

// capsCode is activeCode plus a precompile checker: bank and one ERC-20
// precompile address count as precompiles.
type capsCode struct {
	activeCode
	erc20 common.Address
}

func (c capsCode) IsPrecompileAddress(_ sdk.Context, a common.Address) bool {
	return a == common.HexToAddress(evmtypes.BankPrecompileAddress) || a == c.erc20 || a == common.HexToAddress(evmtypes.StakingPrecompileAddress) ||
		a == common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
}

type capsFixture struct {
	t        *testing.T
	ctx      sdk.Context
	pq       keeper.Keeper
	dec      evm.EVMWindowDecorator
	user     sdk.AccAddress
	priv     *mldsa87.PrivateKey
	evmChain uint64
	erc20    common.Address
	deleg    common.Address
	secp     *ethsecp256k1.PrivKey
}

func newCapsFixture(t *testing.T) *capsFixture {
	evmChainID := ensureEthChainConfig(t)
	secpKey, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	user := sdk.AccAddress(secpKey.PubKey().Address())
	acc := authtypes.NewBaseAccountWithAddress(user)
	require.NoError(t, acc.SetPubKey(secpKey.PubKey()))
	pub, priv, err := mldsa87.GenerateKey(nil)
	require.NoError(t, err)
	pubBz, err := pub.MarshalBinary()
	require.NoError(t, err)

	ak := windowAccountKeeper{accs: map[string]sdk.AccountI{user.String(): acc}}
	storeKey := storetypes.NewKVStoreKey(pqauthtypes.StoreKey)
	ctx := testutil.DefaultContext(storeKey, storetypes.NewTransientStoreKey("transient-caps")).WithBlockHeight(50).WithChainID("qom_33303-1")
	pq := keeper.NewKeeper(storeKey, ak)
	require.NoError(t, pq.SetMLDSAPubKey(ctx, user, pubBz))
	deleg := common.HexToAddress("0x00000000000000000000000000000000000d1e9a")
	erc20 := common.HexToAddress("0x00000000000000000000000000000000000e2c20")
	code := capsCode{
		activeCode: activeCode{memCode: memCode{code: map[common.Address][]byte{
			deleg:          ethtypes.AddressToDelegation(common.HexToAddress("0xbeef")),
			capsContractA1: {0x60, 0x00, 0x60, 0x00, 0xf3},
			capsContractB2: {0x60, 0x01, 0x60, 0x00, 0xf3},
		}}, active: true},
		erc20: erc20,
	}
	return &capsFixture{t: t, ctx: ctx, pq: pq, dec: evm.NewEVMWindowDecorator(ak, pq, code), user: user, priv: priv, evmChain: evmChainID, erc20: erc20, deleg: deleg, secp: secpKey}
}

func (f *capsFixture) open(maxTx uint64, maxValue, perTx *big.Int, targets ...common.Address) {
	f.t.Helper()
	r := pqauthtypes.EVMWindowCapsRequest{MaxTxCount: maxTx, MaxValue: maxValue, MaxValuePerTx: perTx}
	for _, a := range targets {
		r.AllowedTargets = append(r.AllowedTargets, [20]byte(a))
	}
	_, err := f.pq.OpenEVMWindowCapped(f.ctx, f.user, r)
	require.NoError(f.t, err)
}

func (f *capsFixture) send(msg *evmtypes.MsgEthereumTx) error {
	f.t.Helper()
	_, err := runWindow(f.dec, f.ctx, msgsTx{msgs: []sdk.Msg{msg}})
	return err
}

func (f *capsFixture) transfer(to string, value int64) *evmtypes.MsgEthereumTx {
	return ethCallData(f.user, to, nil, value) // cost = value + 1,000,000 gas * 1
}

func (f *capsFixture) caps() (pqauthtypes.EVMWindowCaps, bool) {
	return f.pq.GetEVMWindowCaps(f.ctx, f.user)
}

func (f *capsFixture) cappedCalldata(nonce uint64, maxTx uint64, maxValue, perTx *big.Int, targets []common.Address, signTargets []common.Address) []byte {
	f.t.Helper()
	r := pqauthtypes.EVMWindowCapsRequest{MaxTxCount: maxTx, MaxValue: maxValue, MaxValuePerTx: perTx}
	for _, a := range signTargets {
		r.AllowedTargets = append(r.AllowedTargets, [20]byte(a))
	}
	payload, err := pqauthtypes.OpenEVMWindowCappedSignBytes(f.user, f.ctx.ChainID(), nonce, f.evmChain, common.HexToAddress(evmtypes.PQAuthPrecompileAddress).Bytes(), r)
	require.NoError(f.t, err)
	data, err := pqauth.ABI.Pack("openEVMWindowCapped", signMLDSA87(f.t, f.priv, payload), maxTx, maxValue, perTx, targets)
	require.NoError(f.t, err)
	return data
}

const gasCost = 1_000_000 // ethCallData: GasLimit 1,000,000 x GasPrice 1

var unl = pqauthtypes.MaxUint256

func TestCappedWindowTxCountExhaustedMidBlock(t *testing.T) {
	f := newCapsFixture(t)
	f.open(2, unl, unl)
	dead := "0x000000000000000000000000000000000000dEaD"
	require.NoError(t, f.send(f.transfer(dead, 1)))
	c, _ := f.caps()
	require.Equal(t, uint64(1), c.TxRemaining)
	require.NoError(t, f.send(f.transfer(dead, 1)))
	// Same block height: the count is used up, the window is closed.
	require.False(t, f.pq.IsEVMWindowOpen(f.ctx, f.user))
	require.ErrorIs(t, f.send(f.transfer(dead, 1)), sdkerrors.ErrUnauthorized)
	// The exhausted record is kept until the window expires, so
	// the in-flight last tx stays metered; later txs are refused.
	exp, _ := f.pq.GetEVMWindowExpiry(f.ctx, f.user)
	require.Greater(t, exp, f.ctx.BlockHeight())
	c, ok := f.caps()
	require.True(t, ok)
	require.Zero(t, c.TxRemaining)
	require.True(t, f.pq.IsEVMWindowInFlight(f.ctx, f.user))
}

func TestCappedWindowValueCaps(t *testing.T) {
	f := newCapsFixture(t)
	dead := "0x000000000000000000000000000000000000dEaD"
	// Cumulative cap = 2 txs of (100 value + gas) exactly.
	f.open(10, big.NewInt(2*(100+gasCost)), unl)
	require.NoError(t, f.send(f.transfer(dead, 100)))
	require.NoError(t, f.send(f.transfer(dead, 100)))
	c, _ := f.caps()
	require.Zero(t, c.ValueRemaining.Sign())
	// A rejected tx does not consume anything.
	require.ErrorIs(t, f.send(f.transfer(dead, 0)), sdkerrors.ErrUnauthorized, "fees count against the value cap")
	c2, _ := f.caps()
	require.Equal(t, c.TxRemaining, c2.TxRemaining)

	// Per-tx cap.
	f.open(10, unl, big.NewInt(500+gasCost))
	require.ErrorIs(t, f.send(f.transfer(dead, 501)), sdkerrors.ErrUnauthorized)
	require.NoError(t, f.send(f.transfer(dead, 500)))

	// Huge value (overflow attempt) is rejected, not wrapped.
	f.open(10, big.NewInt(1e18), unl)
	m := f.transfer(dead, 0)
	huge := new(big.Int).Lsh(big.NewInt(1), 255)
	target := common.HexToAddress(dead)
	m = evmtypes.NewTx(&evmtypes.EvmTxArgs{To: &target, Amount: huge, GasLimit: 21000, GasPrice: big.NewInt(1)})
	m.From = f.user.Bytes()
	require.ErrorIs(t, f.send(m), sdkerrors.ErrUnauthorized)
}

// Contracts (accounts with code) used by the Safe-mode target tests.
var (
	capsContractA1 = common.HexToAddress("0x00000000000000000000000000000000000000a1")
	capsContractB2 = common.HexToAddress("0x00000000000000000000000000000000000000b2")
)

func TestCappedWindowTargets(t *testing.T) {
	f := newCapsFixture(t)
	plainEOA := "0x00000000000000000000000000000000000000c3" // no code
	f.open(10, unl, unl, capsContractA1, f.deleg)
	// Listed contract: allowed.
	require.NoError(t, f.send(f.transfer(capsContractA1.Hex(), 0)))
	// Contract not in the list: refused.
	err := f.send(f.transfer(capsContractB2.Hex(), 0))
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.Contains(t, err.Error(), "allowed-contract list")
	// Safe mode: a plain transfer to an account without code is allowed to any address (and counted).
	c0, _ := f.caps()
	require.NoError(t, f.send(f.transfer(plainEOA, 5)))
	c1, _ := f.caps()
	require.Equal(t, c0.TxRemaining-1, c1.TxRemaining)
	// Contract creation refused when targets are set.
	create := evmtypes.NewTx(&evmtypes.EvmTxArgs{Amount: big.NewInt(0), GasLimit: 100000, GasPrice: big.NewInt(1), Input: []byte{0x60, 0x00}})
	create.From = f.user.Bytes()
	require.ErrorIs(t, f.send(create), sdkerrors.ErrUnauthorized)
	// A listed target with an EIP-7702 delegation is refused (fail closed).
	err = f.send(f.transfer(f.deleg.Hex(), 0))
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.Contains(t, err.Error(), "delegation")
	// Unlisted delegated account: refused too (it runs code).
	f.open(10, unl, unl, capsContractA1)
	require.ErrorIs(t, f.send(f.transfer(f.deleg.Hex(), 0)), sdkerrors.ErrUnauthorized)

	// Without targets, creation and any contract are allowed and counted.
	f.open(10, unl, unl)
	require.NoError(t, f.send(create))
	require.NoError(t, f.send(f.transfer(capsContractB2.Hex(), 0)))
	c, _ := f.caps()
	require.Equal(t, uint64(8), c.TxRemaining)
}

func TestCappedWindowPrecompilesAndSetCode(t *testing.T) {
	f := newCapsFixture(t)
	bank := evmtypes.BankPrecompileAddress
	staking := evmtypes.StakingPrecompileAddress
	// Value cap set, precompile listed explicitly: allowed (the owner chose it).
	f.open(10, big.NewInt(1e18), unl, common.HexToAddress(bank), f.erc20)
	require.NoError(t, f.send(f.transfer(bank, 0)))
	require.NoError(t, f.send(f.transfer(f.erc20.Hex(), 0)))
	// Value cap set, precompile not listed: refused, both static and dynamic ERC-20.
	err0 := f.send(f.transfer(staking, 0))
	require.ErrorIs(t, err0, sdkerrors.ErrUnauthorized)
	require.Contains(t, err0.Error(), "precompile")
	f.open(10, big.NewInt(1e18), unl)
	require.ErrorIs(t, f.send(f.transfer(bank, 0)), sdkerrors.ErrUnauthorized)
	require.ErrorIs(t, f.send(f.transfer(f.erc20.Hex(), 0)), sdkerrors.ErrUnauthorized)
	// No value cap but a contract list: an unlisted precompile is a contract target, refused.
	f.open(10, unl, unl, capsContractA1)
	require.ErrorIs(t, f.send(f.transfer(staking, 0)), sdkerrors.ErrUnauthorized)
	// No value cap: precompile calls are allowed (and counted).
	f.open(10, unl, unl)
	require.NoError(t, f.send(f.transfer(bank, 0)))

	// EIP-7702 SetCode transactions are refused for a capped sender.
	require.ErrorIs(t, f.send(setCodeMsg(f.user)), sdkerrors.ErrUnauthorized)

	// A registered authority with a capped window may not sign a SetCode
	// authorisation (even a clearing one) carried by someone else's tx.
	userECDSA, err := crypto.ToECDSA(f.secp.Key)
	require.NoError(t, err)
	auth, err := ethtypes.SignSetCode(userECDSA, ethtypes.SetCodeAuthorization{Address: common.Address{}})
	require.NoError(t, err)
	relayer := sdk.AccAddress(bytes.Repeat([]byte{0x77}, 20))
	err = f.send(setCodeMsg(relayer, auth))
	require.ErrorIs(t, err, sdkerrors.ErrUnauthorized)
	require.Contains(t, err.Error(), "capped")
	// With an uncapped open window the clearing authorisation is accepted
	// (unchanged behaviour).
	require.NoError(t, f.pq.SetEVMWindowExpiry(f.ctx, f.user, f.ctx.BlockHeight()+5))
	require.NoError(t, f.send(setCodeMsg(relayer, auth)))
}

func TestCappedWindowPQManagementCalls(t *testing.T) {
	f := newCapsFixture(t)
	pqAddr := evmtypes.PQAuthPrecompileAddress
	// Targets exclude 0x0402 and a value cap is set; the owner can still
	// reopen and close with valid ML-DSA authorisations, without using caps.
	f.open(3, big.NewInt(1e18), unl, common.HexToAddress("0x00000000000000000000000000000000000000a1"))
	before, _ := f.caps()

	t1 := []common.Address{common.HexToAddress("0x00000000000000000000000000000000000000c3")}
	reopen := f.cappedCalldata(0, 5, unl, unl, t1, t1)
	require.NoError(t, f.send(ethCallData(f.user, pqAddr, reopen, 0)))
	after, _ := f.caps()
	require.Equal(t, before.TxRemaining, after.TxRemaining, "management call does not consume caps")

	// Caps stripped from the signed request: rejected in ante.
	stripped := f.cappedCalldata(0, 5, unl, unl, nil, t1)
	require.ErrorIs(t, f.send(ethCallData(f.user, pqAddr, stripped, 0)), sdkerrors.ErrUnauthorized)
	// Replay against another nonce (tx nonce is 0): rejected.
	replay := f.cappedCalldata(3, 5, unl, unl, t1, t1)
	require.ErrorIs(t, f.send(ethCallData(f.user, pqAddr, replay, 0)), sdkerrors.ErrUnauthorized)
	// Garbage close / open (secp256k1 key only): rejected, no caps used.
	garbageClose := exactBytesCalldata(evmtypes.PQAuthCloseEVMWindowSelector, make([]byte, pqauthtypes.MLDSA87SignatureSize))
	require.ErrorIs(t, f.send(ethCallData(f.user, pqAddr, garbageClose, 0)), sdkerrors.ErrUnauthorized)

	closePayload, err := pqauthtypes.CloseEVMWindowSignBytes(f.user, f.ctx.ChainID(), 0, f.evmChain, common.HexToAddress(pqAddr).Bytes())
	require.NoError(t, err)
	closeData := exactBytesCalldata(evmtypes.PQAuthCloseEVMWindowSelector, signMLDSA87(t, f.priv, closePayload))
	require.NoError(t, f.send(ethCallData(f.user, pqAddr, closeData, 0)))
	after2, _ := f.caps()
	require.Equal(t, before.TxRemaining, after2.TxRemaining)

	// Closed window: openEVMWindowCapped and closeEVMWindow are exempt with a
	// valid signature (the precompile does the actual state change).
	_, err = f.pq.CloseEVMWindow(f.ctx, f.user)
	require.NoError(t, err)
	require.False(t, f.pq.IsEVMWindowOpen(f.ctx, f.user))
	require.NoError(t, f.send(ethCallData(f.user, pqAddr, reopen, 0)))
	require.NoError(t, f.send(ethCallData(f.user, pqAddr, closeData, 0)))
	require.ErrorIs(t, f.send(ethCallData(f.user, pqAddr, stripped, 0)), sdkerrors.ErrUnauthorized)
	require.ErrorIs(t, f.send(f.transfer("0x000000000000000000000000000000000000dEaD", 0)), sdkerrors.ErrUnauthorized)
}

func TestCappedWindowCheckTxDeliverTxConsistent(t *testing.T) {
	f := newCapsFixture(t)
	f.open(3, big.NewInt(5*(10+gasCost)), unl)
	dead := "0x000000000000000000000000000000000000dEaD"
	seq := []*evmtypes.MsgEthereumTx{
		f.transfer(dead, 10), f.transfer(dead, 10), f.transfer(dead, 3*(10+gasCost)), f.transfer(dead, 10), f.transfer(dead, 10),
	}
	run := func(ctx sdk.Context) []bool {
		out := make([]bool, len(seq))
		for i, m := range seq {
			cctx, write := ctx.CacheContext()
			_, err := runWindow(f.dec, cctx, msgsTx{msgs: []sdk.Msg{m}})
			out[i] = err == nil
			if err == nil {
				write() // ante writes persist only for accepted txs
			}
		}
		return out
	}
	check, _ := f.ctx.CacheContext()
	deliver, _ := f.ctx.CacheContext()
	a, b := run(check), run(deliver)
	require.Equal(t, a, b)
	require.Equal(t, []bool{true, true, false, true, false}, a, "3rd too expensive, 4th uses last tx, 5th after exhaustion")
}

func TestUncappedWindowUnaffected(t *testing.T) {
	f := newCapsFixture(t)
	require.NoError(t, f.pq.SetEVMWindowExpiry(f.ctx, f.user, f.ctx.BlockHeight()+10))
	for i := 0; i < 20; i++ {
		require.NoError(t, f.send(f.transfer("0x000000000000000000000000000000000000dEaD", 1_000_000)))
	}
	create := evmtypes.NewTx(&evmtypes.EvmTxArgs{Amount: big.NewInt(0), GasLimit: 100000, GasPrice: big.NewInt(1)})
	create.From = f.user.Bytes()
	require.NoError(t, f.send(create))
	require.NoError(t, f.send(f.transfer(evmtypes.BankPrecompileAddress, 0)))
	require.False(t, f.pq.IsEVMWindowCapped(f.ctx, f.user))
}
