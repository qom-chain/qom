package evmd

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	"cosmossdk.io/collections"
	"cosmossdk.io/math"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmtstate "github.com/cometbft/cometbft/state"

	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	distrkeeper "github.com/cosmos/cosmos-sdk/x/distribution/keeper"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"

	distprecompile "github.com/cosmos/evm/precompiles/distribution"
	govprecompile "github.com/cosmos/evm/precompiles/gov"
	testconstants "github.com/cosmos/evm/testutil/constants"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func TestQOMH5CometBFTHookWired(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	chain := testconstants.ExampleChainID
	_ = Setup(t, chain.ChainID, chain.EVMChainID)
	require.NotNil(t, cmtstate.QOMHardeningV5Active, "CometBFT H5 hook must be wired by evmd")
}

// GHSA-jm8v-28c7-5pf6: 0x0805 gov getTallyResult must not erase live governance
// votes on-chain via either CALL or STATICCALL once H5 is active, including
// through a real StateDB backed by *snapshotmulti.Store followed by StateDB.Commit().
func TestQOMH5Gov0805GetTallyResultPreservesVotes(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h5 int64 = 100
	t.Cleanup(pqauthtypes.SetHardeningV5ActivationHeightForTesting(h5))

	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)

	precompile := govprecompile.NewPrecompile(
		govkeeper.NewMsgServerImpl(&app.GovKeeper),
		govkeeper.NewQueryServer(&app.GovKeeper),
		app.BankKeeper,
		app.AppCodec(),
		app.AccountKeeper.AddressCodec(),
	)

	seedProposalWithVote := func(ctx sdk.Context, propID uint64, voter sdk.AccAddress) {
		now := ctx.BlockTime()
		end := now.Add(24 * time.Hour)
		prop := govv1.Proposal{
			Id:              propID,
			Status:          govv1.StatusVotingPeriod,
			SubmitTime:      &now,
			VotingStartTime: &now,
			VotingEndTime:   &end,
		}
		require.NoError(t, app.GovKeeper.Proposals.Set(ctx, propID, prop))
		vote := govv1.NewVote(propID, voter, govv1.NewNonSplitVoteOption(govv1.OptionYes), "")
		require.NoError(t, app.GovKeeper.Votes.Set(ctx, collections.Join(propID, voter), vote))
	}

	voter := sdk.AccAddress(common.HexToAddress("0x0000000000000000000000000000000000001234").Bytes())
	caller := common.HexToAddress("0x0000000000000000000000000000000000005678")

	// Execute through a real StateDB (whose GetCacheContext() is backed by *snapshotmulti.Store)
	// and commit StateDB — mirroring live EVM transaction execution.
	callGetTallyViaStateDB := func(ctx sdk.Context, propID uint64, readOnly bool) {
		sDB := statedb.New(ctx, app.EVMKeeper, statedb.NewEmptyTxConfig())
		cacheCtx, err := sDB.GetCacheContext()
		require.NoError(t, err)
		input, err := precompile.Pack(govprecompile.GetTallyResultMethod, propID)
		require.NoError(t, err)
		contract := vm.NewContract(caller, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
		contract.Input = input
		bz, err := precompile.Execute(cacheCtx, sDB, contract, readOnly)
		require.NoError(t, err)
		require.NotEmpty(t, bz)
		require.NoError(t, sDB.Commit())
	}

	// Pre-H5 (height 99): reproduces the unpatched bug where getTallyResult deletes votes.
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1, Time: time.Now().UTC()})
	seedProposalWithVote(preCtx, 1, voter)
	callGetTallyViaStateDB(preCtx, 1, true)
	_, err := app.GovKeeper.Votes.Get(preCtx, collections.Join(uint64(1), voter))
	require.Error(t, err, "pre-H5 legacy behavior deletes the vote during getTallyResult")

	// Post-H5 (height 100): both CALL (readOnly=false) and STATICCALL (readOnly=true)
	// preserve live votes even after StateDB.Commit() on *snapshotmulti.Store.
	postCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5, Time: time.Now().UTC()})
	seedProposalWithVote(postCtx, 2, voter)

	callGetTallyViaStateDB(postCtx, 2, false) // CALL
	gotVote, err := app.GovKeeper.Votes.Get(postCtx, collections.Join(uint64(2), voter))
	require.NoError(t, err, "post-H5 CALL to getTallyResult must preserve live votes after StateDB.Commit()")
	require.Equal(t, voter.String(), gotVote.Voter)

	callGetTallyViaStateDB(postCtx, 2, true) // STATICCALL
	gotVote, err = app.GovKeeper.Votes.Get(postCtx, collections.Join(uint64(2), voter))
	require.NoError(t, err, "post-H5 STATICCALL to getTallyResult must preserve live votes after StateDB.Commit()")
	require.Equal(t, voter.String(), gotVote.Voter)
}

