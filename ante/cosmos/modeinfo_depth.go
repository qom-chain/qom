package cosmos

import (
	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// MaxModeInfoDepth is the deepest ModeInfo tree SetPubKeyDecorator can ever
// accept: its flattenSignatures rejects signature data nested deeper than
// depth index 2, i.e. more than three ModeInfo levels.
const MaxModeInfoDepth = 3

// ModeInfoDepthDecorator rejects signer infos whose ModeInfo nesting exceeds
// MaxModeInfoDepth before SetPubKeyDecorator calls GetSignaturesV2.
//
// QOM hardening v3 (QOM-SEC-39): GetSignaturesV2 proto-decodes the signature
// blob once per ModeInfo_Multi level, so the nesting is bounded first.
// flattenSignatures already rejects anything deeper than MaxModeInfoDepth
// ("max depth of 2 reached"), so every tx refused here was refused anyway;
// this rejects it first, with the same error code.
//
// Active in CheckTx/ReCheckTx (node-local) and in every mode from the
// hardening v3 activation height. Before that height DeliverTx keeps the
// upstream path, because an error raised earlier can differ in code from the
// one the full decode would have hit first for some malformed shapes.
type ModeInfoDepthDecorator struct{}

func NewModeInfoDepthDecorator() ModeInfoDepthDecorator { return ModeInfoDepthDecorator{} }

type protoTxProvider interface {
	GetProtoTx() *tx.Tx
}

func (ModeInfoDepthDecorator) AnteHandle(ctx sdk.Context, sdkTx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if ctx.IsCheckTx() || ctx.IsReCheckTx() || pqauthtypes.HardeningV3Active(ctx.BlockHeight()) {
		if p, ok := sdkTx.(protoTxProvider); ok {
			if ptx := p.GetProtoTx(); ptx != nil && ptx.AuthInfo != nil {
				for _, si := range ptx.AuthInfo.SignerInfos {
					if si != nil && modeInfoDepthExceeds(si.ModeInfo, MaxModeInfoDepth) {
						return ctx, errorsmod.Wrap(sdkerrors.ErrTooManySignatures, "max depth of 2 reached")
					}
				}
			}
		}
	}
	return next(ctx, sdkTx, simulate)
}

// modeInfoDepthExceeds reports whether mi has more than limit levels. It
// never descends more than limit+1 levels.
func modeInfoDepthExceeds(mi *tx.ModeInfo, limit int) bool {
	if mi == nil {
		return false
	}
	if limit <= 0 {
		return true
	}
	if multi, ok := mi.Sum.(*tx.ModeInfo_Multi_); ok && multi.Multi != nil {
		for _, child := range multi.Multi.ModeInfos {
			if modeInfoDepthExceeds(child, limit-1) {
				return true
			}
		}
	}
	return false
}
