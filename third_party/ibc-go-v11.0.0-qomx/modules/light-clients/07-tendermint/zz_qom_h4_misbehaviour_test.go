package tendermint

import (
	"testing"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
)

func TestQOMMisbehaviourCapAtH4(t *testing.T) {
	prev := QOMHardeningV4Active
	QOMHardeningV4Active = func(height int64) bool { return height >= 10 }
	defer func() { QOMHardeningV4Active = prev }()

	sigs := make([]cmtproto.CommitSig, MaxMisbehaviourCommitSigs+1)
	h := &Header{
		SignedHeader: &cmtproto.SignedHeader{
			Header: &cmtproto.Header{ChainID: "chain-1", Height: 2},
			Commit: &cmtproto.Commit{Signatures: sigs, Height: 2},
		},
		ValidatorSet:      &cmtproto.ValidatorSet{},
		TrustedValidators: &cmtproto.ValidatorSet{},
	}
	m := Misbehaviour{ClientId: "07-tendermint-0", Header1: h, Header2: h}

	if err := m.ValidateBasicAtHeight(9); err == nil {
		t.Fatal("below H4 the historical ValidateBasic path still runs and should fail this malformed header")
	}
	err := m.ValidateBasicAtHeight(10)
	if err == nil {
		t.Fatal("H4 must reject an oversized commit before VerifyCommitLight")
	}
}