// Bonus finding (0x0801 distribution precompile): delegationRewards and
// delegationTotalRewards must not mutate live ValidatorCurrentRewards.Period
// once H5 is active, including through a real StateDB (*snapshotmulti.Store) + Commit().
func TestQOMH5Distribution0801QueriesDoNotMutatePeriod(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h5 int64 = 100
	t.Cleanup(pqauthtypes.SetHardeningV5ActivationHeightForTesting(h5))

	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)

	precompile := distprecompile.NewPrecompile(
		app.DistrKeeper,
		distrkeeper.NewMsgServerImpl(app.DistrKeeper),
		distrkeeper.NewQuerier(app.DistrKeeper),
		app.StakingKeeper,
		app.BankKeeper,
		app.AccountKeeper.AddressCodec(),
	)

	ctx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5, Time: time.Now().UTC()})
	vals, err := app.StakingKeeper.GetAllValidators(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, vals)
	valAddr, err := sdk.ValAddressFromBech32(vals[0].OperatorAddress)
	require.NoError(t, err)

	dels, err := app.StakingKeeper.GetValidatorDelegations(ctx, valAddr)
	require.NoError(t, err)
	require.NotEmpty(t, dels)
	delAddr, err := sdk.AccAddressFromBech32(dels[0].DelegatorAddress)
	require.NoError(t, err)
	delEth := common.BytesToAddress(delAddr.Bytes())

	curBefore, err := app.DistrKeeper.GetValidatorCurrentRewards(ctx, valAddr)
	require.NoError(t, err)

	execViaStateDB := func(runCtx sdk.Context, input []byte, readOnly bool) {
		sDB := statedb.New(runCtx, app.EVMKeeper, statedb.NewEmptyTxConfig())
		cacheCtx, err := sDB.GetCacheContext()
		require.NoError(t, err)
		c := vm.NewContract(delEth, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
		c.Input = input
		_, err = precompile.Execute(cacheCtx, sDB, c, readOnly)
		require.NoError(t, err)
		require.NoError(t, sDB.Commit())
	}

	// Post-H5: CALL and STATICCALL to delegationRewards & delegationTotalRewards must not increment Period.
	for _, readOnly := range []bool{false, true} {
		in1, err := precompile.Pack(distprecompile.DelegationRewardsMethod, delEth, vals[0].OperatorAddress)
		require.NoError(t, err)
		execViaStateDB(ctx, in1, readOnly)

		in2, err := precompile.Pack(distprecompile.DelegationTotalRewardsMethod, delEth)
		require.NoError(t, err)
		execViaStateDB(ctx, in2, readOnly)
	}

	curAfter, err := app.DistrKeeper.GetValidatorCurrentRewards(ctx, valAddr)
	require.NoError(t, err)
	require.Equal(t, curBefore.Period, curAfter.Period, "post-H5 0x0801 queries must not mutate validator period after StateDB.Commit()")

	// Pre-H5: confirm legacy behavior increments Period (proving the bug existed and is height-gated).
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1, Time: time.Now().UTC()})
	inPre, err := precompile.Pack(distprecompile.DelegationRewardsMethod, delEth, vals[0].OperatorAddress)
	require.NoError(t, err)
	execViaStateDB(preCtx, inPre, true)
	curPreAfter, err := app.DistrKeeper.GetValidatorCurrentRewards(preCtx, valAddr)
	require.NoError(t, err)
	require.Greater(t, curPreAfter.Period, curBefore.Period, "pre-H5 legacy 0x0801 query increments validator period")
	_ = distrtypes.ModuleName
}

