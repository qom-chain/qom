package types

import (
	"testing"

	ics23 "github.com/cosmos/ics23/go"
)

func TestQOMRejectCompressedOrBatch(t *testing.T) {
	compressed := &ics23.CommitmentProof{Proof: &ics23.CommitmentProof_Compressed{Compressed: &ics23.CompressedBatchProof{}}}
	if err := RejectCompressedOrBatch([]*ics23.CommitmentProof{compressed}); err == nil {
		t.Fatal("compressed proof must be rejected")
	}
	batch := &ics23.CommitmentProof{Proof: &ics23.CommitmentProof_Batch{Batch: &ics23.BatchProof{}}}
	if err := RejectCompressedOrBatch([]*ics23.CommitmentProof{batch}); err == nil {
		t.Fatal("batch proof must be rejected")
	}
	exist := &ics23.CommitmentProof{Proof: &ics23.CommitmentProof_Exist{Exist: &ics23.ExistenceProof{}}}
	if err := RejectCompressedOrBatch([]*ics23.CommitmentProof{exist}); err != nil {
		t.Fatalf("existence proof must pass the encoding check: %v", err)
	}
}

func TestQOMValidateExistBeforeCalculate(t *testing.T) {
	proof := &ics23.CommitmentProof{Proof: &ics23.CommitmentProof_Exist{Exist: &ics23.ExistenceProof{}}}
	if err := validateExistBeforeCalculate(proof, ics23.IavlSpec); err == nil {
		t.Fatal("existence proof without a leaf must fail the spec check before Calculate")
	}
}
