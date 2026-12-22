package types

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// PQAuthExemptCall is a closed-window-exempt 0x0402 call decoded from strictly
// canonical ABI calldata. Exactly one of the field groups is set.
type PQAuthExemptCall struct {
	Selector uint32
	// openEVMWindow
	Signature []byte
	// rotate
	NewPubKey    []byte
	OldSignature []byte
	NewSignature []byte
	// openEVMWindowCapped (Signature is also set)
	Caps *pqauthtypes.EVMWindowCapsRequest
}

// canonicalOpenCappedArgs decodes strictly canonical calldata for
// openEVMWindowCapped(bytes signature, uint64 maxTxCount, uint256 maxValue,
// uint256 maxValuePerTx, address[] allowedTargets). The signature must be
// exactly MLDSA87SignatureSize bytes and the array at most
// MaxEVMWindowAllowedTargets long. Anything else returns nil. Semantic checks
// (sorted, non-zero targets, maxTxCount >= 1) are done by
// EVMWindowCapsRequest.Validate.
func canonicalOpenCappedArgs(data []byte) (sig []byte, req *pqauthtypes.EVMWindowCapsRequest) {
	return canonicalOpenCapsArgs(data, false)
}

// canonicalOpenSessionArgs decodes strictly canonical calldata for
// openEVMWindowSession(bytes signature, uint64 duration, uint64 maxTxCount,
// uint256 maxValue, uint256 maxValuePerTx, address[] allowedTargets).
// duration must be >= 1 (0 is not a session).
func canonicalOpenSessionArgs(data []byte) (sig []byte, req *pqauthtypes.EVMWindowCapsRequest) {
	return canonicalOpenCapsArgs(data, true)
}

func canonicalOpenCapsArgs(data []byte, session bool) (sig []byte, req *pqauthtypes.EVMWindowCapsRequest) {
	sigLen := pqauthtypes.MLDSA87SignatureSize
	sigPadded := ((sigLen + 31) / 32) * 32
	head, maxLen, selector, w := 5*32, PQAuthOpenEVMWindowCappedMaxLen, PQAuthOpenEVMWindowCappedSelector, 0
	if session {
		head, maxLen, selector, w = 6*32, PQAuthOpenEVMWindowSessionMaxLen, PQAuthOpenEVMWindowSessionSelector, 32
	}
	targetsOff := head + 32 + sigPadded
	if len(data) < 4+targetsOff+32 || len(data) > maxLen {
		return nil, nil
	}
	if binary.BigEndian.Uint32(data[:4]) != selector {
		return nil, nil
	}
	body := data[4:]
	zeroPrefix := func(w []byte, n int) bool {
		for _, b := range w[:n] {
			if b != 0 {
				return false
			}
		}
		return true
	}
	u64 := func(off int) (uint64, bool) {
		w := body[off : off+32]
		if !zeroPrefix(w, 24) {
			return 0, false
		}
		return binary.BigEndian.Uint64(w[24:]), true
	}
	if off, ok := u64(0); !ok || off != uint64(head) {
		return nil, nil
	}
	var duration uint64
	if session {
		d, ok := u64(32)
		if !ok || d == 0 {
			return nil, nil
		}
		duration = d
	}
	maxTx, ok := u64(32 + w)
	if !ok {
		return nil, nil
	}
	maxValue := new(big.Int).SetBytes(body[64+w : 96+w])
	perTx := new(big.Int).SetBytes(body[96+w : 128+w])
	if off, ok := u64(128 + w); !ok || off != uint64(targetsOff) {
		return nil, nil
	}
	if l, ok := u64(head); !ok || l != uint64(sigLen) {
		return nil, nil
	}
	sigStart := head + 32
	if !zeroPrefix(body[sigStart+sigLen:sigStart+sigPadded], sigPadded-sigLen) {
		return nil, nil
	}
	n, ok := u64(targetsOff)
	if !ok || n > pqauthtypes.MaxEVMWindowAllowedTargets {
		return nil, nil
	}
	if len(body) != targetsOff+32+32*int(n) { //#nosec G115 -- n <= 8
		return nil, nil
	}
	targets := make([][20]byte, 0, n)
	for i := 0; i < int(n); i++ { //#nosec G115 -- n <= 8
		w := body[targetsOff+32+32*i : targetsOff+64+32*i]
		if !zeroPrefix(w, 12) {
			return nil, nil
		}
		var t [20]byte
		copy(t[:], w[12:])
		targets = append(targets, t)
	}
	return body[sigStart : sigStart+sigLen], &pqauthtypes.EVMWindowCapsRequest{
		MaxTxCount:     maxTx,
		MaxValue:       maxValue,
		MaxValuePerTx:  perTx,
		AllowedTargets: targets,
		Duration:       duration,
	}
}

