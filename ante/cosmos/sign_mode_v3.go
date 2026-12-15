package cosmos

import (
	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// TextualSignModeDecorator rejects transactions that carry a
// SIGN_MODE_TEXTUAL signer (at any ModeInfo nesting level) before
// SigVerificationDecorator renders the textual sign bytes.
//
// QOM hardening v3 (QOM-SEC-44): SIGN_MODE_TEXTUAL is refused before any
// rendering work, which keeps ante cost bounded for transactions using it.
// The mode is not needed on QOM.
// No QOM client signs with TEXTUAL (portal, vault, CLI default and Ledger
// paths use DIRECT, LEGACY_AMINO_JSON/EIP-712 or EVM txs).
//
// Active in CheckTx/ReCheckTx and simulate (node-local: this node never
// renders TEXTUAL), and in every mode from the hardening v3 activation height
// (consensus). Before that height DeliverTx keeps the v1.1.0 behaviour, so
// blocks below H3 execute identically.
type TextualSignModeDecorator struct{}

func NewTextualSignModeDecorator() TextualSignModeDecorator { return TextualSignModeDecorator{} }

func (TextualSignModeDecorator) AnteHandle(ctx sdk.Context, sdkTx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if ctx.IsCheckTx() || ctx.IsReCheckTx() || simulate || pqauthtypes.HardeningV3Active(ctx.BlockHeight()) {
		if p, ok := sdkTx.(protoTxProvider); ok {
			if ptx := p.GetProtoTx(); ptx != nil && ptx.AuthInfo != nil {
				for _, si := range ptx.AuthInfo.SignerInfos {
					if si != nil && modeInfoHasTextual(si.ModeInfo, MaxModeInfoDepth+1) {
						return ctx, errorsmod.Wrap(sdkerrors.ErrNotSupported, "SIGN_MODE_TEXTUAL is not accepted on this chain; sign with SIGN_MODE_DIRECT or SIGN_MODE_LEGACY_AMINO_JSON")
					}
				}
			}
		}
	}
	return next(ctx, sdkTx, simulate)
}

// modeInfoHasTextual reports whether mi or any nested multisig child uses
// SIGN_MODE_TEXTUAL. It descends at most limit levels; deeper trees are
// rejected by ModeInfoDepthDecorator, which runs first.
func modeInfoHasTextual(mi *tx.ModeInfo, limit int) bool {
	if mi == nil || limit <= 0 {
		return false
	}
	switch s := mi.Sum.(type) {
	case *tx.ModeInfo_Single_:
		return s.Single != nil && s.Single.Mode == signing.SignMode_SIGN_MODE_TEXTUAL
	case *tx.ModeInfo_Multi_:
		if s.Multi == nil {
			return false
		}
		for _, child := range s.Multi.ModeInfos {
			if modeInfoHasTextual(child, limit-1) {
				return true
			}
		}
	}
	return false
}
