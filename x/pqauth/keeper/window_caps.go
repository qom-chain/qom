package keeper

import (
	"encoding/binary"
	"encoding/hex"
	"math/big"
	"strconv"
	"strings"

	"github.com/cosmos/evm/x/pqauth/types"

	errorsmod "cosmossdk.io/errors"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// capsStore returns the pqauth KV store WITHOUT the gas-metering wrapper.
// Caps records are bounded (at most 242 bytes, one per account), and reading
// or clearing them from the pre-existing paths (IsEVMWindowOpen,
// SetEVMWindowExpiry) must not change the gas those paths charge today
// (gas-parity requirement for MsgOpenEVMWindow, openEVMWindow and the
// ERC-20 window gate). Writes of a new caps record on the capped-open path
// go through the metered store instead. Access is still deterministic and
// branch/cache aware; only the gas charge is skipped.
func (k Keeper) capsStore(ctx sdk.Context) storetypes.KVStore {
	return ctx.MultiStore().GetKVStore(k.storeKey)
}

// GetEVMWindowCaps returns the account's caps record, if the current window
// is capped. A corrupt record panics (same policy as the expiry record): the
// state machine must not guess, and a panic in ante rejects the transaction.
func (k Keeper) GetEVMWindowCaps(ctx sdk.Context, addr sdk.AccAddress) (types.EVMWindowCaps, bool) {
	bz := k.capsStore(ctx).Get(types.EVMWindowCapsStoreKey(addr))
	if len(bz) == 0 {
		return types.EVMWindowCaps{}, false
	}
	caps, err := types.DecodeEVMWindowCaps(bz)
	if err != nil {
		panic(err)
	}
	return caps, true
}

func (k Keeper) setEVMWindowCaps(ctx sdk.Context, addr sdk.AccAddress, caps types.EVMWindowCaps) error {
	bz, err := types.EncodeEVMWindowCaps(caps)
	if err != nil {
		return err
	}
	ctx.KVStore(k.storeKey).Set(types.EVMWindowCapsStoreKey(addr), bz)
	return nil
}

// IsEVMWindowCapped reports whether the account's stored window has caps.
func (k Keeper) IsEVMWindowCapped(ctx sdk.Context, addr sdk.AccAddress) bool {
	return k.capsStore(ctx).Has(types.EVMWindowCapsStoreKey(addr))
}

// OpenEVMWindowCapped opens (or replaces) the account's window with caps.
// The caller has already verified the ML-DSA-87 signature over the capped
// payload. Expiry = current height + req.Duration (session) or the module
// window duration (req.Duration == 0), as for an uncapped window.
func (k Keeper) OpenEVMWindowCapped(ctx sdk.Context, addr sdk.AccAddress, req types.EVMWindowCapsRequest) (int64, error) {
	if err := req.Validate(); err != nil {
		return 0, err
	}
	if _, err := k.requireEthSecp256k1Account(ctx, addr, addr.String()); err != nil {
		return 0, err
	}
	duration := k.GetParams(ctx).WindowDuration()
	if req.Duration > 0 {
		duration = int64(req.Duration) //#nosec G115 -- validated <= MaxSessionEVMWindowDuration
	}
	expiry, err := types.EVMWindowExpiryHeight(ctx.BlockHeight(), duration)
	if err != nil {
		return 0, errorsmod.Wrapf(err, "cannot open an EVM window for %s at height %d", addr, ctx.BlockHeight())
	}
	if err := k.SetEVMWindowExpiry(ctx, addr, expiry); err != nil {
		return 0, err
	}
	if err := k.setEVMWindowCaps(ctx, addr, types.NewEVMWindowCaps(expiry, req)); err != nil {
		return 0, err
	}
	targets := make([]string, len(req.AllowedTargets))
	for i, t := range req.AllowedTargets {
		targets[i] = "0x" + hex.EncodeToString(t[:])
	}
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeOpenEVMWindow,
		sdk.NewAttribute(sdk.AttributeKeySender, addr.String()),
		sdk.NewAttribute(types.AttributeKeyAccount, addr.String()),
		sdk.NewAttribute(types.AttributeKeyExpiry, strconv.FormatInt(expiry, 10)),
		sdk.NewAttribute(types.AttributeKeyCapped, "true"),
		sdk.NewAttribute(types.AttributeKeyMaxTxCount, strconv.FormatUint(req.MaxTxCount, 10)),
		sdk.NewAttribute(types.AttributeKeyMaxValue, req.MaxValue.String()),
		sdk.NewAttribute(types.AttributeKeyMaxValuePerTx, req.MaxValuePerTx.String()),
		sdk.NewAttribute(types.AttributeKeyAllowedTargets, strings.Join(targets, ",")),
		sdk.NewAttribute(types.AttributeKeyDuration, strconv.FormatInt(duration, 10)),
	))
	return expiry, nil
}

