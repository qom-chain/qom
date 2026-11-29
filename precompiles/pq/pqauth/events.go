package pqauth

import (
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

func (p Precompile) EmitRegisteredEvent(ctx sdk.Context, stateDB vm.StateDB, account common.Address, pubKey []byte) error {
	return p.emit(ctx, stateDB, EventRegistered, account, pubKey)
}

func (p Precompile) EmitRotatedEvent(ctx sdk.Context, stateDB vm.StateDB, account common.Address, newPubKey []byte) error {
	return p.emit(ctx, stateDB, EventRotated, account, newPubKey)
}

func (p Precompile) EmitWindowOpenedEvent(ctx sdk.Context, stateDB vm.StateDB, account common.Address, expiry int64) error {
	event := p.ABI.Events[EventWindowOpened]
	topics := []common.Hash{event.ID, common.BytesToHash(account.Bytes())}
	data, err := event.Inputs.NonIndexed().Pack(uint64(expiry)) //#nosec G115
	if err != nil {
		return err
	}
	stateDB.AddLog(&ethtypes.Log{
		Address:     p.Address(),
		Topics:      topics,
		Data:        data,
		BlockNumber: uint64(ctx.BlockHeight()), //#nosec G115
	})
	return nil
}

func (p Precompile) emit(ctx sdk.Context, stateDB vm.StateDB, name string, account common.Address, pubKey []byte) error {
	event := p.ABI.Events[name]
	topics := []common.Hash{event.ID, common.BytesToHash(account.Bytes())}
	data, err := event.Inputs.NonIndexed().Pack(pubKey)
	if err != nil {
		return err
	}
	stateDB.AddLog(&ethtypes.Log{
		Address:     p.Address(),
		Topics:      topics,
		Data:        data,
		BlockNumber: uint64(ctx.BlockHeight()), //#nosec G115
	})
	return nil
}

// EmitWindowCapsSetEvent logs the caps of a capped window.
func (p Precompile) EmitWindowCapsSetEvent(ctx sdk.Context, stateDB vm.StateDB, account common.Address, req pqauthtypes.EVMWindowCapsRequest) error {
	event := p.ABI.Events[EventWindowCaps]
	targets := make([]common.Address, len(req.AllowedTargets))
	for i, t := range req.AllowedTargets {
		targets[i] = common.Address(t)
	}
	data, err := event.Inputs.NonIndexed().Pack(req.MaxTxCount, req.MaxValue, req.MaxValuePerTx, targets)
	if err != nil {
		return err
	}
	stateDB.AddLog(&ethtypes.Log{
		Address:     p.Address(),
		Topics:      []common.Hash{event.ID, common.BytesToHash(account.Bytes())},
		Data:        data,
		BlockNumber: uint64(ctx.BlockHeight()), //#nosec G115
	})
	return nil
}

// EmitWindowClosedEvent logs an early close.
func (p Precompile) EmitWindowClosedEvent(ctx sdk.Context, stateDB vm.StateDB, account common.Address) error {
	event := p.ABI.Events[EventWindowClosed]
	data, err := event.Inputs.NonIndexed().Pack(uint64(ctx.BlockHeight())) //#nosec G115
	if err != nil {
		return err
	}
	stateDB.AddLog(&ethtypes.Log{
		Address:     p.Address(),
		Topics:      []common.Hash{event.ID, common.BytesToHash(account.Bytes())},
		Data:        data,
		BlockNumber: uint64(ctx.BlockHeight()), //#nosec G115
	})
	return nil
}
