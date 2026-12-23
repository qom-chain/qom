package pqauth

import (
	"encoding/json"
	"fmt"

	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Rotation epoch genesis fields are carried beside the protobuf GenesisState
// so existing genesis files that omit them still import. Epoch 0 is the
// default and is not exported.
type genesisRotationEpochs struct {
	AccountRotationEpochs   []genesisAccountEpoch   `json:"account_rotation_epochs,omitempty"`
	ValidatorRotationEpochs []genesisValidatorEpoch `json:"validator_rotation_epochs,omitempty"`
}

type genesisAccountEpoch struct {
	Account string `json:"account"`
	Epoch   uint64 `json:"epoch"`
}

type genesisValidatorEpoch struct {
	ConsensusAddress []byte `json:"consensus_address"`
	Epoch            uint64 `json:"epoch"`
}

func exportRotationEpochs(ctx sdk.Context, k keeper.Keeper) genesisRotationEpochs {
	var out genesisRotationEpochs
	k.IterateAccountRotationEpochs(ctx, func(addr sdk.AccAddress, epoch uint64) bool {
		if epoch > 0 {
			out.AccountRotationEpochs = append(out.AccountRotationEpochs, genesisAccountEpoch{
				Account: addr.String(),
				Epoch:   epoch,
			})
		}
		return false
	})
	k.IterateValidatorRotationEpochs(ctx, func(consAddr sdk.ConsAddress, epoch uint64) bool {
		if epoch > 0 {
			copied := make([]byte, len(consAddr))
			copy(copied, consAddr)
			out.ValidatorRotationEpochs = append(out.ValidatorRotationEpochs, genesisValidatorEpoch{
				ConsensusAddress: copied,
				Epoch:            epoch,
			})
		}
		return false
	})
	return out
}

// ImportRotationEpochs loads optional rotation epoch genesis fields.
// Genesis files that omit the fields leave every epoch at 0.
func ImportRotationEpochs(ctx sdk.Context, k keeper.Keeper, raw json.RawMessage) error {
	return importRotationEpochs(ctx, k, raw)
}

func importRotationEpochs(ctx sdk.Context, k keeper.Keeper, raw json.RawMessage) error {
	if len(raw) == 0 {
		return nil
	}
	var epochs genesisRotationEpochs
	if err := json.Unmarshal(raw, &epochs); err != nil {
		return fmt.Errorf("pqauth rotation epochs: %w", err)
	}
	seenAccounts := make(map[string]struct{}, len(epochs.AccountRotationEpochs))
	for _, item := range epochs.AccountRotationEpochs {
		addr, err := sdk.AccAddressFromBech32(item.Account)
		if err != nil {
			return fmt.Errorf("pqauth account rotation epoch: %w", err)
		}
		id := string(addr)
		if _, ok := seenAccounts[id]; ok {
			return fmt.Errorf("pqauth duplicate account rotation epoch %s", item.Account)
		}
		seenAccounts[id] = struct{}{}
		k.SetAccountRotationEpoch(ctx, addr, item.Epoch)
	}
	seenValidators := make(map[string]struct{}, len(epochs.ValidatorRotationEpochs))
	for _, item := range epochs.ValidatorRotationEpochs {
		consAddr := item.ConsensusAddress
		if len(consAddr) != types.ConsensusAddressSize {
			return fmt.Errorf("pqauth validator rotation epoch: consensus address must be %d bytes, got %d", types.ConsensusAddressSize, len(consAddr))
		}
		id := string(item.ConsensusAddress)
		if _, ok := seenValidators[id]; ok {
			return fmt.Errorf("pqauth duplicate validator rotation epoch")
		}
		seenValidators[id] = struct{}{}
		k.SetValidatorRotationEpoch(ctx, sdk.ConsAddress(consAddr), item.Epoch)
	}
	return nil
}

func mergeRotationEpochsJSON(base json.RawMessage, epochs genesisRotationEpochs) (json.RawMessage, error) {
	if len(epochs.AccountRotationEpochs) == 0 && len(epochs.ValidatorRotationEpochs) == 0 {
		return base, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(base, &obj); err != nil {
		return nil, err
	}
	if len(epochs.AccountRotationEpochs) > 0 {
		bz, err := json.Marshal(epochs.AccountRotationEpochs)
		if err != nil {
			return nil, err
		}
		obj["account_rotation_epochs"] = bz
	}
	if len(epochs.ValidatorRotationEpochs) > 0 {
		bz, err := json.Marshal(epochs.ValidatorRotationEpochs)
		if err != nil {
			return nil, err
		}
		obj["validator_rotation_epochs"] = bz
	}
	return json.Marshal(obj)
}
