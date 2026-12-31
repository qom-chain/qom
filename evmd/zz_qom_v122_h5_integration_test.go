package evmd

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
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
// votes on-chain via either CALL or STATICCALL once H5 is active.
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

	callGetTally := func(ctx sdk.Context, propID uint64, readOnly bool) {
		input, err := precompile.Pack(govprecompile.GetTallyResultMethod, propID)
		require.NoError(t, err)
		contract := vm.NewContract(caller, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
		contract.Input = input
		bz, err := precompile.Execute(ctx, nil, contract, readOnly)
		require.NoError(t, err)
		require.NotEmpty(t, bz)
	}

	// Pre-H5 (height 99): reproduces the unpatched bug where getTallyResult deletes votes.
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1, Time: time.Now().UTC()})
	seedProposalWithVote(preCtx, 1, voter)
	callGetTally(preCtx, 1, true)
	_, err := app.GovKeeper.Votes.Get(preCtx, collections.Join(uint64(1), voter))
	require.Error(t, err, "pre-H5 legacy behavior deletes the vote during getTallyResult")

	// Post-H5 (height 100): both CALL (readOnly=false) and STATICCALL (readOnly=true) preserve votes.
	postCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5, Time: time.Now().UTC()})
	seedProposalWithVote(postCtx, 2, voter)

	callGetTally(postCtx, 2, false) // CALL
	gotVote, err := app.GovKeeper.Votes.Get(postCtx, collections.Join(uint64(2), voter))
	require.NoError(t, err, "post-H5 CALL to getTallyResult must preserve live votes")
	require.Equal(t, voter.String(), gotVote.Voter)

	callGetTally(postCtx, 2, true) // STATICCALL
	gotVote, err = app.GovKeeper.Votes.Get(postCtx, collections.Join(uint64(2), voter))
	require.NoError(t, err, "post-H5 STATICCALL to getTallyResult must preserve live votes")
	require.Equal(t, voter.String(), gotVote.Voter)
}

// Bonus finding (0x0801 distribution precompile): delegationRewards and
// delegationTotalRewards must not mutate live ValidatorCurrentRewards.Period
// once H5 is active.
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

	// Ensure validator current rewards exists
	curBefore, err := app.DistrKeeper.GetValidatorCurrentRewards(ctx, valAddr)
	require.NoError(t, err)

	// Post-H5: CALL and STATICCALL to delegationRewards & delegationTotalRewards must not increment Period.
	for _, readOnly := range []bool{false, true} {
		in1, err := precompile.Pack(distprecompile.DelegationRewardsMethod, delEth, vals[0].OperatorAddress)
		require.NoError(t, err)
		c1 := vm.NewContract(delEth, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
		c1.Input = in1
		_, err = precompile.Execute(ctx, nil, c1, readOnly)
		require.NoError(t, err)

		in2, err := precompile.Pack(distprecompile.DelegationTotalRewardsMethod, delEth)
		require.NoError(t, err)
		c2 := vm.NewContract(delEth, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
		c2.Input = in2
		_, err = precompile.Execute(ctx, nil, c2, readOnly)
		require.NoError(t, err)
	}

	curAfter, err := app.DistrKeeper.GetValidatorCurrentRewards(ctx, valAddr)
	require.NoError(t, err)
	require.Equal(t, curBefore.Period, curAfter.Period, "post-H5 0x0801 queries must not mutate validator period")

	// Pre-H5: confirm legacy behavior increments Period (proving the bug existed and is height-gated).
	preCtx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h5 - 1, Time: time.Now().UTC()})
	inPre, err := precompile.Pack(distprecompile.DelegationRewardsMethod, delEth, vals[0].OperatorAddress)
	require.NoError(t, err)
	cPre := vm.NewContract(delEth, precompile.Address(), uint256.NewInt(0), 1_000_000, nil)
	cPre.Input = inPre
	_, err = precompile.Execute(preCtx, nil, cPre, true)
	require.NoError(t, err)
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
