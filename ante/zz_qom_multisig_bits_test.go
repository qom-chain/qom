package ante

import (
	"math"
	"testing"
	"time"

	kmultisig "github.com/cosmos/cosmos-sdk/crypto/keys/multisig"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	cryptotypes "github.com/cosmos/cosmos-sdk/crypto/types"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

func TestQOMMultisigHugeBitArrayCount(t *testing.T) {
	pks := []cryptotypes.PubKey{secp256k1.GenPrivKey().PubKey(), secp256k1.GenPrivKey().PubKey()}
	pk := kmultisig.NewLegacyAminoPubKey(2, pks)
	mk := func(extra uint32) *signing.MultiSignatureData {
		return &signing.MultiSignatureData{
			BitArray: &cryptotypes.CompactBitArray{ExtraBitsStored: extra, Elems: []byte{0xC0}},
			Signatures: []signing.SignatureData{
				&signing.SingleSignatureData{SignMode: signing.SignMode_SIGN_MODE_DIRECT, Signature: make([]byte, 64)},
				&signing.SingleSignatureData{SignMode: signing.SignMode_SIGN_MODE_DIRECT, Signature: make([]byte, 64)},
			},
		}
	}
	params := authtypes.DefaultParams()
	m1 := storetypes.NewInfiniteGasMeter()
	if err := ConsumeMultisignatureVerificationGas(m1, mk(2), pk, params, 0); err != nil {
		t.Fatal(err)
	}
	m2 := storetypes.NewInfiniteGasMeter()
	start := time.Now()
	if err := ConsumeMultisignatureVerificationGas(m2, mk(math.MaxUint32), pk, params, 0); err != nil {
		t.Fatal(err)
	}
	el := time.Since(start)
	if m1.GasConsumed() != m2.GasConsumed() {
		t.Fatalf("gas differs: %d vs %d", m1.GasConsumed(), m2.GasConsumed())
	}
	if el > 10*time.Millisecond {
		t.Fatalf("too slow: %v", el)
	}
	t.Logf("extra_bits_stored=MaxUint32: %v, gas %d (same as well-formed)", el, m2.GasConsumed())
}
