package keeper

import (
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	sdk "github.com/cosmos/cosmos-sdk/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/types"
)

// QOM hardening v3 (QOM-SEC-40 and QOM-SEC-42): per-EVM caches for keeper work that
// was repeated on every BLOCKHASH / CALL-family opcode.
//
// Why the results are identical: the hook and GetHashFn read through the
// EVM's own ctx. During execution nothing writes to that ctx's store:
// StateDB changes and precompile side effects go to the StateDB cache
// context and only reach ctx at Commit, after the EVM is done. So params,
// ERC20 precompile misses and EIP-2935 slots read once stay valid for the
// life of the EVM.
//
// Why it is still gated: on the Cosmos-to-EVM path (CallEVM from a Cosmos
// msg) the KV reads charge the Cosmos tx gas meter, so fewer reads would
// change gas used in DeliverTx. Below the hardening v3 height the caches run
// only in contexts tagged by the EVM gRPC query handlers.
func perOpCacheActive(ctx sdk.Context) bool {
	return types.IsQueryContext(ctx) || pqauthtypes.HardeningV3Active(ctx.BlockHeight())
}

type precompileHookCache struct {
	loaded    bool
	static    map[common.Address]struct{}
	erc20Miss map[common.Address]struct{}
}

func (k *Keeper) newPrecompileHookCache(ctx sdk.Context) *precompileHookCache {
	if !perOpCacheActive(ctx) {
		return nil
	}
	return &precompileHookCache{erc20Miss: make(map[common.Address]struct{})}
}

func (k *Keeper) loadPrecompileHookCache(ctx sdk.Context, pc *precompileHookCache) {
	if pc.loaded {
		return
	}
	params := k.GetParams(ctx)
	pc.static = make(map[common.Address]struct{}, len(params.ActiveStaticPrecompiles)+len(vm.PrecompiledAddressesPrague))
	for _, s := range params.ActiveStaticPrecompiles {
		// IsAvailableStaticPrecompile compares address.String() (EIP-55
		// checksum) with the stored string, so only canonical entries match.
		if a := common.HexToAddress(s); a.String() == s {
			pc.static[a] = struct{}{}
		}
	}
	for _, a := range vm.PrecompiledAddressesPrague {
		pc.static[a] = struct{}{}
	}
	pc.loaded = true
}

// cachedPrecompilesCallHook mirrors GetPrecompilesCallHook /
// GetPrecompileInstance with the static set resolved once and ERC20 misses
// remembered.
func (k *Keeper) cachedPrecompilesCallHook(ctx sdk.Context, pc *precompileHookCache, evm *vm.EVM, recipient common.Address) error {
	k.loadPrecompileHookCache(ctx, pc)
	if _, ok := pc.static[recipient]; ok {
		precompile, found := k.precompiles[recipient]
		if !found {
			panic(fmt.Errorf("precompiled contract not stored in memory: %s", recipient))
		}
		evm.WithPrecompiles(map[common.Address]vm.PrecompiledContract{recipient: precompile})
		evm.StateDB.AddAddressToAccessList(recipient)
		return nil
	}
	return k.cachedDynamicPrecompile(ctx, pc, evm, recipient)
}

func (k *Keeper) cachedDynamicPrecompile(ctx sdk.Context, pc *precompileHookCache, evm *vm.EVM, recipient common.Address) error {
	if k.erc20Keeper == nil {
		return nil
	}
	if _, miss := pc.erc20Miss[recipient]; miss {
		return nil
	}
	precompile, found, err := k.erc20Keeper.GetERC20PrecompileInstance(ctx, recipient)
	if err != nil {
		return err // errors are not cached
	}
	if !found {
		pc.erc20Miss[recipient] = struct{}{}
		return nil
	}
	evm.WithPrecompiles(map[common.Address]vm.PrecompiledContract{recipient: precompile})
	evm.StateDB.AddAddressToAccessList(recipient)
	return nil
}
