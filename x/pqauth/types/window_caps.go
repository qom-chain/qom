package types

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/big"

	errorsmod "cosmossdk.io/errors"
)

// Capped EVM authorisation windows.
//
// A capped window is an ordinary EVM window (same expiry rule, same store
// entry under KeyPrefixEVMWindow) plus a caps record under
// KeyPrefixEVMWindowCaps. The caps are signed by the registered ML-DSA-87 key
// in the openEVMWindowCapped payload and enforced by the EVM ante handler
// when each Ethereum transaction is admitted:
//
//   - TxRemaining: number of further Ethereum transactions the window admits.
//     Decremented once per admitted transaction (a transaction that later
//     reverts still counts). When it reaches 0 the window reads closed for
//     every later transaction, but the record is kept (with TxRemaining=0)
//     until the window expires or is replaced, so the last admitted
//     transaction is still metered while and after it executes.
//   - ValueRemaining: cumulative native spend left in the window, in the base
//     denom. Each admitted transaction consumes tx.Cost() = value +
//     gas_limit * max_fee_per_gas at admission (refunds are not credited
//     back). After execution, the EVM keeper measures the native coin that
//     left the sender beyond tx.value (the larger of the gross debits and the
//     net balance drop: precompile moves such as the QOMX ERC-20 0xD494,
//     staking delegate, gov deposit, distribution funding, ICS-20) and
//     consumes it too; an overspend reverts the transaction's execution.
//   - MaxValuePerTx: maximum tx.Cost() + moved-during-execution of any single
//     transaction (per transaction, not per movement).
//   - AllowedTargets: if non-empty, the only top-level `to` addresses allowed.
//     Contract creation is refused when the list is set.
//
// Unlimited is MaxUint64 for TxRemaining and 2^256-1 for the value caps. Zero
// value caps are meaningful ("no native spend") and are not "unlimited".
//
// An uncapped open (MsgOpenEVMWindow, openEVMWindow, registerAndOpenWindow)
// stores a new expiry through SetEVMWindowExpiry, which deletes any caps
// record, so caps never leak from one window into the next.

const (
	// KeyPrefixEVMWindowCaps prefixes account → capped-window record entries.
	KeyPrefixEVMWindowCaps byte = 0x05

	// MaxEVMWindowAllowedTargets bounds the allowed-target list (state bloat
	// and per-tx ante cost).
	MaxEVMWindowAllowedTargets = 8

	// OpenEVMWindowCappedDomain separates the capped open-window payload from
	// the uncapped one, so an uncapped signature cannot be used to open a
	// capped window with attacker-chosen caps, and caps cannot be stripped.
	OpenEVMWindowCappedDomain = "qomx-mldsa-open-evm-window-capped-v2"

	// OpenEVMWindowSessionDomain is the payload for openEVMWindowSession: the
	// capped payload plus a caller-chosen window length (blocks). Separate
	// domain so a capped signature cannot be replayed with a longer duration.
	OpenEVMWindowSessionDomain = "qomx-mldsa-open-evm-window-session-v1"

	// MaxSessionEVMWindowDuration bounds a caller-chosen session length in
	// blocks (hard ceiling; e.g. ~27.7 h at 1 s blocks). A session must also
	// carry a real tx-count or total-value cap.
	MaxSessionEVMWindowDuration uint64 = 100_000

	// MaxSessionTxCount is the largest maxTxCount that counts as a real
	// transaction-count cap for a session window. A larger count
	// (for example 2^64-2) is treated as "no count cap".
	MaxSessionTxCount uint64 = 10_000

	// KeyPrefixCappedAllowance prefixes owner -> caps expiry of the capped
	// window in which the owner last approved the native-coin ERC-20 under a
	// value cap. Allowances from an earlier window are void.
	KeyPrefixCappedAllowance byte = 0x06

	// CloseEVMWindowDomain is the payload that authorises closing (revoking)
	// the window early through the pqauth precompile.
	CloseEVMWindowDomain = "qomx-mldsa-close-evm-window-v1"

	evmWindowCapsVersion  byte = 1
	evmWindowCapsFixedLen      = 1 + 8 + 8 + 32 + 32 + 1
)

