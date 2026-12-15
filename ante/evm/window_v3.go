package evm

import (
	"math/big"

	ethtypes "github.com/ethereum/go-ethereum/core/types"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

const (
	// MaxExemptPQAuthGas bounds the gas limit of an exempt 0x0402 management
	// call (open, open capped/session, close, rotate) from the hardening v3
	// height. The fee of these calls is bounded independently of the ML-DSA-87
	// authorization, which covers the nonce and caps.
	// The bound leaves ample room for every legitimate call.
	// The heaviest call (rotate: two 4,627-byte
	// signatures, a 2,592-byte key and two ML-DSA verifications) stays well
	// below this.
	MaxExemptPQAuthGas uint64 = 3_000_000
	// MaxExemptPQAuthFeeCapMultiplier bounds the fee cap (or legacy gas price)
	// of an exempt call to this multiple of the current base fee, so the owner
	// can always get a management call in, and the worst-case fee burned per
	// captured signature is MaxExemptPQAuthGas x 10 x baseFee.
	MaxExemptPQAuthFeeCapMultiplier int64 = 10
)

// maxExemptPQAuthFeeNoBaseFee is the absolute bound (gas limit x fee cap, in
// the 18-decimal EVM unit) used when no base fee is available: 1 QOMX.
var maxExemptPQAuthFeeNoBaseFee = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)

type baseFeeKeeper interface {
	GetBaseFee(ctx sdk.Context) *big.Int
}

// usedKeyKeeper is implemented by the production x/pqauth keeper.
type usedKeyKeeper interface {
	IsAccountMLDSAKeyUsed(ctx sdk.Context, addr sdk.AccAddress, pubKey []byte) bool
}

// checkExemptFeeBound enforces the hardening v3 fee bound on an exempt
// 0x0402 management call. Below the activation height it is a no-op.
func (d EVMWindowDecorator) checkExemptFeeBound(ctx sdk.Context, ethTx *ethtypes.Transaction) error {
	if !pqauthtypes.HardeningV3Active(ctx.BlockHeight()) {
		return nil
	}
	if ethTx.Gas() > MaxExemptPQAuthGas {
		return errorsmod.Wrapf(errortypes.ErrInvalidRequest, "pqauth management call gas limit %d exceeds %d (the ML-DSA authorisation does not sign the fee)", ethTx.Gas(), MaxExemptPQAuthGas)
	}
	feeCap := ethTx.GasFeeCap() // legacy and access-list txs return the gas price
	var baseFee *big.Int
	if bk, ok := d.code.(baseFeeKeeper); ok {
		baseFee = bk.GetBaseFee(ctx)
	}
	if baseFee != nil && baseFee.Sign() > 0 {
		limit := new(big.Int).Mul(baseFee, big.NewInt(MaxExemptPQAuthFeeCapMultiplier))
		if feeCap.Cmp(limit) > 0 {
			return errorsmod.Wrapf(errortypes.ErrInvalidRequest, "pqauth management call fee cap %s exceeds %d x base fee (%s)", feeCap, MaxExemptPQAuthFeeCapMultiplier, baseFee)
		}
		return nil
	}
	total := new(big.Int).Mul(feeCap, new(big.Int).SetUint64(ethTx.Gas()))
	if total.Cmp(maxExemptPQAuthFeeNoBaseFee) > 0 {
		return errorsmod.Wrapf(errortypes.ErrInvalidRequest, "pqauth management call maximum fee %s exceeds %s", total, maxExemptPQAuthFeeNoBaseFee)
	}
	return nil
}

// checkExemptRotateTarget refuses, at admission, an exempt rotate to a key the
// account used before (hardening v3), so a replayed historical rotation
// cannot even burn fees. Fails closed if the keeper cannot answer.
func (d EVMWindowDecorator) checkExemptRotateTarget(ctx sdk.Context, sender sdk.AccAddress, newPub []byte) error {
	if !pqauthtypes.HardeningV3Active(ctx.BlockHeight()) {
		return nil
	}
	uk, ok := d.pq.(usedKeyKeeper)
	if !ok {
		return errorsmod.Wrap(errortypes.ErrLogic, "pqauth keeper does not report used ML-DSA keys")
	}
	if uk.IsAccountMLDSAKeyUsed(ctx, sender, newPub) {
		return errorsmod.Wrapf(pqauthtypes.ErrMLDSAKeyReused, "account %s", sender)
	}
	return nil
}
