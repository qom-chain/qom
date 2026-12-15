package cosmos

import (
	"fmt"
	"testing"

	protov2 "google.golang.org/protobuf/proto"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/tx"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	"github.com/cosmos/cosmos-sdk/x/authz"

	transfertypes "github.com/cosmos/ibc-go/v11/modules/apps/transfer/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

type fakeProtoTx struct {
	ptx  *tx.Tx
	msgs []sdk.Msg
}

func (f fakeProtoTx) GetMsgs() []sdk.Msg                    { return f.msgs }
func (f fakeProtoTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }
func (f fakeProtoTx) GetProtoTx() *tx.Tx                    { return f.ptx }

func okNext(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return ctx, nil }

func single(m signing.SignMode) *tx.ModeInfo {
	return &tx.ModeInfo{Sum: &tx.ModeInfo_Single_{Single: &tx.ModeInfo_Single{Mode: m}}}
}

func multi(children ...*tx.ModeInfo) *tx.ModeInfo {
	return &tx.ModeInfo{Sum: &tx.ModeInfo_Multi_{Multi: &tx.ModeInfo_Multi{ModeInfos: children}}}
}

func withModes(mis ...*tx.ModeInfo) fakeProtoTx {
	ai := &tx.AuthInfo{}
	for _, mi := range mis {
		ai.SignerInfos = append(ai.SignerInfos, &tx.SignerInfo{ModeInfo: mi})
	}
	return fakeProtoTx{ptx: &tx.Tx{AuthInfo: ai}}
}

// 44: TEXTUAL refused in CheckTx/ReCheckTx/simulate at any height and in
// DeliverTx from H3; DIRECT and LEGACY_AMINO_JSON untouched.
func TestQOMTextualSignModeDecorator(t *testing.T) {
	const h3 = 100
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(h3)()
	d := NewTextualSignModeDecorator()
	textual := withModes(single(signing.SignMode_SIGN_MODE_DIRECT), single(signing.SignMode_SIGN_MODE_TEXTUAL))
	nested := withModes(multi(single(signing.SignMode_SIGN_MODE_LEGACY_AMINO_JSON), multi(single(signing.SignMode_SIGN_MODE_TEXTUAL))))
	direct := withModes(single(signing.SignMode_SIGN_MODE_DIRECT), multi(single(signing.SignMode_SIGN_MODE_LEGACY_AMINO_JSON)))
	cases := []struct {
		name     string
		ctx      sdk.Context
		sim      bool
		tx       fakeProtoTx
		rejected bool
	}{
		{"deliver H3-1 textual", sdk.Context{}.WithBlockHeight(h3 - 1), false, textual, false},
		{"deliver H3 textual", sdk.Context{}.WithBlockHeight(h3), false, textual, true},
		{"deliver H3 nested textual", sdk.Context{}.WithBlockHeight(h3), false, nested, true},
		{"checktx H3-1 textual", sdk.Context{}.WithBlockHeight(h3 - 1).WithIsCheckTx(true), false, textual, true},
		{"recheck H3-1 nested", sdk.Context{}.WithBlockHeight(1).WithIsReCheckTx(true), false, nested, true},
		{"simulate H3-1 textual", sdk.Context{}.WithBlockHeight(1), true, textual, true},
		{"deliver H3 direct/amino", sdk.Context{}.WithBlockHeight(h3), false, direct, false},
		{"checktx direct/amino", sdk.Context{}.WithBlockHeight(1).WithIsCheckTx(true), false, direct, false},
	}
	for _, c := range cases {
		_, err := d.AnteHandle(c.ctx, c.tx, c.sim, okNext)
		if (err != nil) != c.rejected {
			t.Fatalf("%s: err=%v want rejected=%v", c.name, err, c.rejected)
		}
	}
}

func transferGrant(t *testing.T, entries []string) *authz.MsgGrant {
	t.Helper()
	ta := &transfertypes.TransferAuthorization{Allocations: []transfertypes.Allocation{{
		SourcePort: "transfer", SourceChannel: "channel-0",
		SpendLimit: sdk.NewCoins(sdk.NewInt64Coin("aqomx", 1)), AllowedPacketData: entries,
	}}}
	g, err := authz.NewMsgGrant(sdk.AccAddress("granter_____________"), sdk.AccAddress("grantee_____________"), ta, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func entries(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("m%d", i)
	}
	return out
}

// 45: TransferAuthorization allow-list cap and duplicate check, from H3.
func TestQOMTransferAuthzLimitDecorator(t *testing.T) {
	const h3 = 100
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(h3)()
	d := NewTransferAuthzLimitDecorator()
	big := transferGrant(t, entries(MaxTransferAuthzAllowedPacketData+1))
	dup := transferGrant(t, []string{"a", "b", "a"})
	okg := transferGrant(t, entries(MaxTransferAuthzAllowedPacketData))
	exec := authz.NewMsgExec(sdk.AccAddress("grantee_____________"), []sdk.Msg{big})
	run := func(h int64, check bool, msgs ...sdk.Msg) error {
		_, err := d.AnteHandle(sdk.Context{}.WithBlockHeight(h).WithIsCheckTx(check), fakeProtoTx{msgs: msgs}, false, okNext)
		return err
	}
	if run(h3-1, false, big) != nil || run(h3-1, true, big) != nil || run(h3-1, false, dup) != nil {
		t.Fatal("below H3 nothing is rejected (mempool never stricter than the next block)")
	}
	if run(h3, false, big) == nil || run(h3, true, big) == nil {
		t.Fatal("257 entries must be rejected from H3")
	}
	if run(h3, false, dup) == nil {
		t.Fatal("duplicates must be rejected from H3")
	}
	if run(h3, false, &exec) == nil {
		t.Fatal("nested MsgGrant in MsgExec must be checked")
	}
	if err := run(h3, false, okg); err != nil {
		t.Fatalf("256 unique entries must pass: %v", err)
	}
	if err := run(h3, false, transferGrant(t, []string{"*"})); err != nil {
		t.Fatalf("wildcard must pass: %v", err)
	}
}
