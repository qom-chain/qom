package types_test

import (
	"crypto/rand"
	"encoding/binary"
	"math/big"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

var pq0402 = common.HexToAddress(evmtypes.PQAuthPrecompileAddress)

func mldsaKey(t testing.TB) (*mldsa87.PrivateKey, []byte) {
	t.Helper()
	pub, priv, err := mldsa87.GenerateKey(rand.Reader)
	require.NoError(t, err)
	bz, err := pub.MarshalBinary()
	require.NoError(t, err)
	return priv, bz
}

func mldsaSign(t testing.TB, priv *mldsa87.PrivateKey, msg []byte) []byte {
	t.Helper()
	sig := make([]byte, mldsa87.SignatureSize)
	require.NoError(t, mldsa87.SignTo(priv, msg, nil, false, sig))
	return sig
}

func callTx(to common.Address, value int64, data []byte) *ethtypes.Transaction {
	return ethtypes.NewTx(&ethtypes.LegacyTx{To: &to, Value: big.NewInt(value), Gas: 1_000_000, GasPrice: big.NewInt(1), Data: data})
}

func TestDecodeExemptCanonicalOnly(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	for i := range sig {
		sig[i] = byte(i)
	}
	pub := make([]byte, pqauthtypes.MLDSA87PubKeySize)
	open := exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, sig)
	rot := exactBytesCalldata(evmtypes.PQAuthRotateSelector, pub, sig, sig)

	c, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, open))
	require.True(t, ok)
	require.Equal(t, sig, c.Signature)
	c, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, rot))
	require.True(t, ok)
	require.Equal(t, pub, c.NewPubKey)
	require.Equal(t, sig, c.OldSignature)
	require.Equal(t, sig, c.NewSignature)

	mut := func(src []byte, i int, b byte) []byte {
		out := append([]byte{}, src...)
		out[i] = b
		return out
	}
	bad := map[string][]byte{
		"nonzero padding (open)":   mut(open, len(open)-1, 0xff),
		"offset high byte (open)":  mut(open, 4, 0x01),
		"offset changed (open)":    mut(open, 35, 0x40),
		"length changed (open)":    mut(open, 67, 0x12),
		"nonzero padding (rotate)": mut(rot, len(rot)-1, 0x01),
		"offset changed (rotate)":  mut(rot, 4+32+31, 0x00),
		"register selector":        exactBytesCalldata(evmtypes.PQAuthRegisterSelector, pub, sig),
		"trailing byte":            append(append([]byte{}, open...), 0),
		"truncated":                open[:len(open)-1],
	}
	for name, d := range bad {
		_, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 0, d))
		require.False(t, ok, name)
		require.False(t, evmtypes.IsExemptPQAuthPrecompileCall(callTx(pq0402, 0, d)), name)
	}
	_, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(callTx(pq0402, 1, open))
	require.False(t, ok, "value")
	_, ok = evmtypes.DecodeExemptPQAuthPrecompileCall(ethtypes.NewTx(&ethtypes.LegacyTx{Data: open, Gas: 1}))
	require.False(t, ok, "contract creation")
	require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(exactBytesCalldata(evmtypes.PQAuthRegisterSelector, pub, sig)))
	require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(exactBytesCalldata(evmtypes.PQAuthRegisterAndOpenSelector, pub, sig)))
}

