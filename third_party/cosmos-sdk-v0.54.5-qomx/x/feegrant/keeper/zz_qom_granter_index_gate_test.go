package keeper_test

import (
	"context"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/feegrant"
	"github.com/cosmos/cosmos-sdk/x/feegrant/keeper"
)

func (suite *KeeperTestSuite) qomGrantees(granter sdk.AccAddress) []string {
	var out []string
	suite.Require().NoError(suite.feegrantKeeper.IterateGranteesByGranter(suite.ctx, granter, func(g sdk.AccAddress) (bool, error) {
		out = append(out, g.String())
		return false, nil
	}))
	return out
}

// QOM-SEC-A: the granter index is written only while GranterIndexActive
// (H3 and later); before that the store matches v1.1.0 exactly. The one-off
// backfill indexes allowances created before activation, and grant/revoke
// keep it in sync afterwards.
func (suite *KeeperTestSuite) TestQOMGranterIndexGate() {
	prev := keeper.GranterIndexActive
	defer func() { keeper.GranterIndexActive = prev }()
	granter, g1, g2 := suite.addrs[10], suite.addrs[11], suite.addrs[12]
	allowance := &feegrant.BasicAllowance{SpendLimit: suite.atom}

	keeper.GranterIndexActive = nil
	suite.Require().NoError(suite.feegrantKeeper.GrantAllowance(suite.ctx, granter, g1, allowance))
	suite.Require().Empty(suite.qomGrantees(granter), "no index writes before activation")

	keeper.GranterIndexActive = func(context.Context) bool { return true }
	suite.Require().Empty(suite.qomGrantees(granter))
	suite.Require().NoError(suite.feegrantKeeper.BackfillGranterIndex(suite.ctx))
	suite.Require().Equal([]string{g1.String()}, suite.qomGrantees(granter))

	suite.Require().NoError(suite.feegrantKeeper.GrantAllowance(suite.ctx, granter, g2, allowance))
	suite.Require().ElementsMatch([]string{g1.String(), g2.String()}, suite.qomGrantees(granter))

	_, err := suite.msgSrvr.RevokeAllowance(suite.ctx, &feegrant.MsgRevokeAllowance{Granter: granter.String(), Grantee: g1.String()})
	suite.Require().NoError(err)
	suite.Require().Equal([]string{g2.String()}, suite.qomGrantees(granter))
}
