package tendermint

import (
	errorsmod "cosmossdk.io/errors"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"

	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	host "github.com/cosmos/ibc-go/v11/modules/core/24-host"
)

// MaxMisbehaviourCommitSigs and MaxMisbehaviourValidators bound the two
// variable-length fields that VerifyCommitLight walks. CometBFT uses the
// same 10_000 vote-set ceiling (types.MaxVotesCount).
const (
	MaxMisbehaviourCommitSigs = 10_000
	MaxMisbehaviourValidators = 10_000
	MaxHeaderValidators       = 10_000
)

// QOMHardeningV4Active is wired by the QOM app to its H4 activation check.
// Nil means the historical v1.2.0 path.
var QOMHardeningV4Active func(height int64) bool

func qomH4(height int64) bool {
	return QOMHardeningV4Active != nil && QOMHardeningV4Active(height)
}

// ValidateBasicAtHeight keeps the v1.2.0 ValidateBasic path below H4. From
// H4 it applies cheap size caps and skips VerifyCommitLight; that expensive
// check runs later in VerifyClientMessage, after fees and signatures.
func (m Misbehaviour) ValidateBasicAtHeight(height int64) error {
	if !qomH4(height) {
		return m.ValidateBasic()
	}
	return m.validateBasicH4()
}

func (m Misbehaviour) validateBasicH4() error {
	if err := host.ClientIdentifierValidator(m.ClientId); err != nil {
		return errorsmod.Wrap(err, "misbehaviour client ID is invalid")
	}
	if err := m.validateBasicCheap(); err != nil {
		return err
	}
	return nil
}

func (m Misbehaviour) validateBasicCheap() error {
	if m.Header1 == nil {
		return errorsmod.Wrap(ErrInvalidHeader, "misbehaviour Header1 cannot be nil")
	}
	if m.Header2 == nil {
		return errorsmod.Wrap(ErrInvalidHeader, "misbehaviour Header2 cannot be nil")
	}
	if err := capHeaderSets(m.Header1); err != nil {
		return err
	}
	if err := capHeaderSets(m.Header2); err != nil {
		return err
	}
	if m.Header1.TrustedHeight.RevisionHeight == 0 {
		return errorsmod.Wrapf(ErrInvalidHeaderHeight, "misbehaviour Header1 cannot have zero revision height")
	}
	if m.Header2.TrustedHeight.RevisionHeight == 0 {
		return errorsmod.Wrapf(ErrInvalidHeaderHeight, "misbehaviour Header2 cannot have zero revision height")
	}
	if m.Header1.TrustedValidators == nil {
		return errorsmod.Wrap(ErrInvalidValidatorSet, "trusted validator set in Header1 cannot be empty")
	}
	if m.Header2.TrustedValidators == nil {
		return errorsmod.Wrap(ErrInvalidValidatorSet, "trusted validator set in Header2 cannot be empty")
	}
	if m.Header1.Header == nil || m.Header2.Header == nil {
		return errorsmod.Wrap(ErrInvalidHeader, "misbehaviour header cannot be nil")
	}
	if m.Header1.Header.ChainID != m.Header2.Header.ChainID {
		return errorsmod.Wrap(clienttypes.ErrInvalidMisbehaviour, "headers must have identical chainIDs")
	}
	if err := m.Header1.ValidateBasic(); err != nil {
		return errorsmod.Wrap(
			clienttypes.ErrInvalidMisbehaviour,
			errorsmod.Wrap(err, "header 1 failed validation").Error(),
		)
	}
	if err := m.Header2.ValidateBasic(); err != nil {
		return errorsmod.Wrap(
			clienttypes.ErrInvalidMisbehaviour,
			errorsmod.Wrap(err, "header 2 failed validation").Error(),
		)
	}
	if m.Header1.GetHeight().LT(m.Header2.GetHeight()) {
		return errorsmod.Wrapf(clienttypes.ErrInvalidMisbehaviour, "Header1 height is less than Header2 height (%s < %s)", m.Header1.GetHeight(), m.Header2.GetHeight())
	}
	return nil
}

func capHeaderSets(h *Header) error {
	if h == nil {
		return errorsmod.Wrap(ErrInvalidHeader, "header cannot be nil")
	}
	if err := capCommitAndVals(h.Commit, h.ValidatorSet); err != nil {
		return err
	}
	if h.TrustedValidators != nil && len(h.TrustedValidators.Validators) > MaxMisbehaviourValidators {
		return errorsmod.Wrapf(clienttypes.ErrInvalidMisbehaviour, "trusted validator set has %d validators, max %d", len(h.TrustedValidators.Validators), MaxMisbehaviourValidators)
	}
	return nil
}

func capCommitAndVals(commit *cmtproto.Commit, valSet *cmtproto.ValidatorSet) error {
	if commit != nil && len(commit.Signatures) > MaxMisbehaviourCommitSigs {
		return errorsmod.Wrapf(clienttypes.ErrInvalidMisbehaviour, "commit has %d signatures, max %d", len(commit.Signatures), MaxMisbehaviourCommitSigs)
	}
	if valSet != nil && len(valSet.Validators) > MaxMisbehaviourValidators {
		return errorsmod.Wrapf(clienttypes.ErrInvalidMisbehaviour, "validator set has %d validators, max %d", len(valSet.Validators), MaxMisbehaviourValidators)
	}
	return nil
}

// CapValidatorSetsAtHeight bounds Header validator-set lengths from H4.
// Header.ValidateBasic converts the set, so the cap runs first.
func (h Header) CapValidatorSetsAtHeight(height int64) error {
	if !qomH4(height) {
		return nil
	}
	return capHeaderSets(&h)
}

// verifyMisbehaviourCommits runs VerifyCommitLight from VerifyClientMessage
// once H4 is active. Below H4, ValidateBasic already did this check.
func verifyMisbehaviourCommits(height int64, m *Misbehaviour) error {
	if !qomH4(height) || m == nil || m.Header1 == nil || m.Header2 == nil {
		return nil
	}
	if m.Header1.Commit == nil || m.Header2.Commit == nil || m.Header1.Header == nil || m.Header2.Header == nil {
		return errorsmod.Wrap(ErrInvalidHeader, "misbehaviour header or commit cannot be nil")
	}
	blockID1, err := cmttypes.BlockIDFromProto(&m.Header1.Commit.BlockID)
	if err != nil {
		return errorsmod.Wrap(err, "invalid block ID from header 1 in misbehaviour")
	}
	blockID2, err := cmttypes.BlockIDFromProto(&m.Header2.Commit.BlockID)
	if err != nil {
		return errorsmod.Wrap(err, "invalid block ID from header 2 in misbehaviour")
	}
	if err := validCommit(m.Header1.Header.ChainID, *blockID1, m.Header1.Commit, m.Header1.ValidatorSet); err != nil {
		return err
	}
	return validCommit(m.Header2.Header.ChainID, *blockID2, m.Header2.Commit, m.Header2.ValidatorSet)
}