func TestVerifyExemptPQAuthCall(t *testing.T) {
	priv, pub := mldsaKey(t)
	sender := common.HexToAddress("0x00000000000000000000000000000000000000a1").Bytes()
	const cosmosID = "qom_33303-1"
	const evmID = uint64(33303)
	payload, err := pqauthtypes.OpenEVMWindowSignBytes(sender, cosmosID, 7, evmID, pq0402.Bytes())
	require.NoError(t, err)
	sig := mldsaSign(t, priv, payload)
	call := &evmtypes.PQAuthExemptCall{Selector: evmtypes.PQAuthOpenEVMWindowSelector, Signature: sig}
	require.NoError(t, evmtypes.VerifyExemptPQAuthCall(call, sender, cosmosID, 7, evmID, pub, nil))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, cosmosID, 8, evmID, pub, nil), "nonce")
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, "qom_99999-1", 7, evmID, pub, nil), "cosmos chain")
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, cosmosID, 7, 99999, pub, nil), "evm chain")
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, common.HexToAddress("0xa2").Bytes(), cosmosID, 7, evmID, pub, nil), "address")
	_, other := mldsaKey(t)
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(call, sender, cosmosID, 7, evmID, other, nil), "key")
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(&evmtypes.PQAuthExemptCall{Selector: evmtypes.PQAuthOpenEVMWindowSelector, Signature: make([]byte, len(sig))}, sender, cosmosID, 7, evmID, pub, nil), "garbage")

	// rotate
	newPriv, newPub := mldsaKey(t)
	secp := make([]byte, 33)
	secp[0] = 2
	rp, err := pqauthtypes.RotateSignBytes(sender, cosmosID, secp, pub, newPub)
	require.NoError(t, err)
	rc := &evmtypes.PQAuthExemptCall{Selector: evmtypes.PQAuthRotateSelector, NewPubKey: newPub, OldSignature: mldsaSign(t, priv, rp), NewSignature: mldsaSign(t, newPriv, rp)}
	require.NoError(t, evmtypes.VerifyExemptPQAuthCall(rc, sender, cosmosID, 0, evmID, pub, secp))
	bad := *rc
	bad.NewSignature = make([]byte, len(rc.NewSignature))
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(&bad, sender, cosmosID, 0, evmID, pub, secp), "bad new sig")
	bad = *rc
	bad.OldSignature = rc.NewSignature
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(&bad, sender, cosmosID, 0, evmID, pub, secp), "bad old sig")
	require.Error(t, evmtypes.VerifyExemptPQAuthCall(rc, sender, cosmosID, 0, evmID, pub, nil), "no secp")
}

func TestRecoverCompressedSenderPubKey(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	want := crypto.CompressPubkey(&key.PublicKey)
	addr := crypto.PubkeyToAddress(key.PublicKey)
	chainID := big.NewInt(33303)
	signer := ethtypes.LatestSignerForChainID(chainID)
	to := pq0402
	txs := map[string]ethtypes.TxData{
		"legacy": &ethtypes.LegacyTx{Nonce: 1, To: &to, Gas: 1, GasPrice: big.NewInt(1)},
		"2930":   &ethtypes.AccessListTx{ChainID: chainID, Nonce: 1, To: &to, Gas: 1, GasPrice: big.NewInt(1)},
		"1559":   &ethtypes.DynamicFeeTx{ChainID: chainID, Nonce: 1, To: &to, Gas: 1, GasFeeCap: big.NewInt(1), GasTipCap: big.NewInt(1)},
	}
	for name, d := range txs {
		tx, err := ethtypes.SignNewTx(key, signer, d)
		require.NoError(t, err, name)
		pub, from, err := evmtypes.RecoverCompressedSenderPubKey(tx, signer)
		require.NoError(t, err, name)
		require.Equal(t, want, pub, name)
		require.Equal(t, addr, from, name)
	}
	// unprotected (pre-EIP-155) legacy tx
	utx, err := ethtypes.SignNewTx(key, ethtypes.HomesteadSigner{}, &ethtypes.LegacyTx{Nonce: 1, To: &to, Gas: 1, GasPrice: big.NewInt(1)})
	require.NoError(t, err)
	pub, from, err := evmtypes.RecoverCompressedSenderPubKey(utx, signer)
	require.NoError(t, err)
	require.Equal(t, want, pub)
	require.Equal(t, addr, from)
}

// ---- fuzzing ----

