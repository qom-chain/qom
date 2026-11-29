package pqauth

const (
	errInvalidCaller     = "pqauth precompile: only a top-level EOA call is allowed (contract callers, DELEGATECALL, and EIP-7702 delegated accounts are refused)"
	errNonZeroValue      = "pqauth precompile: value must be zero"
	errExactCalldata     = "pqauth precompile: calldata must be exactly %d bytes, got %d"
	errMissingEthereumTx = "pqauth precompile: signed Ethereum transaction is not available on the context"
	errSenderMismatch    = "pqauth precompile: recovered secp256k1 sender %s does not match caller %s"
	errPubKeyMismatch    = "pqauth precompile: recovered secp256k1 public key does not match the account public key"
	errInvalidArg        = "pqauth precompile: invalid argument type for %s"
	errAccountMissing    = "pqauth precompile: account %s does not exist"
	errSetPubKey         = "pqauth precompile: cannot set ethsecp256k1 public key on account %s: %s"
)
