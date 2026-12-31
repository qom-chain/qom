package cosmos

import (
	"fmt"

	cmtstate "github.com/cometbft/cometbft/state"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	authante "github.com/cosmos/cosmos-sdk/x/auth/ante"
	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	connectionkeeper "github.com/cosmos/ibc-go/v11/modules/core/03-connection/keeper"
	commitmenttypes "github.com/cosmos/ibc-go/v11/modules/core/23-commitment/types"
	ibctm "github.com/cosmos/ibc-go/v11/modules/light-clients/07-tendermint"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// QOM-SEC-54: size caps for IBC client and consensus states. MsgUpgradeClient
// gets the same 32 KiB client/consensus state cap as MsgCreateClient,
// and tendermint ClientState proof_specs and upgrade_path are bounded, so
// a client state stays small wherever it is read (connection handshake
// messages, RedundantRelay check and ICS02 queries).

func init() {
	// addConnectionToClient only needs to know the client exists; from H3 it
	// checks with Has instead of unmarshalling the client state again. Has
	// charges different gas than Get, so this is a consensus rule from H3.
	connectionkeeper.QOMClientExistsByHas = func(ctx sdk.Context) bool {
		return pqauthtypes.HardeningV3Active(ctx.BlockHeight())
	}
	ibctm.QOMHardeningV4Active = pqauthtypes.HardeningV4Active
	commitmenttypes.QOMHardeningV4Active = pqauthtypes.HardeningV4Active
	authante.QOMHardeningV4Active = pqauthtypes.HardeningV4Active
	cmtstate.QOMHardeningV5Active = pqauthtypes.HardeningV5Active
}

const tendermintClientStateURL = "/ibc.lightclients.tendermint.v1.ClientState"

// checkIBCClientMsg applies, from H3, the 32 KiB client/consensus state caps
// to MsgUpgradeClient (as MsgCreateClient already does) and the shared list
// cap (MaxAuthzListEntries) to tendermint proof_specs and upgrade_path in both.
func checkIBCClientMsg(msg sdk.Msg) error {
	var cs, cons *codectypes.Any
	switch m := msg.(type) {
	case *clienttypes.MsgCreateClient:
		cs, cons = m.ClientState, m.ConsensusState
	case *clienttypes.MsgUpgradeClient:
		cs, cons = m.ClientState, m.ConsensusState
	default:
		return nil
	}
	if cs != nil && len(cs.Value) > clienttypes.MaxClientStateSize {
		return fmt.Errorf("client state is %d bytes, max %d", len(cs.Value), clienttypes.MaxClientStateSize)
	}
	if cons != nil && len(cons.Value) > clienttypes.MaxConsensusStateSize {
		return fmt.Errorf("consensus state is %d bytes, max %d", len(cons.Value), clienttypes.MaxConsensusStateSize)
	}
	if cs == nil || cs.TypeUrl != tendermintClientStateURL {
		return nil
	}
	var tm ibctm.ClientState
	if err := tm.Unmarshal(cs.Value); err != nil {
		return fmt.Errorf("tendermint client state: %w", err)
	}
	if n := len(tm.ProofSpecs); n > MaxAuthzListEntries {
		return fmt.Errorf("tendermint client state proof_specs: %d entries, max %d", n, MaxAuthzListEntries)
	}
	if n := len(tm.UpgradePath); n > MaxAuthzListEntries {
		return fmt.Errorf("tendermint client state upgrade_path: %d entries, max %d", n, MaxAuthzListEntries)
	}
	return nil
}