// UnlimitedTxCount is the TxRemaining value that means "no tx-count cap".
const UnlimitedTxCount = uint64(math.MaxUint64)

// MaxUint256 is 2^256-1, the "no value cap" sentinel.
var MaxUint256 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))

// MaxSessionValue is the largest maxValue that counts as a real total-value
// cap for a session window: 200,000,000 QOMX (2e26 base units),
// the whole QOMX supply. A larger value (for example 2^256-2) is no cap.
var MaxSessionValue = new(big.Int).Mul(big.NewInt(200_000_000), new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil))

// IsUnlimitedValue reports whether v is the 2^256-1 "no cap" sentinel.
func IsUnlimitedValue(v *big.Int) bool {
	return v != nil && v.Cmp(MaxUint256) == 0
}

// EVMWindowCapsRequest is the signed request carried by openEVMWindowCapped.
type EVMWindowCapsRequest struct {
	MaxTxCount     uint64
	MaxValue       *big.Int
	MaxValuePerTx  *big.Int
	AllowedTargets [][20]byte
	// Duration is the caller-chosen window length in blocks
	// (openEVMWindowSession). 0 = the module's evm_window_duration
	// (openEVMWindowCapped). Not stored: only the resulting expiry is.
	Duration uint64
}

// EVMWindowCaps is the stored state of a capped window.
type EVMWindowCaps struct {
	// Expiry is the window expiry the caps were opened with. Caps whose
	// Expiry does not match the stored window are stale and the window is
	// treated as closed (fail closed).
	Expiry         int64
	TxRemaining    uint64
	ValueRemaining *big.Int
	MaxValuePerTx  *big.Int
	AllowedTargets [][20]byte
}

func validUint256(v *big.Int) bool {
	return v != nil && v.Sign() >= 0 && v.Cmp(MaxUint256) <= 0
}

func validateTargets(targets [][20]byte) error {
	if len(targets) > MaxEVMWindowAllowedTargets {
		return errorsmod.Wrapf(ErrInvalidEVMWindow, "allowed target list has %d entries; the maximum is %d", len(targets), MaxEVMWindowAllowedTargets)
	}
	var zero [20]byte
	for i, t := range targets {
		if t == zero {
			return errorsmod.Wrap(ErrInvalidEVMWindow, "allowed target list contains the zero address")
		}
		if i > 0 && bytes.Compare(targets[i-1][:], t[:]) >= 0 {
			return errorsmod.Wrap(ErrInvalidEVMWindow, "allowed target list must be sorted in strictly ascending byte order with no duplicates")
		}
	}
	return nil
}

// Validate checks a capped-window request.
func (r EVMWindowCapsRequest) Validate() error {
	if r.MaxTxCount == 0 {
		return errorsmod.Wrap(ErrInvalidEVMWindow, "maxTxCount must be at least 1 (use type(uint64).max for no limit)")
	}
	if !validUint256(r.MaxValue) {
		return errorsmod.Wrap(ErrInvalidEVMWindow, "maxValue must be a uint256")
	}
	if !validUint256(r.MaxValuePerTx) {
		return errorsmod.Wrap(ErrInvalidEVMWindow, "maxValuePerTx must be a uint256")
	}
	if r.Duration > MaxSessionEVMWindowDuration {
		return errorsmod.Wrapf(ErrInvalidEVMWindow, "session duration %d blocks exceeds the maximum %d", r.Duration, MaxSessionEVMWindowDuration)
	}
	if r.Duration > 0 && r.MaxTxCount > MaxSessionTxCount && r.MaxValue.Cmp(MaxSessionValue) > 0 {
		return errorsmod.Wrapf(ErrInvalidEVMWindow, "a session window needs a real transaction-count cap (at most %d) or total-value cap (at most %s)", MaxSessionTxCount, MaxSessionValue)
	}
	return validateTargets(r.AllowedTargets)
}

// Validate checks a stored caps record.
func (c EVMWindowCaps) Validate() error {
	if err := ValidateEVMWindowExpiry(c.Expiry); err != nil {
		return err
	}
	if !validUint256(c.ValueRemaining) || !validUint256(c.MaxValuePerTx) {
		return errorsmod.Wrap(ErrInvalidEVMWindow, "caps value is not a uint256")
	}
	return validateTargets(c.AllowedTargets)
}