func FuzzDecodeExemptPQAuth(f *testing.F) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	pub := make([]byte, pqauthtypes.MLDSA87PubKeySize)
	bases := [][]byte{
		exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, sig),
		exactBytesCalldata(evmtypes.PQAuthRotateSelector, pub, sig, sig),
		exactBytesCalldata(evmtypes.PQAuthRegisterSelector, pub, sig),
		exactBytesCalldata(evmtypes.PQAuthRegisterAndOpenSelector, pub, sig),
	}
	parsed, err := abi.JSON(stringsReader(pqABIJSON))
	require.NoError(f, err)
	f.Add(uint8(0), uint16(0), byte(0), uint16(0), byte(0), int16(0), []byte{})
	f.Add(uint8(1), uint16(36), byte(1), uint16(100), byte(0x80), int16(0), []byte{})
	f.Add(uint8(0), uint16(4707), byte(0xff), uint16(4), byte(1), int16(-1), []byte{0})
	f.Add(uint8(2), uint16(40), byte(2), uint16(70), byte(3), int16(32), []byte{1, 2})
	f.Fuzz(func(t *testing.T, base uint8, p1 uint16, x1 byte, p2 uint16, x2 byte, resize int16, extra []byte) {
		data := append([]byte{}, bases[int(base)%len(bases)]...)
		// header-focused and anywhere mutations, then truncate/extend
		data[int(p1)%len(data)] ^= x1
		data[int(p2)%200%len(data)] ^= x2
		switch {
		case resize < 0 && -int(resize) < len(data):
			data = data[:len(data)+int(resize)]
		case resize > 0:
			data = append(data, extra...)
		}
		tx := callTx(pq0402, 0, data)
		c, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(tx)
		if ok && !oldMatcher(data) {
			t.Fatalf("new matcher accepted input the old length-only matcher rejects")
		}
		if evmtypes.IsCanonicalPQAuthTxCalldata(data) {
			m, err := parsed.MethodById(data[:4])
			if err != nil {
				t.Fatalf("canonical with unknown selector")
			}
			if _, err := m.Inputs.Unpack(data[4:]); err != nil {
				t.Fatalf("canonical input does not ABI-decode: %v", err)
			}
		}
		if !ok {
			return
		}
		m, err := parsed.MethodById(data[:4])
		if err != nil {
			t.Fatalf("accepted unknown selector: %v", err)
		}
		args, err := m.Inputs.Unpack(data[4:])
		if err != nil {
			t.Fatalf("accepted input that ABI decoding rejects: %v", err)
		}
		var re []byte
		switch c.Selector {
		case evmtypes.PQAuthOpenEVMWindowSelector:
			if string(args[0].([]byte)) != string(c.Signature) {
				t.Fatalf("open: decoded signature differs from ABI decoding")
			}
			re = exactBytesCalldata(c.Selector, c.Signature)
		case evmtypes.PQAuthRotateSelector:
			if string(args[0].([]byte)) != string(c.NewPubKey) || string(args[1].([]byte)) != string(c.OldSignature) || string(args[2].([]byte)) != string(c.NewSignature) {
				t.Fatalf("rotate: decoded args differ from ABI decoding")
			}
			re = exactBytesCalldata(c.Selector, c.NewPubKey, c.OldSignature, c.NewSignature)
		default:
			t.Fatalf("non-exempt selector accepted")
		}
		if string(re) != string(data) {
			t.Fatalf("accepted non-canonical encoding")
		}
	})
}

func oldMatcher(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	switch binary.BigEndian.Uint32(data[:4]) {
	case evmtypes.PQAuthOpenEVMWindowSelector:
		return len(data) == evmtypes.PQAuthOpenEVMWindowCalldataLen
	case evmtypes.PQAuthRotateSelector:
		return len(data) == evmtypes.PQAuthRotateCalldataLen
	}
	return false
}

func FuzzOpenEVMWindowSignBytes(f *testing.F) {
	f.Add([]byte{1, 2, 3}, "qom_33303-1", uint64(0), uint64(33303), []byte{9}, "qom_33303-1", uint64(0), uint64(33303))
	f.Fuzz(func(t *testing.T, a1 []byte, c1 string, n1, e1 uint64, a2 []byte, c2 string, n2, e2 uint64) {
		p1, err1 := pqauthtypes.OpenEVMWindowSignBytes(a1, c1, n1, e1, pq0402.Bytes())
		p2, err2 := pqauthtypes.OpenEVMWindowSignBytes(a2, c2, n2, e2, pq0402.Bytes())
		if err1 != nil || err2 != nil {
			return
		}
		same := string(a1) == string(a2) && c1 == c2 && n1 == n2 && e1 == e2
		if same != (string(p1) == string(p2)) {
			t.Fatalf("sign bytes not injective: same-inputs=%v same-output=%v", same, !same)
		}
		// domain separation from the other pqauth payloads
		pop, err := pqauthtypes.AccountPoPSignBytes(a1, c1, make([]byte, 33), make([]byte, pqauthtypes.MLDSA87PubKeySize))
		if err == nil && string(pop) == string(p1) {
			t.Fatalf("open-window payload collides with account PoP payload")
		}
	})
}
