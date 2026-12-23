package mempool

import (
	"fmt"

	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	ibctm "github.com/cosmos/ibc-go/v11/modules/light-clients/07-tendermint"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/tx"
	authsigning "github.com/cosmos/cosmos-sdk/x/auth/signing"
	"github.com/cosmos/cosmos-sdk/x/authz"
)

const (
	// admissionTxSigLimit matches the default auth tx_sig_limit. Admission
	// rejects a tx that already exceeds this count before ValidateBasic.
	admissionTxSigLimit = 7
	// admissionMaxAuthzDepth matches the ante authz nesting cap.
	admissionMaxAuthzDepth = 7
)

type protoTxProvider interface {
	GetProtoTx() *tx.Tx
}

// admissionGuards runs node-local checks before message ValidateBasic.
// These checks must not live in the shared ante handler: ProcessProposal and
// FinalizeBlock use that handler, and changing it would change consensus
// before H4.
func admissionGuards(sdkTx sdk.Tx) error {
	if sdkTx == nil {
		return nil
	}
	if err := admissionSignerCount(sdkTx); err != nil {
		return err
	}
	return admissionMisbehaviourCaps(sdkTx.GetMsgs(), 1)
}

func admissionSignerCount(sdkTx sdk.Tx) error {
	count := 0
	if p, ok := sdkTx.(protoTxProvider); ok {
		if ptx := p.GetProtoTx(); ptx != nil && ptx.AuthInfo != nil {
			for _, si := range ptx.AuthInfo.SignerInfos {
				if si == nil {
					count++
				} else {
					count += modeInfoSigCount(si.ModeInfo, 0)
				}
				if count > admissionTxSigLimit {
					return fmt.Errorf("admission: signatures: %d, limit: %d", count, admissionTxSigLimit)
				}
			}
			return nil
		}
	}
	sigTx, ok := sdkTx.(authsigning.SigVerifiableTx)
	if !ok {
		return nil
	}
	sigs, err := sigTx.GetSignaturesV2()
	if err != nil {
		return err
	}
	if len(sigs) > admissionTxSigLimit {
		return fmt.Errorf("admission: signatures: %d, limit: %d", len(sigs), admissionTxSigLimit)
	}
	return nil
}

func modeInfoSigCount(mi *tx.ModeInfo, depth int) int {
	if mi == nil {
		return 1
	}
	if depth > 3 {
		return admissionTxSigLimit + 1
	}
	if multi, ok := mi.Sum.(*tx.ModeInfo_Multi_); ok && multi.Multi != nil {
		n := 0
		for _, child := range multi.Multi.ModeInfos {
			n += modeInfoSigCount(child, depth+1)
		}
		if n == 0 {
			return 1
		}
		return n
	}
	return 1
}

func admissionMisbehaviourCaps(msgs []sdk.Msg, depth int) error {
	if depth > admissionMaxAuthzDepth {
		return fmt.Errorf("admission: nested messages deeper than %d", admissionMaxAuthzDepth)
	}
	for _, msg := range msgs {
		switch m := msg.(type) {
		case *authz.MsgExec:
			inner, err := m.GetMessages()
			if err != nil {
				return err
			}
			if err := admissionMisbehaviourCaps(inner, depth+1); err != nil {
				return err
			}
		case *clienttypes.MsgUpdateClient:
			if m.ClientMessage == nil {
				continue
			}
			clientMsg, err := clienttypes.UnpackClientMessage(m.ClientMessage)
			if err != nil {
				continue
			}
			switch cm := clientMsg.(type) {
			case *ibctm.Misbehaviour:
				if err := capAdmissionHeader(cm.Header1); err != nil {
					return err
				}
				if err := capAdmissionHeader(cm.Header2); err != nil {
					return err
				}
			case *ibctm.Header:
				if err := capAdmissionHeader(cm); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func capAdmissionHeader(h *ibctm.Header) error {
	if h == nil {
		return nil
	}
	if h.Commit != nil && len(h.Commit.Signatures) > ibctm.MaxMisbehaviourCommitSigs {
		return fmt.Errorf("admission: commit has %d signatures, max %d", len(h.Commit.Signatures), ibctm.MaxMisbehaviourCommitSigs)
	}
	if h.ValidatorSet != nil && len(h.ValidatorSet.Validators) > ibctm.MaxMisbehaviourValidators {
		return fmt.Errorf("admission: validator set has %d validators, max %d", len(h.ValidatorSet.Validators), ibctm.MaxMisbehaviourValidators)
	}
	if h.TrustedValidators != nil && len(h.TrustedValidators.Validators) > ibctm.MaxMisbehaviourValidators {
		return fmt.Errorf("admission: trusted validator set has %d validators, max %d", len(h.TrustedValidators.Validators), ibctm.MaxMisbehaviourValidators)
	}
	return nil
}

// txBytesForRecheck encodes tx when the converter can, otherwise returns nil.
func txBytesForRecheck(converter TxConverter, sdkTx sdk.Tx) []byte {
	if converter == nil || sdkTx == nil {
		return nil
	}
	enc, ok := converter.(interface {
		CosmosTx(sdk.Tx) ([]byte, error)
	})
	if !ok {
		return nil
	}
	bz, err := enc.CosmosTx(sdkTx)
	if err != nil {
		return nil
	}
	return bz
}
