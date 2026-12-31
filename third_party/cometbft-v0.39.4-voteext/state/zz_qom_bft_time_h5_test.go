package state

import (
	"testing"
	"time"

	"github.com/cometbft/cometbft/crypto/ed25519"
	"github.com/cometbft/cometbft/types"
)

func makeTestVals(powers ...int64) (*types.ValidatorSet, []*types.Validator) {
	vals := make([]*types.Validator, len(powers))
	for i, p := range powers {
		priv := ed25519.GenPrivKey()
		vals[i] = types.NewValidator(priv.PubKey(), p)
	}
	return types.NewValidatorSet(vals), vals
}

// GHSA-c32p-wcqj-j677 (Tachyon): post-H5 MedianTimeForHeight ignores BlockIDFlagNil
// signatures so malicious nil votes cannot shift BFT Time, while pre-H5 preserves
// exact legacy behavior for historical replay.
func TestQOMMedianTimeH5Tachyon(t *testing.T) {
	prev := QOMHardeningV5Active
	QOMHardeningV5Active = func(h int64) bool { return h >= 100 }
	defer func() { QOMHardeningV5Active = prev }()

	valSet, vals := makeTestVals(40, 30, 30)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(2 * time.Second)
	tMalicious := t0.Add(1000 * time.Hour)

	// V0 (40) commits t0, V1 (30) commits t1, V2 (30) sends BlockIDFlagNil with tMalicious.
	// Total power with nil = 100 (median 50): sorted [t0:40, t1:30, tMalicious:30] -> t1.
	// Now test with V0 (35) commit t0, V1 (35) commit t1, V2 (40) nil tMalicious:
	// Legacy (includes nil, total=110, median=55): t0(35), t1(35) -> t1;
	// With V0(30) commit t0, V1(40) commit t0, V2(30) nil tMalicious vs V0(30) commit t0, V1(35) nil tMalicious, V2(35) commit t1:
	// Make a case where nil vote directly shifts the median!
	// V0 (34) commits t0, V1 (33) commits t1, V2 (33) nil at tMalicious:
	// Legacy total=100, median=50: [t0:34, t1:33, tMalicious:33] -> 50<=34 false (rem 16), 16<=33 true -> t1.
	// Post-H5 (ignores nil) total=67, median=33: [t0:34, t1:33] -> 33<34 true -> t0!
	valSet, vals = makeTestVals(34, 33, 33)
	commit := &types.Commit{
		Height: 99,
		Signatures: []types.CommitSig{
			{BlockIDFlag: types.BlockIDFlagCommit, ValidatorAddress: vals[0].Address, Timestamp: t0},
			{BlockIDFlag: types.BlockIDFlagCommit, ValidatorAddress: vals[1].Address, Timestamp: t1},
			{BlockIDFlag: types.BlockIDFlagNil, ValidatorAddress: vals[2].Address, Timestamp: tMalicious},
		},
	}

	preH5, err := MedianTimeForHeight(commit, valSet, 99)
	if err != nil {
		t.Fatalf("pre-H5 MedianTimeForHeight: %v", err)
	}
	if !preH5.Equal(t1) {
		t.Fatalf("pre-H5 must preserve legacy behavior (got %v, want %v)", preH5, t1)
	}

	postH5, err := MedianTimeForHeight(commit, valSet, 100)
	if err != nil {
		t.Fatalf("post-H5 MedianTimeForHeight: %v", err)
	}
	if !postH5.Equal(t0) {
		t.Fatalf("post-H5 must ignore BlockIDFlagNil (got %v, want %v)", postH5, t0)
	}
}

// GHSA-xhmq-g59g-c4cv: post-H5 WeightedMedianStrict uses strict < on totalVotingPower/2
// instead of <=, while pre-H5 preserves exact legacy behavior.
func TestQOMWeightedMedianStrictH5(t *testing.T) {
	prev := QOMHardeningV5Active
	QOMHardeningV5Active = func(h int64) bool { return h >= 100 }
	defer func() { QOMHardeningV5Active = prev }()

	valSet, vals := makeTestVals(50, 50)
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	t1 := t0.Add(10 * time.Second)

	commit := &types.Commit{
		Height: 99,
		Signatures: []types.CommitSig{
			{BlockIDFlag: types.BlockIDFlagCommit, ValidatorAddress: vals[0].Address, Timestamp: t0},
			{BlockIDFlag: types.BlockIDFlagCommit, ValidatorAddress: vals[1].Address, Timestamp: t1},
		},
	}

	preH5, err := MedianTimeForHeight(commit, valSet, 99)
	if err != nil {
		t.Fatalf("pre-H5: %v", err)
	}
	if !preH5.Equal(t0) {
		t.Fatalf("pre-H5 exact S/2 boundary must keep legacy <= (got %v, want %v)", preH5, t0)
	}

	postH5, err := MedianTimeForHeight(commit, valSet, 100)
	if err != nil {
		t.Fatalf("post-H5: %v", err)
	}
	if !postH5.Equal(t1) {
		t.Fatalf("post-H5 exact S/2 boundary must use strict < (got %v, want %v)", postH5, t1)
	}
}
