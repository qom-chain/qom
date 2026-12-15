package types

import (
	"crypto/sha256"

	errorsmod "cosmossdk.io/errors"
)

const (
	// KeyPrefixUsedAccountMLDSAKey marks ML-DSA-87 keys an account has ever
	// had registered (written from the hardening v3 activation height):
	// 0x07 | addr | sha256(pubkey) -> 0x01 (addresses are fixed length).
	KeyPrefixUsedAccountMLDSAKey byte = 0x07
	// KeyPrefixUsedValidatorMLDSAKey marks ML-DSA-87 keys a consensus address
	// has ever had bound: 0x08 | consAddr | sha256(pubkey).
	KeyPrefixUsedValidatorMLDSAKey byte = 0x08
	// KeyPrefixGranterIndexBackfilled marks that the feegrant granter index
	// was backfilled at the hardening v3 activation height.
	KeyPrefixGranterIndexBackfilled byte = 0x09
)

// GranterIndexBackfilledKey is the single marker key for the backfill.
var GranterIndexBackfilledKey = []byte{KeyPrefixGranterIndexBackfilled}

// ErrMLDSAKeyReused is returned when a rotation targets a key that the same
// account (or consensus address) used before. Rotation payloads carry no
// freshness field, so allowing a return to an old key would revive every
// historical rotation away from that key (replay). Refusing reuse closes the
// replay while keeping the v1 signing payload unchanged for wallets.
var ErrMLDSAKeyReused = errorsmod.Register(ModuleName, 40, "ML-DSA-87 key was used before by this account or validator; rotate to a fresh key")

// UsedAccountMLDSAKeyStoreKey returns the used-key marker key for an account.
func UsedAccountMLDSAKeyStoreKey(addr []byte, pubKey []byte) []byte {
	h := sha256.Sum256(pubKey)
	return append(prefixedStoreKey(KeyPrefixUsedAccountMLDSAKey, addr), h[:]...)
}

// UsedValidatorMLDSAKeyStoreKey returns the used-key marker key for a
// consensus address.
func UsedValidatorMLDSAKeyStoreKey(consAddr []byte, pubKey []byte) []byte {
	h := sha256.Sum256(pubKey)
	return append(prefixedStoreKey(KeyPrefixUsedValidatorMLDSAKey, consAddr), h[:]...)
}