// canonicalBytesArgs decodes calldata whose selector is followed by n dynamic
// `bytes` arguments with the exact lengths in sizes, encoded in the canonical
// Solidity layout (head offsets, length words, zero right-padding, no gaps or
// trailing bytes). It returns nil if data is anything else.
func canonicalBytesArgs(data []byte, sizes ...int) [][]byte {
	n := len(sizes)
	want := 4 + 32*n
	for _, s := range sizes {
		want += 32 + ((s+31)/32)*32
	}
	if len(data) != want {
		return nil
	}
	word := func(off int) (uint64, bool) {
		w := data[off : off+32]
		for _, b := range w[:24] {
			if b != 0 {
				return 0, false
			}
		}
		return binary.BigEndian.Uint64(w[24:]), true
	}
	out := make([][]byte, n)
	tail := 32 * n // offset of the first tail, relative to data[4:]
	for i, s := range sizes {
		off, ok := word(4 + 32*i)
		if !ok || off != uint64(tail) {
			return nil
		}
		l, ok := word(4 + tail)
		if !ok || l != uint64(s) {
			return nil
		}
		start := 4 + tail + 32
		padded := ((s + 31) / 32) * 32
		for _, b := range data[start+s : start+padded] {
			if b != 0 {
				return nil
			}
		}
		out[i] = data[start : start+s]
		tail += 32 + padded
	}
	return out
}

// DecodeOpenEVMWindowCappedCalldata decodes strictly canonical
// openEVMWindowCapped calldata (selector included). It returns nils for
// anything else. The precompile uses it so it acts on exactly the bytes the
// ante handler verified.
func DecodeOpenEVMWindowCappedCalldata(data []byte) ([]byte, *pqauthtypes.EVMWindowCapsRequest) {
	return canonicalOpenCappedArgs(data)
}

// DecodeOpenEVMWindowSessionCalldata is DecodeOpenEVMWindowCappedCalldata for
// openEVMWindowSession (req.Duration >= 1).
func DecodeOpenEVMWindowSessionCalldata(data []byte) ([]byte, *pqauthtypes.EVMWindowCapsRequest) {
	return canonicalOpenSessionArgs(data)
}

// IsCanonicalPQAuthTxCalldata reports whether data is the strictly canonical
// ABI encoding of one of the seven state-changing 0x0402 methods.
func IsCanonicalPQAuthTxCalldata(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	pk, sig := pqauthtypes.MLDSA87PubKeySize, pqauthtypes.MLDSA87SignatureSize
	switch binary.BigEndian.Uint32(data[:4]) {
	case PQAuthRegisterSelector, PQAuthRegisterAndOpenSelector:
		return canonicalBytesArgs(data, pk, sig) != nil
	case PQAuthRotateSelector:
		return canonicalBytesArgs(data, pk, sig, sig) != nil
	case PQAuthOpenEVMWindowSelector, PQAuthCloseEVMWindowSelector:
		return canonicalBytesArgs(data, sig) != nil
	case PQAuthOpenEVMWindowCappedSelector:
		s, _ := canonicalOpenCappedArgs(data)
		return s != nil
	case PQAuthOpenEVMWindowSessionSelector:
		s, _ := canonicalOpenSessionArgs(data)
		return s != nil
	default:
		return false
	}
}

