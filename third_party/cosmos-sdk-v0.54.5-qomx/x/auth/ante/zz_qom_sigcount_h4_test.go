package ante

import (
	"testing"

	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
)

func TestQOMCountSubKeysNilIsZero(t *testing.T) {
	if CountSubKeys(nil) != 0 {
		t.Fatal("historical CountSubKeys(nil) must stay 0")
	}
	pk := secp256k1.GenPrivKey().PubKey()
	if CountSubKeys(pk) != 1 {
		t.Fatal("single key must count as 1")
	}
	var _ cryptotypes.PubKey = pk
}

func TestQOMH4SigCountHookDefaultNil(t *testing.T) {
	if QOMHardeningV4Active != nil {
		t.Fatal("hook must be nil until the QOM app wires it")
	}
}