// ValueLimited reports whether either value cap is set (not unlimited).
func (c EVMWindowCaps) ValueLimited() bool {
	return !IsUnlimitedValue(c.ValueRemaining) || !IsUnlimitedValue(c.MaxValuePerTx)
}

// HasTargets reports whether an allowed-target list is set.
func (c EVMWindowCaps) HasTargets() bool { return len(c.AllowedTargets) > 0 }

// TargetAllowed reports whether to is in the allowed list (or no list is set).
func (c EVMWindowCaps) TargetAllowed(to [20]byte) bool {
	if len(c.AllowedTargets) == 0 {
		return true
	}
	for _, t := range c.AllowedTargets {
		if t == to {
			return true
		}
	}
	return false
}

// Exhausted reports whether no further transaction can be admitted because
// the transaction count is used up.
func (c EVMWindowCaps) Exhausted() bool { return c.TxRemaining == 0 }

// Consume checks one Ethereum transaction against the caps and returns the
// caps after admitting it. to is nil for contract creation. cost is
// tx.Cost(). The receiver is not modified.
func (c EVMWindowCaps) Consume(to *[20]byte, cost *big.Int) (EVMWindowCaps, error) {
	return c.ConsumeTx(to, true, cost)
}

// ConsumeTx applies one transaction to the caps (Safe-mode semantics).
// contractTarget reports whether the top-level target runs code: it has
// contract or delegation code, or it is a precompile. The allowed-target list
// restricts contract targets and contract creation only; a plain transfer to
// an account without code is allowed to any address, subject to the count and
// value caps. Callers that cannot tell must pass true (fail closed).
func (c EVMWindowCaps) ConsumeTx(to *[20]byte, contractTarget bool, cost *big.Int) (EVMWindowCaps, error) {
	if cost == nil || cost.Sign() < 0 {
		return c, errorsmod.Wrap(ErrInvalidEVMWindow, "transaction cost is invalid")
	}
	if c.TxRemaining == 0 {
		return c, errorsmod.Wrap(ErrInvalidEVMWindow, "capped EVM window has no transactions left")
	}
	if c.HasTargets() {
		if to == nil {
			return c, errorsmod.Wrap(ErrInvalidEVMWindow, "capped EVM window has an allowed-target list, so contract creation is refused")
		}
		if contractTarget && !c.TargetAllowed(*to) {
			return c, errorsmod.Wrap(ErrInvalidEVMWindow, "contract target is not in the capped EVM window's allowed-contract list")
		}
	}
	if !IsUnlimitedValue(c.MaxValuePerTx) && cost.Cmp(c.MaxValuePerTx) > 0 {
		return c, errorsmod.Wrapf(ErrInvalidEVMWindow, "transaction cost %s (value + gas limit x max fee) exceeds the capped EVM window's per-transaction limit %s", cost, c.MaxValuePerTx)
	}
	out := c.clone()
	if !IsUnlimitedValue(c.ValueRemaining) {
		if cost.Cmp(c.ValueRemaining) > 0 {
			return c, errorsmod.Wrapf(ErrInvalidEVMWindow, "transaction cost %s (value + gas limit x max fee) exceeds the capped EVM window's remaining value %s", cost, c.ValueRemaining)
		}
		out.ValueRemaining = new(big.Int).Sub(c.ValueRemaining, cost)
	}
	if c.TxRemaining != UnlimitedTxCount {
		out.TxRemaining = c.TxRemaining - 1
	}
	return out, nil
}