// CloseEVMWindow closes the account's window at the current height and
// deletes any caps. It is a no-op (and returns false) when no window is open.
// The caller has already verified the ML-DSA-87 authorisation.
func (k Keeper) CloseEVMWindow(ctx sdk.Context, addr sdk.AccAddress) (bool, error) {
	if !k.IsEVMWindowOpen(ctx, addr) {
		if k.IsEVMWindowCapped(ctx, addr) {
			// An exhausted capped window keeps its future expiry,
			// so the caps record is what keeps it closed. Deleting the
			// record alone would re-open the window UNCAPPED; move the expiry
			// to the current height instead (this also deletes the caps).
			if err := k.closeWindowAt(ctx, addr); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if err := k.closeWindowAt(ctx, addr); err != nil {
		return false, err
	}
	ctx.EventManager().EmitEvent(sdk.NewEvent(
		types.EventTypeCloseEVMWindow,
		sdk.NewAttribute(sdk.AttributeKeySender, addr.String()),
		sdk.NewAttribute(types.AttributeKeyAccount, addr.String()),
		sdk.NewAttribute(types.AttributeKeyExpiry, strconv.FormatInt(ctx.BlockHeight(), 10)),
	))
	return true, nil
}

// closeWindowAt sets the expiry to the current height (closed from now on,
// EVMWindowOpen(h, h) is false) and deletes caps.
func (k Keeper) closeWindowAt(ctx sdk.Context, addr sdk.AccAddress) error {
	h := ctx.BlockHeight()
	if h < 1 {
		h = 1
	}
	return k.SetEVMWindowExpiry(ctx, addr, h)
}

// ConsumeEVMWindowCaps admits one Ethereum transaction from addr against
// the open capped window and persists the decremented caps. to is nil for
// contract creation; cost is tx.Cost(). When the transaction count reaches
// zero the record is kept with TxRemaining=0: IsEVMWindowOpen
// reports the window closed for every later transaction, while the
// admitted (last) transaction is still metered during and after its
// execution. It returns found=false when
// the window has no caps (nothing to consume). It must only be called for an
// open window.
//
// It runs in the ante handler in CheckTx, ReCheckTx and DeliverTx. The ante
// writes persist even when the EVM execution later reverts, so a reverted
// transaction still counts. Transactions in a block are delivered one after
// another, so caps cannot be double-spent across transactions in a block.
func (k Keeper) ConsumeEVMWindowCaps(ctx sdk.Context, addr sdk.AccAddress, to *[20]byte, contractTarget bool, cost *big.Int) (bool, error) {
	caps, capped := k.GetEVMWindowCaps(ctx, addr)
	if !capped {
		return false, nil
	}
	expiry, found := k.GetEVMWindowExpiry(ctx, addr)
	if !found || caps.Expiry != expiry || !types.EVMWindowOpen(ctx.BlockHeight(), expiry) {
		return true, errorsmod.Wrap(types.ErrInvalidEVMWindow, "capped EVM window is closed")
	}
	next, err := caps.ConsumeTx(to, contractTarget, cost)
	if err != nil {
		return true, err
	}
	return true, k.setEVMWindowCaps(ctx, addr, next)
}

// activeValueCaps returns the caps record when it is value limited and
// belongs to the stored window that is open by height. An exhausted record
// (TxRemaining=0) still counts: it is the transaction that used the last
// slot, which is being executed now (no later transaction is admitted).
func (k Keeper) activeValueCaps(ctx sdk.Context, addr sdk.AccAddress) (types.EVMWindowCaps, bool) {
	caps, capped := k.GetEVMWindowCaps(ctx, addr)
	if !capped || !caps.ValueLimited() {
		return types.EVMWindowCaps{}, false
	}
	expiry, found := k.GetEVMWindowExpiryUnmetered(ctx, addr)
	if !found || caps.Expiry != expiry || !types.EVMWindowOpen(ctx.BlockHeight(), expiry) {
		return types.EVMWindowCaps{}, false
	}
	return caps, true
}

// EVMWindowValueMeterActive reports whether the account has a value-limited
// capped window that meters the transaction being executed. Unmetered reads
// only: accounts without a caps record (every unregistered account) pay no
// gas and see no state change.
func (k Keeper) EVMWindowValueMeterActive(ctx sdk.Context, addr sdk.AccAddress) bool {
	_, ok := k.activeValueCaps(ctx, addr)
	return ok
}

// EVMWindowValueCapState returns the window expiry and the remaining value
// (nil when only the per-transaction limit is set) of an active
// value-limited capped window.
func (k Keeper) EVMWindowValueCapState(ctx sdk.Context, addr sdk.AccAddress) (int64, *big.Int, bool) {
	caps, ok := k.activeValueCaps(ctx, addr)
	if !ok {
		return 0, nil, false
	}
	if types.IsUnlimitedValue(caps.ValueRemaining) {
		return caps.Expiry, nil, true
	}
	return caps.Expiry, new(big.Int).Set(caps.ValueRemaining), true
}

// ConsumeEVMWindowTxValue meters, after execution, the native QOMX the
// sender's transaction moved beyond tx.value (extra) against the capped
// window: txCost + extra <= MaxValuePerTx and extra <= ValueRemaining. It is
// a no-op when extra is zero. The caller only calls it for a sender whose
// window was value capped before execution; if the transaction itself closed
// or replaced that window with one that has no value cap, any extra outflow
// fails closed. On error the caller reverts the transaction's execution.
func (k Keeper) ConsumeEVMWindowTxValue(ctx sdk.Context, addr sdk.AccAddress, extra, txCost *big.Int) error {
	if extra == nil || extra.Sign() == 0 {
		return nil
	}
	caps, ok := k.activeValueCaps(ctx, addr)
	if !ok {
		return errorsmod.Wrap(types.ErrInvalidEVMWindow, "the value-capped EVM window was closed or replaced during this transaction, so native QOMX moved in it cannot be metered")
	}
	next, err := caps.ConsumeTxValue(extra, txCost)
	if err != nil {
		return err
	}
	return k.setEVMWindowCaps(ctx, addr, next)
}

// IsEVMWindowInFlight reports whether the account's capped window used its
// last transaction slot in a transaction that can still be executing: the
// record is exhausted, belongs to the stored window and the window is open
// by height. The ERC-20 window gate honours it only for the transaction's
// own sender.
func (k Keeper) IsEVMWindowInFlight(ctx sdk.Context, addr sdk.AccAddress) bool {
	caps, capped := k.GetEVMWindowCaps(ctx, addr)
	if !capped || !caps.Exhausted() {
		return false
	}
	expiry, found := k.GetEVMWindowExpiryUnmetered(ctx, addr)
	return found && caps.Expiry == expiry && types.EVMWindowOpen(ctx.BlockHeight(), expiry)
}

// GetEVMWindowExpiryUnmetered reads the stored expiry without gas (same
// policy as capsStore), for the new caps paths only.
func (k Keeper) GetEVMWindowExpiryUnmetered(ctx sdk.Context, addr sdk.AccAddress) (int64, bool) {
	bz := k.capsStore(ctx).Get(types.EVMWindowStoreKey(addr))
	if len(bz) == 0 {
		return 0, false
	}
	expiry, err := types.DecodeEVMWindowExpiry(bz)
	if err != nil {
		panic(err)
	}
	return expiry, true
}

// GetCappedAllowanceMarker returns the caps expiry of the capped window in
// which the owner last approved the native-coin ERC-20 under a value cap.
// Unmetered read.
func (k Keeper) GetCappedAllowanceMarker(ctx sdk.Context, addr sdk.AccAddress) (int64, bool) {
	bz := k.capsStore(ctx).Get(types.CappedAllowanceStoreKey(addr))
	if len(bz) != 8 {
		return 0, false
	}
	return int64(binary.BigEndian.Uint64(bz)), true //#nosec G115 -- written from a validated expiry
}

// SetCappedAllowanceMarker records that the owner approved the native-coin
// ERC-20 inside the capped window with this expiry.
func (k Keeper) SetCappedAllowanceMarker(ctx sdk.Context, addr sdk.AccAddress, expiry int64) error {
	if err := types.ValidateEVMWindowExpiry(expiry); err != nil {
		return err
	}
	bz := make([]byte, 8)
	binary.BigEndian.PutUint64(bz, uint64(expiry)) //#nosec G115 -- validated positive
	ctx.KVStore(k.storeKey).Set(types.CappedAllowanceStoreKey(addr), bz)
	return nil
}

// DeleteCappedAllowanceMarker removes the owner's capped-window approval
// marker.
func (k Keeper) DeleteCappedAllowanceMarker(ctx sdk.Context, addr sdk.AccAddress) {
	ctx.KVStore(k.storeKey).Delete(types.CappedAllowanceStoreKey(addr))
}
