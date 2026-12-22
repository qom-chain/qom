package types

import (
	ics23 "github.com/cosmos/ics23/go"

	errorsmod "cosmossdk.io/errors"
)

// QOMHardeningV4Active is wired by the QOM app to its H4 activation check.
var QOMHardeningV4Active func(height int64) bool

func qomH4(height int64) bool {
	return QOMHardeningV4Active != nil && QOMHardeningV4Active(height)
}

// RejectCompressedOrBatch refuses ICS-23 compressed and batch proofs. Those
// encodings expand before any spec check and are not produced by the SDK
// IAVL / Tendermint provers used on QOM.
func RejectCompressedOrBatch(proofs []*ics23.CommitmentProof) error {
	for i, proof := range proofs {
		if proof == nil {
			return errorsmod.Wrapf(ErrInvalidProof, "nil proof at index %d", i)
		}
		if proof.GetCompressed() != nil {
			return errorsmod.Wrapf(ErrInvalidProof, "compressed proof at index %d is not accepted", i)
		}
		if proof.GetBatch() != nil {
			return errorsmod.Wrapf(ErrInvalidProof, "batch proof at index %d is not accepted", i)
		}
	}
	return nil
}

func validateExistBeforeCalculate(proof *ics23.CommitmentProof, spec *ics23.ProofSpec) error {
	ep := proof.GetExist()
	if ep == nil {
		return errorsmod.Wrapf(ErrInvalidProof, "commitment proof must be existence proof, got compressed=%v batch=%v", proof.GetCompressed() != nil, proof.GetBatch() != nil)
	}
	if err := ep.CheckAgainstSpec(spec); err != nil {
		return errorsmod.Wrapf(ErrInvalidProof, "existence proof failed spec check: %v", err)
	}
	return nil
}

func validateNonexistBeforeCalculate(proof *ics23.CommitmentProof, spec *ics23.ProofSpec) error {
	np := proof.GetNonexist()
	if np == nil {
		return errorsmod.Wrap(ErrInvalidProof, "commitment proof must be non-existence proof")
	}
	if np.Left != nil {
		if err := np.Left.CheckAgainstSpec(spec); err != nil {
			return errorsmod.Wrapf(ErrInvalidProof, "non-existence left proof failed spec check: %v", err)
		}
	}
	if np.Right != nil {
		if err := np.Right.CheckAgainstSpec(spec); err != nil {
			return errorsmod.Wrapf(ErrInvalidProof, "non-existence right proof failed spec check: %v", err)
		}
	}
	return nil
}