// ConsumeTxValue counts the native QOMX that one admitted transaction moved
// out of the sender during execution beyond tx.value (precompile moves:
// ERC-20 0xD494, staking delegate, gov deposit, distribution funding,
// ICS-20, ...), measured after execution as the sender's balance drop.
// txCost is the tx.Cost() already consumed in ante.
// The per-transaction limit applies to the whole transaction,
// txCost + extra; the remaining value is reduced by extra. The
// receiver is not modified.
func (c EVMWindowCaps) ConsumeTxValue(extra, txCost *big.Int) (EVMWindowCaps, error) {
	if extra == nil || extra.Sign() < 0 || txCost == nil || txCost.Sign() < 0 {
		return c, errorsmod.Wrap(ErrInvalidEVMWindow, "moved amount is invalid")
	}
	if !IsUnlimitedValue(c.MaxValuePerTx) {
		total := new(big.Int).Add(txCost, extra)
		if total.Cmp(c.MaxValuePerTx) > 0 {
			return c, errorsmod.Wrapf(ErrInvalidEVMWindow, "this transaction moves %s native QOMX in total (cost %s + moved during execution %s), above the capped EVM window's per-transaction limit %s", total, txCost, extra, c.MaxValuePerTx)
		}
	}
	out := c.clone()
	if !IsUnlimitedValue(c.ValueRemaining) {
		if extra.Cmp(c.ValueRemaining) > 0 {
			return c, errorsmod.Wrapf(ErrInvalidEVMWindow, "native QOMX moved during execution (%s) exceeds the capped EVM window's remaining value %s (Max QOMX)", extra, c.ValueRemaining)
		}
		out.ValueRemaining = new(big.Int).Sub(c.ValueRemaining, extra)
	}
	return out, nil
}

// CappedAllowanceStoreKey returns the store key for an owner's capped-window
// approval marker.
func CappedAllowanceStoreKey(addr []byte) []byte {
	return prefixedStoreKey(KeyPrefixCappedAllowance, addr)
}

func (c EVMWindowCaps) clone() EVMWindowCaps {
	out := c
	if c.ValueRemaining != nil {
		out.ValueRemaining = new(big.Int).Set(c.ValueRemaining)
	}
	if c.MaxValuePerTx != nil {
		out.MaxValuePerTx = new(big.Int).Set(c.MaxValuePerTx)
	}
	out.AllowedTargets = append([][20]byte(nil), c.AllowedTargets...)
	return out
}

// NewEVMWindowCaps builds the stored record for a validated request.
func NewEVMWindowCaps(expiry int64, r EVMWindowCapsRequest) EVMWindowCaps {
	return EVMWindowCaps{
		Expiry:         expiry,
		TxRemaining:    r.MaxTxCount,
		ValueRemaining: new(big.Int).Set(r.MaxValue),
		MaxValuePerTx:  new(big.Int).Set(r.MaxValuePerTx),
		AllowedTargets: append([][20]byte(nil), r.AllowedTargets...),
	}
}

// EncodeEVMWindowCaps encodes caps for the KV store:
// version(1) | expiry(8) | txRemaining(8) | valueRemaining(32) |
// maxValuePerTx(32) | n(1) | n x 20-byte targets. At most 242 bytes.
func EncodeEVMWindowCaps(c EVMWindowCaps) ([]byte, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	buf := make([]byte, evmWindowCapsFixedLen+20*len(c.AllowedTargets))
	buf[0] = evmWindowCapsVersion
	binary.BigEndian.PutUint64(buf[1:9], uint64(c.Expiry)) //#nosec G115 -- validated positive
	binary.BigEndian.PutUint64(buf[9:17], c.TxRemaining)
	c.ValueRemaining.FillBytes(buf[17:49])
	c.MaxValuePerTx.FillBytes(buf[49:81])
	buf[81] = byte(len(c.AllowedTargets)) //#nosec G115 -- validated <= 8
	for i, t := range c.AllowedTargets {
		copy(buf[82+20*i:], t[:])
	}
	return buf, nil
}

// DecodeEVMWindowCaps decodes a record written by EncodeEVMWindowCaps.
func DecodeEVMWindowCaps(bz []byte) (EVMWindowCaps, error) {
	if len(bz) < evmWindowCapsFixedLen || bz[0] != evmWindowCapsVersion {
		return EVMWindowCaps{}, errorsmod.Wrap(ErrInvalidEVMWindow, "caps record has an unknown encoding")
	}
	n := int(bz[81])
	if n > MaxEVMWindowAllowedTargets || len(bz) != evmWindowCapsFixedLen+20*n {
		return EVMWindowCaps{}, errorsmod.Wrap(ErrInvalidEVMWindow, "caps record has a bad length")
	}
	c := EVMWindowCaps{
		Expiry:         int64(binary.BigEndian.Uint64(bz[1:9])), //#nosec G115 -- validated below
		TxRemaining:    binary.BigEndian.Uint64(bz[9:17]),
		ValueRemaining: new(big.Int).SetBytes(bz[17:49]),
		MaxValuePerTx:  new(big.Int).SetBytes(bz[49:81]),
	}
	for i := 0; i < n; i++ {
		var t [20]byte
		copy(t[:], bz[82+20*i:82+20*(i+1)])
		c.AllowedTargets = append(c.AllowedTargets, t)
	}
	if err := c.Validate(); err != nil {
		return EVMWindowCaps{}, err
	}
	return c, nil
}

