package pqauth

import (
	"encoding/binary"
	"testing"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func canonicalCalldata(sel uint32, payloads ...[]byte) []byte {
	out := make([]byte, 4)
	binary.BigEndian.PutUint32(out, sel)
	off := 32 * len(payloads)
	for _, p := range payloads {
		w := make([]byte, 32)
		binary.BigEndian.PutUint64(w[24:], uint64(off))
		out = append(out, w...)
		off += 32 + ((len(p)+31)/32)*32
	}
	for _, p := range payloads {
		w := make([]byte, 32)
		binary.BigEndian.PutUint64(w[24:], uint64(len(p)))
		out = append(out, w...)
		out = append(out, p...)
		out = append(out, make([]byte, (32-len(p)%32)%32)...)
	}
	return out
}

// FuzzPrecompileInput feeds arbitrary calldata through the precompile's
// ABI-level input handling: RequiredGas, method lookup, ABI decoding, and the
// exact-length / canonical policy. Nothing may panic, and anything the policy
// accepts must decode to the exact ML-DSA sizes.
func FuzzPrecompileInput(f *testing.F) {
	pk := make([]byte, pqauthtypes.MLDSA87PubKeySize)
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	f.Add(canonicalCalldata(evmtypes.PQAuthRegisterAndOpenSelector, pk, sig))
	f.Add(canonicalCalldata(evmtypes.PQAuthRotateSelector, pk, sig, sig))
	f.Add(canonicalCalldata(evmtypes.PQAuthOpenEVMWindowSelector, sig))
	f.Add([]byte{0xc3, 0xc5, 0xa5, 0x47})
	f.Add([]byte{})
	p := Precompile{ABI: ABI}
	f.Fuzz(func(t *testing.T, input []byte) {
		_ = p.RequiredGas(input)
		if len(input) < 4 {
			return
		}
		m, err := p.MethodById(input[:4])
		if err != nil {
			return
		}
		args, uerr := m.Inputs.Unpack(input[4:])
		if !p.IsTransaction(m) {
			return
		}
		want, err := exactCalldataLen(m.Name, input)
		if err != nil {
			t.Fatalf("tx method without exact length: %v", err)
		}
		if len(input) != want || !evmtypes.IsCanonicalPQAuthTxCalldata(input) {
			return
		}
		if uerr != nil {
			t.Fatalf("policy accepted input that does not ABI-decode: %v", uerr)
		}
		sizes := map[string][]int{
			RegisterMethod: {len(pk), len(sig)}, RegisterAndOpenWindowMethod: {len(pk), len(sig)},
			RotateMethod: {len(pk), len(sig), len(sig)}, OpenEVMWindowMethod: {len(sig)},
		}[m.Name]
		for i, s := range sizes {
			b, err := bytesArg(args, i, "x")
			if err != nil || len(b) != s {
				t.Fatalf("%s arg %d: want %d bytes, got %d (%v)", m.Name, i, s, len(b), err)
			}
		}
	})
}
