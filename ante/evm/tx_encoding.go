package evm

import (
	"bytes"

	evmtypes "github.com/cosmos/evm/x/vm/types"

	errorsmod "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/tx"
	"github.com/cosmos/gogoproto/proto"
)

// ValidateTxEncoding rejects an Ethereum tx whose encoded bytes differ from
// the Cosmos envelope that carries only the signed message fields.
func ValidateTxEncoding(ethMsg *evmtypes.MsgEthereumTx, txBytes []byte) error {
	signedEnvelopeBytes, err := encodeSignedEnvelope(ethMsg)
	if err != nil {
		return errorsmod.Wrap(err, "failed to encode the signed tx envelope")
	}
	if !bytes.Equal(txBytes, signedEnvelopeBytes) {
		return errorsmod.Wrap(errortypes.ErrInvalidRequest, "ethereum tx envelope is not canonically encoded")
	}
	return nil
}

// encodeSignedEnvelope returns the encoding of the Cosmos tx that carries
// ethMsg with every field derived from the signed message.
func encodeSignedEnvelope(ethMsg *evmtypes.MsgEthereumTx) ([]byte, error) {
	strippedMsgAny, err := codectypes.NewAnyWithValue(&evmtypes.MsgEthereumTx{From: ethMsg.From, Raw: ethMsg.Raw})
	if err != nil {
		return nil, err
	}
	extensionOptionAny, err := codectypes.NewAnyWithValue(&evmtypes.ExtensionOptionsEthereumTx{})
	if err != nil {
		return nil, err
	}

	signedFee := ethMsg.GetFee()
	if signedFee.BitLen() > sdkmath.MaxBitLen {
		return nil, errorsmod.Wrapf(errortypes.ErrInvalidRequest, "signed fee %s exceeds the maximum coin amount", signedFee)
	}

	signedFeeAmount := sdkmath.NewIntFromBigInt(signedFee)
	signedFeeCoins := sdk.NewCoins(sdk.NewCoin(evmtypes.GetEVMCoinExtendedDenom(), signedFeeAmount))

	signedEnvelope := &tx.Tx{
		Body: &tx.TxBody{
			Messages:         []*codectypes.Any{strippedMsgAny},
			ExtensionOptions: []*codectypes.Any{extensionOptionAny},
		},
		AuthInfo: &tx.AuthInfo{
			Fee: &tx.Fee{Amount: signedFeeCoins, GasLimit: ethMsg.GetGas()},
		},
	}
	return proto.Marshal(signedEnvelope)
}
