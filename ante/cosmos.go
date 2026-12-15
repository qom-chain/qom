package ante

import (
	cosmosante "github.com/cosmos/evm/ante/cosmos"
	evmante "github.com/cosmos/evm/ante/evm"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	ibcante "github.com/cosmos/ibc-go/v11/modules/core/ante"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/auth/ante"
	sdkvesting "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"
)

// newCosmosAnteHandler creates the default ante handler for Cosmos transactions
func newCosmosAnteHandler(ctx sdk.Context, options HandlerOptions) sdk.AnteHandler {
	feemarketParams := options.FeeMarketKeeper.GetParams(ctx)
	var txFeeChecker ante.TxFeeChecker
	if options.DynamicFeeChecker {
		txFeeChecker = evmante.NewDynamicFeeChecker(&feemarketParams)
	}

	// QOM hardening v3 (QOM-SEC-53): per-tx account cache for the decorators
	// below; installed by AccountCacheDecorator (CheckTx at any height, all
	// modes from H3), pass-through otherwise.
	ak := cosmosante.NewCachedAccountKeeper(options.AccountKeeper)

	return sdk.ChainAnteDecorators(
		cosmosante.NewRejectMessagesDecorator(), // reject MsgEthereumTxs
		cosmosante.NewAuthzLimiterDecorator(append( // disable the Msg types that cannot be included on an authz.MsgExec msgs field
			[]string{
				sdk.MsgTypeURL(&evmtypes.MsgEthereumTx{}),
				sdk.MsgTypeURL(&sdkvesting.MsgCreateVestingAccount{}),
			},
			cosmosante.PQAuthzDisabledMsgURLs()...,
		)...),
		ante.NewSetUpContextDecorator(),
		cosmosante.NewAccountCacheDecorator(),
		ante.NewExtensionOptionsDecorator(options.ExtensionOptionChecker),
		ante.NewValidateBasicDecorator(),
		ante.NewTxTimeoutHeightDecorator(),
		ante.NewValidateMemoDecorator(ak),
		cosmosante.NewMinGasPriceDecorator(&feemarketParams),
		ante.NewConsumeGasForTxSizeDecorator(ak),
		ante.NewDeductFeeDecorator(ak, options.BankKeeper, options.FeegrantKeeper, txFeeChecker),
		// QOM hardening v3: bound ModeInfo nesting before GetSignaturesV2 (QOM-SEC-39)
		cosmosante.NewModeInfoDepthDecorator(),
		// QOM hardening v3: refuse SIGN_MODE_TEXTUAL before any rendering (QOM-SEC-44)
		cosmosante.NewTextualSignModeDecorator(),
		// QOM hardening v3: bound ICS-20 TransferAuthorization allow lists at H3 (QOM-SEC-45)
		cosmosante.NewTransferAuthzLimitDecorator(),
		// SetPubKeyDecorator must be called before all signature verification decorators
		ante.NewSetPubKeyDecorator(ak),
		ante.NewValidateSigCountDecorator(ak),
		ante.NewSigGasConsumeDecorator(ak, options.SigGasConsumer),
		ante.NewSigVerificationDecorator(ak, options.SignModeHandler),
		cosmosante.NewEIP712SignDocFieldsDecorator(ak, options.SignModeHandler),
		cosmosante.NewMLDSASigDecorator(ak, options.PQAuthKeeper, options.SignModeHandler, options.AuthzKeeper, options.Cdc),
		ante.NewIncrementSequenceDecorator(ak),
		ibcante.NewRedundantRelayDecorator(options.IBCKeeper),
	)
}
