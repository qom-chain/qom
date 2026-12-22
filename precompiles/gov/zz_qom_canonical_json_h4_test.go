package gov

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	evmaddress "github.com/cosmos/evm/encoding/address"
	cmn "github.com/cosmos/evm/precompiles/common"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	authztypes "github.com/cosmos/cosmos-sdk/x/authz"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

func TestQOMCanonicalProposalJSON(t *testing.T) {
	registry := codectypes.NewInterfaceRegistry()
	authztypes.RegisterInterfaces(registry)
	stakingtypes.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)
	addrCodec := evmaddress.NewEvmCodec(sdk.GetConfig().GetBech32AccountAddrPrefix())

	proposer := common.HexToAddress("0x1234567890123456789012345678901234567890")
	proposerStr, err := addrCodec.BytesToString(proposer.Bytes())
	require.NoError(t, err)

	stakeAuth, err := stakingtypes.NewStakeAuthorization(
		[]sdk.ValAddress{sdk.ValAddress(proposer.Bytes())},
		nil,
		stakingtypes.AuthorizationType_AUTHORIZATION_TYPE_DELEGATE,
		nil,
	)
	require.NoError(t, err)
	grant := &authztypes.MsgGrant{
		Granter: proposerStr,
		Grantee: proposerStr,
		Grant: authztypes.Grant{
			Authorization: mustAny(t, cdc, stakeAuth),
		},
	}
	canon, err := cdc.MarshalInterfaceJSON(grant)
	require.NoError(t, err)

	// Ambiguous oneof: both allow_list and deny_list present.
	var raw map[string]any
	require.NoError(t, json.Unmarshal(canon, &raw))
	grantObj, _ := raw["grant"].(map[string]any)
	authObj, _ := grantObj["authorization"].(map[string]any)
	require.NotNil(t, authObj)
	authObj["deny_list"] = map[string]any{"address": []string{proposerStr}}
	ambiguous, err := json.Marshal(raw)
	require.NoError(t, err)

	blob := func(msg []byte) []byte {
		out, err := json.Marshal(map[string]any{
			"messages": []json.RawMessage{msg},
			"metadata": "",
			"title":    "t",
			"summary":  "s",
		})
		require.NoError(t, err)
		return out
	}
	coins := []cmn.Coin{{Denom: "stake", Amount: big.NewInt(1)}}
	args := func(msg []byte) []interface{} {
		return []interface{}{proposer, blob(msg), coins}
	}

	_, _, err = newMsgSubmitProposal(args(canon), cdc, addrCodec, false)
	require.NoError(t, err)

	_, _, err = newMsgSubmitProposal(args(canon), cdc, addrCodec, true)
	require.NoError(t, err)

	_, _, err = newMsgSubmitProposal(args(ambiguous), cdc, addrCodec, true)
	require.Error(t, err)

	_ = authtypes.ModuleName
}

func mustAny(t *testing.T, cdc codec.Codec, msg sdk.Msg) *codectypes.Any {
	t.Helper()
	anyVal, err := codectypes.NewAnyWithValue(msg)
	require.NoError(t, err)
	return anyVal
}
