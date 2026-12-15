package cosmos

import (
	"testing"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/authz"

	ics23 "github.com/cosmos/ics23/go"

	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	connectionkeeper "github.com/cosmos/ibc-go/v11/modules/core/03-connection/keeper"
	ibctm "github.com/cosmos/ibc-go/v11/modules/light-clients/07-tendermint"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

func tmAny(t *testing.T, specs, path int) *codectypes.Any {
	t.Helper()
	cs := &ibctm.ClientState{ChainId: "fake-1"}
	for i := 0; i < specs; i++ {
		cs.ProofSpecs = append(cs.ProofSpecs, &ics23.ProofSpec{})
	}
	for i := 0; i < path; i++ {
		cs.UpgradePath = append(cs.UpgradePath, "u")
	}
	bz, err := cs.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return &codectypes.Any{TypeUrl: tendermintClientStateURL, Value: bz}
}

func rawAny(url string, n int) *codectypes.Any {
	return &codectypes.Any{TypeUrl: url, Value: make([]byte, n)}
}

// 54: from H3, MsgUpgradeClient gets MsgCreateClient's 32 KiB caps and both
// get the shared list cap on tendermint proof_specs / upgrade_path; nothing
// is rejected below H3 in any mode.
func TestQOMIBCClientLimits(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	d := NewTransferAuthzLimitDecorator()
	run := func(h int64, check bool, msgs ...sdk.Msg) error {
		_, err := d.AnteHandle(sdk.Context{}.WithBlockHeight(h).WithIsCheckTx(check), fakeProtoTx{msgs: msgs}, false, okNext)
		return err
	}
	cons := rawAny("/ibc.lightclients.tendermint.v1.ConsensusState", 10)
	up := func(cs, cn *codectypes.Any) *clienttypes.MsgUpgradeClient {
		return &clienttypes.MsgUpgradeClient{ClientId: "07-tendermint-0", ClientState: cs, ConsensusState: cn}
	}
	cr := func(cs *codectypes.Any) *clienttypes.MsgCreateClient {
		return &clienttypes.MsgCreateClient{ClientState: cs, ConsensusState: cons}
	}
	bad := []sdk.Msg{
		up(rawAny(tendermintClientStateURL, clienttypes.MaxClientStateSize+1), cons),
		up(tmAny(t, 1, 2), rawAny("/x", clienttypes.MaxConsensusStateSize+1)),
		up(tmAny(t, MaxAuthzListEntries+1, 2), cons),
		up(tmAny(t, 2, MaxAuthzListEntries+1), cons),
		cr(tmAny(t, MaxAuthzListEntries+1, 2)),
	}
	ex := authz.NewMsgExec(tGrantee, []sdk.Msg{up(tmAny(t, MaxAuthzListEntries+1, 2), cons)})
	bad = append(bad, &ex)
	for i, m := range bad {
		if run(capH3-1, false, m) != nil || run(capH3-1, true, m) != nil {
			t.Fatalf("case %d rejected below H3", i)
		}
		if run(capH3, false, m) == nil || run(capH3, true, m) == nil {
			t.Fatalf("case %d (%T) accepted at H3", i, m)
		}
	}
	for i, m := range []sdk.Msg{up(tmAny(t, 2, 2), cons), cr(tmAny(t, 2, 2)), up(tmAny(t, MaxAuthzListEntries, MaxAuthzListEntries), cons)} {
		if err := run(capH3, false, m); err != nil {
			t.Fatalf("good case %d rejected: %v", i, err)
		}
	}
	// the connection-handshake existence check switches to Has exactly at H3
	if connectionkeeper.QOMClientExistsByHas == nil {
		t.Fatal("hook not wired")
	}
	if connectionkeeper.QOMClientExistsByHas(sdk.Context{}.WithBlockHeight(capH3-1).WithIsCheckTx(true)) ||
		!connectionkeeper.QOMClientExistsByHas(sdk.Context{}.WithBlockHeight(capH3)) {
		t.Fatal("QOMClientExistsByHas must be exactly HardeningV3Active")
	}
}
