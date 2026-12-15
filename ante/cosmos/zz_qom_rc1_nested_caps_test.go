package cosmos

import (
	"fmt"
	"testing"

	"github.com/cosmos/gogoproto/proto"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/cosmos/cosmos-sdk/x/feegrant"

	transfertypes "github.com/cosmos/ibc-go/v11/modules/apps/transfer/types"

	"github.com/cosmos/evm/encoding"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

func coinsN(n int) sdk.Coins {
	cs := make([]sdk.Coin, n)
	for i := range cs {
		cs[i] = sdk.NewInt64Coin(fmt.Sprintf("d%06d", i), 1)
	}
	return sdk.NewCoins(cs...)
}

func anyOf(t *testing.T, m feegrant.FeeAllowanceI) *codectypes.Any {
	t.Helper()
	a, err := codectypes.NewAnyWithValue(m.(proto.Message))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func wrapMsg(t *testing.T, msgs []string, inner feegrant.FeeAllowanceI) *feegrant.AllowedMsgAllowance {
	return &feegrant.AllowedMsgAllowance{AllowedMessages: msgs, Allowance: anyOf(t, inner)}
}

func grantOf(t *testing.T, a feegrant.FeeAllowanceI) *feegrant.MsgGrantAllowance {
	return &feegrant.MsgGrantAllowance{Granter: tGranter.String(), Grantee: tGrantee.String(), Allowance: anyOf(t, a)}
}

// roundTrip encodes the msg and decodes it through the app's interface
// registry, as the ante handler sees a tx from the wire (nested Any values
// are unpacked by the codec, not by the test).
func roundTrip(t *testing.T, m *feegrant.MsgGrantAllowance) *feegrant.MsgGrantAllowance {
	t.Helper()
	cfg := encoding.MakeConfig(9001)
	feegrant.RegisterInterfaces(cfg.InterfaceRegistry)
	cdc := cfg.Codec
	bz, err := cdc.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var out feegrant.MsgGrantAllowance
	if err := cdc.Unmarshal(bz, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

func sendGrant(t *testing.T, limit sdk.Coins, allow []string) *authz.MsgGrant {
	t.Helper()
	g, err := authz.NewMsgGrant(tGranter, tGrantee, &banktypes.SendAuthorization{SpendLimit: limit, AllowList: allow}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func accAddrs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = sdk.AccAddress([]byte(fmt.Sprintf("acc%017d", i))).String()
	}
	return out
}

func transferAllocGrant(t *testing.T, allocs []transfertypes.Allocation) *authz.MsgGrant {
	t.Helper()
	g, err := authz.NewMsgGrant(tGranter, tGrantee, &transfertypes.TransferAuthorization{Allocations: allocs}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func alloc(i int, limit sdk.Coins, allow []string) transfertypes.Allocation {
	return transfertypes.Allocation{SourcePort: "transfer", SourceChannel: fmt.Sprintf("channel-%d", i), SpendLimit: limit, AllowList: allow, AllowedPacketData: []string{"*"}}
}

// RC1: the 256-entry list policy covers every list inside a fee allowance at
// any wrapping depth (including an oversized AllowedMsgAllowance wrapped in a
// one-entry AllowedMsgAllowance), spend
// limit coin lists, bank SendAuthorization lists and every
// TransferAuthorization list. Consensus rule from H3; nothing changes below.
func TestQOMNestedAllowanceAndAuthzListCaps(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	d := NewTransferAuthzLimitDecorator()
	run := func(h int64, check bool, msgs ...sdk.Msg) error {
		_, err := d.AnteHandle(sdk.Context{}.WithBlockHeight(h).WithIsCheckTx(check), fakeProtoTx{msgs: msgs}, false, okNext)
		return err
	}
	basic := &feegrant.BasicAllowance{}
	nestedOversized := roundTrip(t, grantOf(t, wrapMsg(t, []string{"/cosmos.bank.v1beta1.MsgSend"}, wrapMsg(t, msgTypes(350_000), basic))))
	deep := feegrant.FeeAllowanceI(basic)
	for i := 0; i < MaxFeeAllowanceDepth; i++ { // MaxFeeAllowanceDepth wrappers + basic = depth+1 levels
		deep = wrapMsg(t, []string{"/a"}, deep)
	}
	okDeep := feegrant.FeeAllowanceI(basic)
	for i := 0; i < MaxFeeAllowanceDepth-1; i++ {
		okDeep = wrapMsg(t, []string{"/a"}, okDeep)
	}
	big := MaxAuthzListEntries + 1
	execNested := authz.NewMsgExec(tGrantee, []sdk.Msg{nestedOversized})
	bad := map[string]sdk.Msg{
		"nested oversized allowed_messages (wire round trip)": nestedOversized,
		"nested 257 allowed_messages":                         grantOf(t, wrapMsg(t, []string{"/a"}, wrapMsg(t, msgTypes(big), basic))),
		"nested duplicate allowed_messages":                   grantOf(t, wrapMsg(t, []string{"/a"}, wrapMsg(t, []string{"/b", "/b"}, basic))),
		"nested empty allowed_message":                        grantOf(t, wrapMsg(t, []string{"/a"}, wrapMsg(t, []string{""}, basic))),
		"wrapped periodic period_spend_limit 257":             grantOf(t, wrapMsg(t, []string{"/a"}, &feegrant.PeriodicAllowance{PeriodSpendLimit: coinsN(big)})),
		"periodic basic.spend_limit 257":                      grantOf(t, &feegrant.PeriodicAllowance{Basic: feegrant.BasicAllowance{SpendLimit: coinsN(big)}}),
		"periodic period_can_spend 257":                       grantOf(t, &feegrant.PeriodicAllowance{PeriodCanSpend: coinsN(big)}),
		"basic spend_limit 257":                               grantOf(t, &feegrant.BasicAllowance{SpendLimit: coinsN(big)}),
		"wrapped basic spend_limit 257":                       grantOf(t, wrapMsg(t, []string{"/a"}, &feegrant.BasicAllowance{SpendLimit: coinsN(big)})),
		"allowance nested too deep":                           grantOf(t, deep),
		"nested oversized inside MsgExec":                     &execNested,
		"send authorization spend_limit 257":                  sendGrant(t, coinsN(big), nil),
		"send authorization allow_list 257":                   sendGrant(t, coinsN(1), accAddrs(big)),
		"send authorization allow_list duplicate":             sendGrant(t, coinsN(1), []string{accAddrs(1)[0], accAddrs(1)[0]}),
		"transfer authorization 257 allocations": transferAllocGrant(t, func() []transfertypes.Allocation {
			out := make([]transfertypes.Allocation, big)
			for i := range out {
				out[i] = alloc(i, coinsN(1), nil)
			}
			return out
		}()),
		"transfer allocation spend_limit 257": transferAllocGrant(t, []transfertypes.Allocation{alloc(0, coinsN(big), nil)}),
		"transfer allocation allow_list 257":  transferAllocGrant(t, []transfertypes.Allocation{alloc(0, coinsN(1), entries(big))}),
	}
	for name, m := range bad {
		if err := run(capH3-1, false, m); err != nil {
			t.Fatalf("%s: rejected below H3 in DeliverTx: %v", name, err)
		}
		if err := run(capH3-1, true, m); err != nil {
			t.Fatalf("%s: rejected below H3 in CheckTx: %v", name, err)
		}
		if run(capH3, false, m) == nil || run(capH3, true, m) == nil {
			t.Fatalf("%s: accepted at H3", name)
		}
	}
	good := map[string]sdk.Msg{
		"nested 256 allowed_messages":          roundTrip(t, grantOf(t, wrapMsg(t, []string{"/a"}, wrapMsg(t, msgTypes(MaxAuthzListEntries), basic)))),
		"max allowed depth":                    grantOf(t, okDeep),
		"periodic 256 coins":                   grantOf(t, &feegrant.PeriodicAllowance{Basic: feegrant.BasicAllowance{SpendLimit: coinsN(256)}, PeriodSpendLimit: coinsN(256), PeriodCanSpend: coinsN(256)}),
		"plain basic":                          grantOf(t, basic),
		"send authorization 256/256":           sendGrant(t, coinsN(256), accAddrs(256)),
		"transfer 1 allocation, 256 receivers": transferAllocGrant(t, []transfertypes.Allocation{alloc(0, coinsN(256), entries(256))}),
	}
	for name, m := range good {
		if err := run(capH3, false, m); err != nil {
			t.Fatalf("%s: rejected at H3: %v", name, err)
		}
	}
}