// DecodeExemptPQAuthPrecompileCall returns the decoded call if tx is a
// top-level, zero-value call to 0x0402 whose calldata is the strictly canonical
// encoding of openEVMWindow, openEVMWindowCapped, closeEVMWindow or rotate.
// Anything else returns (nil, false).
func DecodeExemptPQAuthPrecompileCall(tx *ethtypes.Transaction) (*PQAuthExemptCall, bool) {
	if tx == nil || tx.To() == nil {
		return nil, false
	}
	if *tx.To() != common.HexToAddress(PQAuthPrecompileAddress) {
		return nil, false
	}
	if tx.Value() != nil && tx.Value().Sign() != 0 {
		return nil, false
	}
	data := tx.Data()
	if len(data) < 4 {
		return nil, false
	}
	pk, sig := pqauthtypes.MLDSA87PubKeySize, pqauthtypes.MLDSA87SignatureSize
	switch sel := binary.BigEndian.Uint32(data[:4]); sel {
	case PQAuthOpenEVMWindowSelector, PQAuthCloseEVMWindowSelector:
		if len(data) != PQAuthOpenEVMWindowCalldataLen {
			return nil, false
		}
		args := canonicalBytesArgs(data, sig)
		if args == nil {
			return nil, false
		}
		return &PQAuthExemptCall{Selector: sel, Signature: args[0]}, true
	case PQAuthOpenEVMWindowCappedSelector:
		s, req := canonicalOpenCappedArgs(data)
		if s == nil {
			return nil, false
		}
		return &PQAuthExemptCall{Selector: sel, Signature: s, Caps: req}, true
	case PQAuthOpenEVMWindowSessionSelector:
		s, req := canonicalOpenSessionArgs(data)
		if s == nil {
			return nil, false
		}
		return &PQAuthExemptCall{Selector: sel, Signature: s, Caps: req}, true
	case PQAuthRotateSelector:
		if len(data) != PQAuthRotateCalldataLen {
			return nil, false
		}
		args := canonicalBytesArgs(data, pk, sig, sig)
		if args == nil {
			return nil, false
		}
		return &PQAuthExemptCall{Selector: sel, NewPubKey: args[0], OldSignature: args[1], NewSignature: args[2]}, true
	default:
		return nil, false
	}
}

// VerifyExemptPQAuthCall checks the ML-DSA-87 authorisation carried by an
// exempt call BEFORE the transaction is admitted, so a holder of the
// secp256k1 key alone cannot get a closed-window transaction into a block
// (and therefore cannot spend the account's balance on fees).
//
//   - openEVMWindow: signature by the registered key over
//     OpenEVMWindowSignBytes(sender, cosmosChainID, txNonce, evmChainID, 0x0402).
//   - rotate: both signatures over RotateSignBytes(sender, cosmosChainID,
//     secpPub, registeredKey, newPubKey), exactly as MsgRotateMLDSAKey.
//
// The precompile repeats the same checks during execution.
func VerifyExemptPQAuthCall(call *PQAuthExemptCall, sender []byte, cosmosChainID string, txNonce, evmChainID uint64, registeredPub, secpPub []byte) error {
	return VerifyExemptPQAuthCallAt(call, sender, cosmosChainID, txNonce, evmChainID, registeredPub, secpPub, 0, 0)
}

