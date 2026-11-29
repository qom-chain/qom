package types

import (
	ethtypes "github.com/ethereum/go-ethereum/core/types"
)

const (
	P256PrecompileAddress      = "0x0000000000000000000000000000000000000100"
	Bech32PrecompileAddress    = "0x0000000000000000000000000000000000000400"
	DilithiumPrecompileAddress = "0x0000000000000000000000000000000000000401"
	PQAuthPrecompileAddress    = "0x0000000000000000000000000000000000000402"
)

// Exact ABI calldata lengths for the 0x0402 methods that the EVM window
// decorator may exempt, and for register / registerAndOpenWindow. Lengths
// include the 4-byte selector and 32-byte ABI padding of dynamic bytes.
//
// rotate is three dynamic bytes arguments (newPubKey 2592, oldSignature 4627,
// newSignature 4627): 4 + 3*32 + (32+2592) + (32+4640) + (32+4640) = 12068.
const (
	PQAuthRegisterSelector           uint32 = 0xa3747fef
	PQAuthRegisterAndOpenSelector    uint32 = 0x38581d2d
	PQAuthRotateSelector             uint32 = 0x9d0cc9e2
	PQAuthOpenEVMWindowSelector      uint32 = 0x563b3e9e
	PQAuthRegisterCalldataLen               = 7364
	PQAuthRegisterAndOpenCalldataLen        = 7364
	PQAuthRotateCalldataLen                 = 12068
	PQAuthOpenEVMWindowCalldataLen          = 4708

	// Capped-window methods.
	// openEVMWindowCapped(bytes,uint64,uint256,uint256,address[]):
	// 4 + 5*32 head + (32+4640) signature + 32 (array length) + 32*n
	// = 4868 + 32*n, n <= 8 (MaxEVMWindowAllowedTargets).
	// closeEVMWindow(bytes) has the same layout as openEVMWindow (4708).
	PQAuthOpenEVMWindowCappedSelector uint32 = 0x5ce566e0
	PQAuthCloseEVMWindowSelector      uint32 = 0xe005ee18
	PQAuthOpenEVMWindowCappedBaseLen         = 4868
	PQAuthOpenEVMWindowCappedMaxLen          = 4868 + 32*8
	PQAuthCloseEVMWindowCalldataLen          = 4708

	// Session window:
	// openEVMWindowSession(bytes,uint64 duration,uint64,uint256,uint256,address[]):
	// 4 + 6*32 head + (32+4640) signature + 32 + 32*n = 4900 + 32*n, n <= 8.
	PQAuthOpenEVMWindowSessionSelector uint32 = 0xfd7c5b9a
	PQAuthOpenEVMWindowSessionBaseLen         = 4900
	PQAuthOpenEVMWindowSessionMaxLen          = 4900 + 32*8
)

const (
	StakingPrecompileAddress      = "0x0000000000000000000000000000000000000800"
	DistributionPrecompileAddress = "0x0000000000000000000000000000000000000801"
	ICS20PrecompileAddress        = "0x0000000000000000000000000000000000000802"
	VestingPrecompileAddress      = "0x0000000000000000000000000000000000000803"
	BankPrecompileAddress         = "0x0000000000000000000000000000000000000804"
	GovPrecompileAddress          = "0x0000000000000000000000000000000000000805"
	SlashingPrecompileAddress     = "0x0000000000000000000000000000000000000806"
	ICS02PrecompileAddress        = "0x0000000000000000000000000000000000000807"
)

// AvailableStaticPrecompiles defines the full list of all available EVM extension addresses.
//
// NOTE: To be explicit, this list does not include the dynamically registered EVM extensions
// like the ERC-20 extensions.
var AvailableStaticPrecompiles = []string{
	P256PrecompileAddress,
	Bech32PrecompileAddress,
	DilithiumPrecompileAddress,
	PQAuthPrecompileAddress,
	StakingPrecompileAddress,
	DistributionPrecompileAddress,
	ICS20PrecompileAddress,
	VestingPrecompileAddress,
	BankPrecompileAddress,
	GovPrecompileAddress,
	SlashingPrecompileAddress,
	ICS02PrecompileAddress,
}

// IsExemptPQAuthPrecompileCall reports whether the Ethereum transaction is a
// top-level, zero-value call to the pqauth precompile (0x0402) whose
// calldata is exactly openEVMWindow or rotate. Any other selector, a
// non-zero value, a contract-creation, or a padded/truncated payload is
// not exempt. The EVM window decorator and the eth_sendRawTransaction
// pre-check must use this same rule so the RPC layer is never stricter
// than the ante handler.
func IsExemptPQAuthPrecompileCall(tx *ethtypes.Transaction) bool {
	_, ok := DecodeExemptPQAuthPrecompileCall(tx)
	return ok
}
