package ics02

import (
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/core/vm"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	host "github.com/cosmos/ibc-go/v11/modules/core/24-host"
	"github.com/cosmos/ibc-go/v11/modules/core/exported"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

const (
	// GetClientStateMethod defines the get client state query method name.
	GetClientStateMethod = "getClientState"
)

// GetClientState returns the client state for the precompile's client ID.
func (p *Precompile) GetClientState(
	ctx sdk.Context,
	_ *vm.Contract,
	_ vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	clientID, err := ParseGetClientStateArgs(args)
	if err != nil {
		return nil, err
	}

	clientState, found, err := p.getClientStateBounded(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("client state not found for client ID %s", clientID)
	}

	clientStateAny, err := codectypes.NewAnyWithValue(clientState)
	if err != nil {
		return nil, err
	}
	if len(clientStateAny.Value) == 0 {
		return nil, fmt.Errorf("client state not found for client ID %s", clientID)
	}

	return method.Outputs.Pack(clientStateAny.Value)
}

type clientStoreProvider interface {
	ClientStore(ctx sdk.Context, clientID string) storetypes.KVStore
}

// getClientStateBounded reads the client state like clientKeeper.GetClientState
// (same key, same single KV read, so the same gas) but refuses one larger than
// MsgCreateClient's 32 KiB cap before unmarshalling it (QOM-SEC-54). It
// applies
// at and after the hardening v3 height, and at any height outside block
// execution (eth_call, eth_estimateGas, queries), which are node-local.
// Below H3 in FinalizeBlock the result is exactly v1.1.0's.
func (p *Precompile) getClientStateBounded(ctx sdk.Context, clientID string) (exported.ClientState, bool, error) {
	bounded := pqauthtypes.HardeningV3Active(ctx.BlockHeight()) || ctx.ExecMode() != sdk.ExecModeFinalize
	cs, ok := p.clientKeeper.(clientStoreProvider)
	if !bounded || !ok {
		clientState, found := p.clientKeeper.GetClientState(ctx, clientID)
		return clientState, found, nil
	}
	bz := cs.ClientStore(ctx, clientID).Get(host.ClientStateKey())
	if len(bz) == 0 {
		return nil, false, nil
	}
	if len(bz) > clienttypes.MaxClientStateSize {
		return nil, false, fmt.Errorf("client state for client ID %s is %d bytes, over the %d-byte limit", clientID, len(bz), clienttypes.MaxClientStateSize)
	}
	clientState, err := clienttypes.UnmarshalClientState(p.cdc, bz)
	if err != nil {
		return nil, false, err
	}
	return clientState, true, nil
}