// GHSA-r2rq-4qfm-5rqc: DeleteAccount burns remaining EVM balance via x/bank
// post-H5 so TotalSupply stays consistent with the sum of account balances.
func TestQOMH5DeleteAccountBurnsSupply(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h5 int64 = 100
	t.Cleanup(pqauthtypes.SetHardeningV5ActivationHeightForTesting(h5))

	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	denom := evmtypes.GetEVMCoinExtendedDenom()

	fundContract := func(ctx sdk.Context, ethAddr common.Address, amt int64) {
		accAddr := sdk.AccAddress(ethAddr.Bytes())
		acct := app.AccountKeeper.NewAccountWithAddress(ctx, accAddr)
		app.AccountKeeper.SetAccount(ctx, acct)
		codeHash := common.HexToHash("0x1111111111111111111111111111111111111111111111111111111111111111").Bytes()
		app.EVMKeeper.SetCode(ctx, codeHash, []byte{0x60, 0x00})
		app.EVMKeeper.SetCodeHash(ctx, ethAddr.Bytes(), codeHash)
		coins := sdk.NewCoins(sdk.NewCoin(denom, math.NewInt(amt)))
		require.NoError(t, app.BankKeeper.MintCoins(ctx, evmtypes.ModuleName, coins))
		require.NoError(t, app.BankKeeper.SendCoinsFromModuleToAccount(ctx, evmtypes.ModuleName, accAddr, coins))
	}

	// Pre-H5: legacy UncheckedSetBalance leaves TotalSupply inflated.
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1})
	cPre := common.HexToAddress("0x000000000000000000000000000000000000c001")
	fundContract(preCtx, cPre, 5000)
	supplyBeforePre := app.BankKeeper.GetSupply(preCtx, denom).Amount
	require.NoError(t, app.EVMKeeper.DeleteAccount(preCtx, cPre))
	supplyAfterPre := app.BankKeeper.GetSupply(preCtx, denom).Amount
	require.Equal(t, supplyBeforePre, supplyAfterPre, "pre-H5 legacy DeleteAccount leaves TotalSupply unchanged")

	// Post-H5: DeleteAccount burns the contract's remaining balance via x/bank.
	postCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5})
	cPost := common.HexToAddress("0x000000000000000000000000000000000000c002")
	fundContract(postCtx, cPost, 7777)
	supplyBeforePost := app.BankKeeper.GetSupply(postCtx, denom).Amount
	require.NoError(t, app.EVMKeeper.DeleteAccount(postCtx, cPost))
	supplyAfterPost := app.BankKeeper.GetSupply(postCtx, denom).Amount
	require.Equal(t, supplyBeforePost.Sub(math.NewInt(7777)), supplyAfterPost, "post-H5 DeleteAccount must decrement TotalSupply by burned balance")
	require.True(t, app.BankKeeper.GetBalance(postCtx, sdk.AccAddress(cPost.Bytes()), denom).IsZero())
}