// VerifyExemptPQAuthCallAt is VerifyExemptPQAuthCall with the block height and
// account rotation epoch. From H4 a rotate call must use the epoch-bound payload.
func VerifyExemptPQAuthCallAt(call *PQAuthExemptCall, sender []byte, cosmosChainID string, txNonce, evmChainID uint64, registeredPub, secpPub []byte, height int64, rotationEpoch uint64) error {
	if call == nil {
		return errors.New("pqauth exemption: no exempt call")
	}
	if len(registeredPub) == 0 {
		return errors.New("pqauth exemption: sender has no registered ML-DSA-87 key")
	}
	switch call.Selector {
	case PQAuthOpenEVMWindowSelector:
		payload, err := pqauthtypes.OpenEVMWindowSignBytes(sender, cosmosChainID, txNonce, evmChainID, common.HexToAddress(PQAuthPrecompileAddress).Bytes())
		if err != nil {
			return err
		}
		return pqauthtypes.VerifyMLDSA(registeredPub, payload, call.Signature)
	case PQAuthOpenEVMWindowCappedSelector, PQAuthOpenEVMWindowSessionSelector:
		if call.Caps == nil || (call.Selector == PQAuthOpenEVMWindowSessionSelector) != (call.Caps.Duration > 0) {
			return errors.New("pqauth exemption: missing caps")
		}
		payload, err := pqauthtypes.OpenEVMWindowCappedSignBytes(sender, cosmosChainID, txNonce, evmChainID, common.HexToAddress(PQAuthPrecompileAddress).Bytes(), *call.Caps)
		if err != nil {
			return err
		}
		return pqauthtypes.VerifyMLDSA(registeredPub, payload, call.Signature)
	case PQAuthCloseEVMWindowSelector:
		payload, err := pqauthtypes.CloseEVMWindowSignBytes(sender, cosmosChainID, txNonce, evmChainID, common.HexToAddress(PQAuthPrecompileAddress).Bytes())
		if err != nil {
			return err
		}
		return pqauthtypes.VerifyMLDSA(registeredPub, payload, call.Signature)
	case PQAuthRotateSelector:
		if len(secpPub) == 0 {
			return errors.New("pqauth exemption: sender has no ethsecp256k1 public key")
		}
		var payload []byte
		var err error
		if pqauthtypes.HardeningV4Active(height) {
			payload, err = pqauthtypes.RotateSignBytesAtEpoch(sender, cosmosChainID, secpPub, registeredPub, call.NewPubKey, rotationEpoch)
		} else {
			payload, err = pqauthtypes.RotateSignBytes(sender, cosmosChainID, secpPub, registeredPub, call.NewPubKey)
		}
		if err != nil {
			return err
		}
		if err := pqauthtypes.VerifyMLDSA(registeredPub, payload, call.OldSignature); err != nil {
			return fmt.Errorf("current key: %w", err)
		}
		if err := pqauthtypes.VerifyMLDSA(call.NewPubKey, payload, call.NewSignature); err != nil {
			return fmt.Errorf("new key: %w", err)
		}
		return nil
	default:
		return fmt.Errorf("pqauth exemption: selector 0x%08x is not exempt", call.Selector)
	}
}

// RecoverCompressedSenderPubKey recovers the 33-byte compressed secp256k1
// public key that signed tx and checks that it derives to the sender
// returned by the signer. It fails closed on any mismatch.
func RecoverCompressedSenderPubKey(tx *ethtypes.Transaction, signer ethtypes.Signer) ([]byte, common.Address, error) {
	if tx == nil {
		return nil, common.Address{}, errors.New("nil transaction")
	}
	from, err := ethtypes.Sender(signer, tx)
	if err != nil {
		return nil, common.Address{}, err
	}
	V, R, S := tx.RawSignatureValues()
	if V == nil || R == nil || S == nil {
		return nil, common.Address{}, errors.New("transaction has no signature")
	}
	v := new(big.Int).Set(V)
	if tx.Type() == ethtypes.LegacyTxType {
		switch {
		case tx.Protected():
			v.Sub(v, new(big.Int).Add(new(big.Int).Mul(tx.ChainId(), big.NewInt(2)), big.NewInt(35)))
		default:
			v.Sub(v, big.NewInt(27))
		}
	}
	if !v.IsUint64() || v.Uint64() > 1 {
		return nil, common.Address{}, errors.New("invalid signature recovery id")
	}
	sig := make([]byte, 65)
	R.FillBytes(sig[0:32])
	S.FillBytes(sig[32:64])
	sig[64] = byte(v.Uint64())
	sighash := signer.Hash(tx)
	if tx.Type() == ethtypes.LegacyTxType && !tx.Protected() {
		// pre-EIP-155: Sender() falls back to the Homestead hash; do the same.
		sighash = ethtypes.HomesteadSigner{}.Hash(tx)
	}
	uncompressed, err := crypto.Ecrecover(sighash.Bytes(), sig)
	if err != nil {
		return nil, common.Address{}, err
	}
	pub, err := crypto.UnmarshalPubkey(uncompressed)
	if err != nil {
		return nil, common.Address{}, err
	}
	if crypto.PubkeyToAddress(*pub) != from {
		return nil, common.Address{}, errors.New("recovered public key does not match the transaction sender")
	}
	return crypto.CompressPubkey(pub), from, nil
}