// EVMWindowCapsStoreKey returns the store key for an account's caps record.
func EVMWindowCapsStoreKey(addr []byte) []byte {
	return prefixedStoreKey(KeyPrefixEVMWindowCaps, addr)
}

func u256Bytes(v *big.Int) []byte {
	out := make([]byte, 32)
	v.FillBytes(out)
	return out
}

// OpenEVMWindowCappedSignBytes is the payload signed by openEVMWindowCapped.
// Fields after the domain are uint32-BE length-prefixed: the 20-byte sender,
// the Cosmos chain ID, the 8-byte BE Ethereum tx nonce, the 8-byte BE EVM
// chain ID, the 20-byte precompile address, the 8-byte BE maxTxCount, the
// 32-byte BE maxValue, the 32-byte BE maxValuePerTx, and the target list as
// 1-byte count followed by count x 20-byte addresses (sorted ascending).
// When r.Duration > 0 (openEVMWindowSession) the domain is
// OpenEVMWindowSessionDomain and the 8-byte BE duration is inserted after the
// precompile address.
func OpenEVMWindowCappedSignBytes(addr []byte, cosmosChainID string, txNonce, evmChainID uint64, precompileAddr []byte, r EVMWindowCapsRequest) ([]byte, error) {
	if len(precompileAddr) != 20 {
		return nil, errorsmod.Wrapf(ErrInvalidProof, "open-window precompile address must be 20 bytes, got %d", len(precompileAddr))
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	nonce := make([]byte, 8)
	binary.BigEndian.PutUint64(nonce, txNonce)
	evm := make([]byte, 8)
	binary.BigEndian.PutUint64(evm, evmChainID)
	maxTx := make([]byte, 8)
	binary.BigEndian.PutUint64(maxTx, r.MaxTxCount)
	targets := make([]byte, 1+20*len(r.AllowedTargets))
	targets[0] = byte(len(r.AllowedTargets)) //#nosec G115 -- validated <= 8
	for i, t := range r.AllowedTargets {
		copy(targets[1+20*i:], t[:])
	}
	if r.Duration > 0 {
		dur := make([]byte, 8)
		binary.BigEndian.PutUint64(dur, r.Duration)
		return domainSignBytes(OpenEVMWindowSessionDomain, addr, cosmosChainID, nonce, evm, precompileAddr, dur, maxTx, u256Bytes(r.MaxValue), u256Bytes(r.MaxValuePerTx), targets)
	}
	return domainSignBytes(OpenEVMWindowCappedDomain, addr, cosmosChainID, nonce, evm, precompileAddr, maxTx, u256Bytes(r.MaxValue), u256Bytes(r.MaxValuePerTx), targets)
}

// CloseEVMWindowSignBytes is the payload signed by closeEVMWindow: the
// sender, Cosmos chain ID, 8-byte BE tx nonce, 8-byte BE EVM chain ID, and
// the 20-byte precompile address, uint32-BE length-prefixed.
func CloseEVMWindowSignBytes(addr []byte, cosmosChainID string, txNonce, evmChainID uint64, precompileAddr []byte) ([]byte, error) {
	if len(precompileAddr) != 20 {
		return nil, errorsmod.Wrapf(ErrInvalidProof, "close-window precompile address must be 20 bytes, got %d", len(precompileAddr))
	}
	nonce := make([]byte, 8)
	binary.BigEndian.PutUint64(nonce, txNonce)
	evm := make([]byte, 8)
	binary.BigEndian.PutUint64(evm, evmChainID)
	return domainSignBytes(CloseEVMWindowDomain, addr, cosmosChainID, nonce, evm, precompileAddr)
}