// GHSA-r2rq-4qfm-5rqc (EIP-6780 same-tx CREATE + SELFDESTRUCT):
// Verifies via real EVM execution + StateDB.Commit() that:
//  1. Post-H5 same-tx CREATE + SELFDESTRUCT(this) burns destroyed balance so TotalSupply == sum(balances).
//  2. Post-H5 same-tx CREATE + SELFDESTRUCT(other) transfers to other with TotalSupply unchanged and 0 drift.
//  3. Post-H5 reverting inner CREATE + SELFDESTRUCT(this) burns 0 supply and keeps 0 drift.
//  4. Pre-H5 same-tx CREATE + SELFDESTRUCT(this) preserves legacy behavior (+1e18 supply drift).
func TestQOMH5SameTxSelfDestruct6780SupplyInvariant(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h5 int64 = 100
	t.Cleanup(pqauthtypes.SetHardeningV5ActivationHeightForTesting(h5))

	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	denom := evmtypes.GetEVMCoinExtendedDenom()

	oneQOMX := new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
	tenQOMX := new(big.Int).Mul(big.NewInt(10), oneQOMX)

	sumAllBalances := func(ctx sdk.Context) math.Int {
		sum := math.ZeroInt()
		app.BankKeeper.IterateAllBalances(ctx, func(_ sdk.AccAddress, coin sdk.Coin) bool {
			if coin.Denom == denom {
				sum = sum.Add(coin.Amount)
			}
			return false
		})
		return sum
	}

	fundAccount := func(ctx sdk.Context, ethAddr common.Address, amt *big.Int) {
		accAddr := sdk.AccAddress(ethAddr.Bytes())
		if app.AccountKeeper.GetAccount(ctx, accAddr) == nil {
			app.AccountKeeper.SetAccount(ctx, app.AccountKeeper.NewAccountWithAddress(ctx, accAddr))
		}
		coins := sdk.NewCoins(sdk.NewCoin(denom, math.NewIntFromBigInt(amt)))
		require.NoError(t, app.BankKeeper.MintCoins(ctx, evmtypes.ModuleName, coins))
		require.NoError(t, app.BankKeeper.SendCoinsFromModuleToAccount(ctx, evmtypes.ModuleName, accAddr, coins))
	}

	runCreate := func(ctx sdk.Context, sender common.Address, initCode []byte, value *big.Int, revertInner bool) {
		sDB := statedb.New(ctx, app.EVMKeeper, statedb.NewEmptyTxConfig())
		cfg, err := app.EVMKeeper.EVMConfig(ctx, ctx.BlockHeader().ProposerAddress)
		require.NoError(t, err)
		msg := core.Message{
			From:     sender,
			Value:    value,
			GasLimit: 500_000,
			GasPrice: big.NewInt(0),
			Data:     initCode,
		}
		evm := app.EVMKeeper.NewEVM(ctx, msg, cfg, nil, sDB)
		snap := sDB.Snapshot()
		_, _, _, err = evm.Create(sender, initCode, 500_000, uint256.MustFromBig(value))
		require.NoError(t, err)
		if revertInner {
			sDB.RevertToSnapshot(snap)
		}
		require.NoError(t, sDB.Commit())
	}

	// Initcode 0x30ff: ADDRESS; SELFDESTRUCT (self-destruct to self)
	selfDestructSelfCode := []byte{0x30, 0xff}

	// 1. Post-H5: same-tx CREATE + SELFDESTRUCT(this) with 1 QOMX -> 0 supply drift
	postCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5, Time: time.Now().UTC()})
	sender1 := common.HexToAddress("0x000000000000000000000000000000000000d001")
	fundAccount(postCtx, sender1, tenQOMX)
	supplyBefore := app.BankKeeper.GetSupply(postCtx, denom).Amount
	require.Equal(t, supplyBefore, sumAllBalances(postCtx), "baseline supply must equal sum(balances)")

	runCreate(postCtx, sender1, selfDestructSelfCode, oneQOMX, false)

	supplyAfter := app.BankKeeper.GetSupply(postCtx, denom).Amount
	sumAfter := sumAllBalances(postCtx)
	require.Equal(t, supplyBefore.Sub(math.NewIntFromBigInt(oneQOMX)), supplyAfter,
		"post-H5 same-tx CREATE+SELFDESTRUCT(this) must decrement TotalSupply by 1 QOMX")
	require.Equal(t, supplyAfter, sumAfter,
		"post-H5 same-tx CREATE+SELFDESTRUCT(this) must leave TotalSupply == sum(balances) (0 drift)")

	// 2. Post-H5: same-tx CREATE + SELFDESTRUCT(other) with 1 QOMX -> other receives 1 QOMX, TotalSupply unchanged
	other := common.HexToAddress("0x000000000000000000000000000000000000d002")
	// PUSH20 <other>; SELFDESTRUCT
	selfDestructOtherCode := append([]byte{0x73}, other.Bytes()...)
	selfDestructOtherCode = append(selfDestructOtherCode, 0xff)

	supplyBeforeOther := app.BankKeeper.GetSupply(postCtx, denom).Amount
	runCreate(postCtx, sender1, selfDestructOtherCode, oneQOMX, false)

	require.Equal(t, math.NewIntFromBigInt(oneQOMX), app.BankKeeper.GetBalance(postCtx, sdk.AccAddress(other.Bytes()), denom).Amount)
	require.Equal(t, supplyBeforeOther, app.BankKeeper.GetSupply(postCtx, denom).Amount,
		"SELFDESTRUCT(other) must not burn TotalSupply")
	require.Equal(t, supplyBeforeOther, sumAllBalances(postCtx),
		"SELFDESTRUCT(other) must keep TotalSupply == sum(balances)")

	// 3. Post-H5: reverting inner CREATE + SELFDESTRUCT(this) -> 0 burned, sender keeps balance
	supplyBeforeRevert := app.BankKeeper.GetSupply(postCtx, denom).Amount
	senderBalBeforeRevert := app.BankKeeper.GetBalance(postCtx, sdk.AccAddress(sender1.Bytes()), denom).Amount
	runCreate(postCtx, sender1, selfDestructSelfCode, oneQOMX, true)

	require.Equal(t, senderBalBeforeRevert, app.BankKeeper.GetBalance(postCtx, sdk.AccAddress(sender1.Bytes()), denom).Amount)
	require.Equal(t, supplyBeforeRevert, app.BankKeeper.GetSupply(postCtx, denom).Amount,
		"reverted CREATE+SELFDESTRUCT(this) must not burn TotalSupply")
	require.Equal(t, supplyBeforeRevert, sumAllBalances(postCtx),
		"reverted CREATE+SELFDESTRUCT(this) must keep TotalSupply == sum(balances)")

	// 4. Pre-H5 (height 99): legacy behavior leaves +1 QOMX supply drift (proving height-gate)
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1, Time: time.Now().UTC()})
	senderPre := common.HexToAddress("0x000000000000000000000000000000000000d003")
	fundAccount(preCtx, senderPre, tenQOMX)
	supplyBeforePre := app.BankKeeper.GetSupply(preCtx, denom).Amount
	runCreate(preCtx, senderPre, selfDestructSelfCode, oneQOMX, false)

	require.Equal(t, supplyBeforePre, app.BankKeeper.GetSupply(preCtx, denom).Amount,
		"pre-H5 legacy same-tx CREATE+SELFDESTRUCT(this) leaves TotalSupply unchanged")
	require.Equal(t, math.NewIntFromBigInt(oneQOMX), supplyBeforePre.Sub(sumAllBalances(preCtx)),
		"pre-H5 legacy behavior reproduces the +1 QOMX supply drift")
}

