package mempool_test

import (
	"bytes"
	"testing"

	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	"github.com/cosmos/cosmos-sdk/types/mempool"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	authsigning "github.com/cosmos/cosmos-sdk/x/auth/signing"
)

type qomSigTx struct {
	authsigning.SigVerifiableTx
	sigs    []signing.SignatureV2
	signers [][]byte
}

func (t qomSigTx) GetSignaturesV2() ([]signing.SignatureV2, error) { return t.sigs, nil }
func (t qomSigTx) GetSigners() ([][]byte, error)                    { return t.signers, nil }

func TestQOMSignerExtractionNilPubKey(t *testing.T) {
	pk := secp256k1.GenPrivKey().PubKey()
	other := []byte("01234567890123456789")
	tx := qomSigTx{
		sigs:    []signing.SignatureV2{{PubKey: pk, Sequence: 3}, {PubKey: nil, Sequence: 7}},
		signers: [][]byte{pk.Address().Bytes(), other},
	}
	got, err := mempool.NewDefaultSignerExtractionAdapter().GetSigners(tx)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[0].Signer, pk.Address().Bytes()) || got[0].Sequence != 3 {
		t.Fatalf("signer 0 wrong: %+v", got[0])
	}
	if !bytes.Equal(got[1].Signer, other) || got[1].Sequence != 7 {
		t.Fatalf("signer 1 wrong: %+v", got[1])
	}
	// nil key with no matching message signer is an error, not a panic
	tx.signers = tx.signers[:1]
	if _, err := mempool.NewDefaultSignerExtractionAdapter().GetSigners(tx); err == nil {
		t.Fatal("expected error")
	}
}
