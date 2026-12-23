package common_test

import (
	"math/big"
	"testing"

	ethcommon "github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/common"
	"github.com/cosmos/evm/precompiles/ics02"
	"github.com/cosmos/evm/precompiles/ics20"
	"github.com/cosmos/evm/precompiles/staking"
)

func TestQOMCanonicalStaticCompositeABI(t *testing.T) {
	transfer := ics20.ABI.Methods["transfer"]
	packed, err := transfer.Inputs.Pack(
		"transfer",
		"channel-0",
		"uqom",
		big.NewInt(1),
		ethcommon.HexToAddress("0x0000000000000000000000000000000000000001"),
		"qom1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a",
		struct {
			RevisionNumber uint64
			RevisionHeight uint64
		}{1, 10},
		uint64(0),
		"",
	)
	require.NoError(t, err)
	require.NoError(t, common.CheckABIInputSize(transfer.Inputs, packed))

	membership := ics02.ABI.Methods["verifyMembership"]
	packed, err = membership.Inputs.Pack(
		"07-tendermint-0",
		[]byte{0x01},
		struct {
			RevisionNumber uint64
			RevisionHeight uint64
		}{1, 10},
		[][]byte{[]byte("key")},
		[]byte("value"),
	)
	require.NoError(t, err)
	require.NoError(t, common.CheckABIInputSize(membership.Inputs, packed))

	nonMembership := ics02.ABI.Methods["verifyNonMembership"]
	packed, err = nonMembership.Inputs.Pack(
		"07-tendermint-0",
		[]byte{0x01},
		struct {
			RevisionNumber uint64
			RevisionHeight uint64
		}{1, 10},
		[][]byte{[]byte("key")},
	)
	require.NoError(t, err)
	require.NoError(t, common.CheckABIInputSize(nonMembership.Inputs, packed))

	create := staking.ABI.Methods["createValidator"]
	packed, err = create.Inputs.Pack(
		struct {
			Moniker         string
			Identity        string
			Website         string
			SecurityContact string
			Details         string
		}{"m", "i", "w", "s", "d"},
		struct {
			Rate          *big.Int
			MaxRate       *big.Int
			MaxChangeRate *big.Int
		}{big.NewInt(1), big.NewInt(2), big.NewInt(1)},
		big.NewInt(1),
		ethcommon.HexToAddress("0x0000000000000000000000000000000000000002"),
		"pubkey",
		big.NewInt(1),
	)
	require.NoError(t, err)
	require.NoError(t, common.CheckABIInputSize(create.Inputs, packed))
}

func TestQOMAliasedDynamicABIStillRejected(t *testing.T) {
	method := ics20.ABI.Methods["transfer"]
	packed, err := method.Inputs.Pack(
		"transfer",
		"channel-0",
		"uqom",
		big.NewInt(1),
		ethcommon.HexToAddress("0x0000000000000000000000000000000000000001"),
		"qom1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a",
		struct {
			RevisionNumber uint64
			RevisionHeight uint64
		}{1, 10},
		uint64(0),
		"memo",
	)
	require.NoError(t, err)
	// Point the memo offset at the receiver string so the decoder would
	// materialize overlapping dynamic bytes.
	require.Greater(t, len(packed), 32*10)
	copy(packed[32*9:32*10], packed[32*5:32*6])
	require.Error(t, common.CheckABIInputSize(method.Inputs, packed))
}