// GHSA-m8j9-7x4m-73vw: SetAccount and SetBalanceWithLocked must reject
// registered module addresses even when unmaterialized in x/auth post-H5.
func TestQOMH5UnmaterializedModuleAccountGuard(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h5 int64 = 100
	t.Cleanup(pqauthtypes.SetHardeningV5ActivationHeightForTesting(h5))
	t.Cleanup(pqauthtypes.SetUpstreamFixesActivationHeightForTesting(1))

	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	postCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5})

	// Pick a registered module address and ensure it is unmaterialized in x/auth.
	modAddr := app.AccountKeeper.GetModuleAddress(authtypes.FeeCollectorName)
	require.NotEmpty(t, modAddr)
	if existing := app.AccountKeeper.GetAccount(postCtx, modAddr); existing != nil {
		app.AccountKeeper.RemoveAccount(postCtx, existing)
	}
	require.Nil(t, app.AccountKeeper.GetAccount(postCtx, modAddr))

	modEth := common.BytesToAddress(modAddr.Bytes())

	// SetAccount with 0 balance change must be rejected and must NOT materialize a BaseAccount.
	err := app.EVMKeeper.SetAccount(postCtx, modEth, statedb.Account{
		Nonce:   0,
		Balance: uint256.NewInt(0),
	})
	require.Error(t, err, "post-H5 SetAccount on unmaterialized module address must fail")
	require.Nil(t, app.AccountKeeper.GetAccount(postCtx, modAddr), "unmaterialized module address must remain nil")

	// SetBalanceWithLocked with 0 balance change must also be rejected.
	err = app.EVMKeeper.SetBalanceWithLocked(postCtx, modEth, uint256.NewInt(0), big.NewInt(0))
	require.Error(t, err, "post-H5 SetBalanceWithLocked on unmaterialized module address must fail")
}
