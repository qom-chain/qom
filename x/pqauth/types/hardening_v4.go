package types

import (
	"fmt"
	"strings"
)

// Hardening v4 (QOM v1.2.1) activation.
//
// Below the activation height every v1.2.0 code path is kept unchanged so
// historical blocks replay to the same app hash. At and above it the
// consensus-affecting fixes of this release apply:
//   - ibc-go 07-tendermint: Misbehaviour.ValidateBasic caps commit signatures
//     and validator-set lengths and no longer runs VerifyCommitLight; that
//     check moves to VerifyClientMessage.
//   - cosmos-sdk ValidateSigCountDecorator: a nil SignerInfo public key is
//     resolved from the stored account key, including nested multisig keys.
//   - ibc-go merkle proofs: compressed and batch proofs are rejected after
//     unmarshal, and existence / non-existence structure is checked before
//     Calculate().
//   - x/pqauth: account and validator ML-DSA rotation payloads bind a
//     per-key rotation epoch so a captured rotation signature cannot be
//     replayed after a later rotation.
//   - precompiles: ABI inputs whose decoded size exceeds the encoded input
//     are rejected before unpacking (GHSA-8jm6-pcc3-chx9).
//   - gov precompile: submitProposal accepts only canonical message JSON
//     (GHSA-r4w8-cwq3-38v3).
//   - x/ibc/callbacks: gas burned by a failed EVM callback is charged to the
//     callback gas meter (GHSA-g4j8-fp3x-266f).
//   - precompiles: a rejected precompile call reverts its multistore snapshot
//     (GHSA-wgpp-mgq4-63f9).
//   - precompiles: BalanceHandler mirrors only 20-byte addresses
//     (GHSA-792f-p698-4rg8).
//   - x/vm: MsgEthereumTx executes only after the EVM ante handler records
//     the verified sender (GHSA-rr88-2jvc-fqwm).
//   - x/vm: internal EVM calls are charged without reusing the StateDB refund
//     counter (GHSA-pqc8-5qh6-qxjg).
//   - ante/evm: an Ethereum tx envelope must match the signed message
//     (GHSA-vpqf-rvwx-h9gr).
//   - x/vm: retained logs are capped at 65,536 logs and 4 MiB of log data
//     (GHSA-7cxm-ggr3-5j9j).
//
// Node-local mempool, rechecker, and PrepareProposal changes in this release
// are not gated: they never change ProcessProposal or FinalizeBlock validity.
//
// H4 is one source-code constant. It is not a build flag on mainnet.
//
// MainnetHardeningV4ActivationHeight is H4 on qom_33303-1.
//
// 0 means "not set": evmd refuses to start on qom_33303-1 while it is unset
// (see CheckHardeningV4ActivationForChain, called from evmd/app.go).
// Validators set the coordinated height in this constant before cutting the
// v1.2.1 release tag. Until then the placeholder stays 0 so a draft build
// cannot be mistaken for a mainnet binary.
const MainnetHardeningV4ActivationHeight int64 = 0

// hardeningV4ActivationHeightValue is a devnet-only build override:
//
//	-ldflags "-X github.com/cosmos/evm/x/pqauth/types.hardeningV4ActivationHeightValue=40"
//
// Empty (the default) means: use MainnetHardeningV4ActivationHeight, or never
// activate while that is unset. A binary built with any override refuses to
// start on qom_33303-1.
var hardeningV4ActivationHeightValue = ""

var hardeningV4ActivationHeight = initialHardeningV4ActivationHeight()

func initialHardeningV4ActivationHeight() int64 {
	if strings.TrimSpace(hardeningV4ActivationHeightValue) != "" {
		return mustParseActivationHeight(hardeningV4ActivationHeightValue)
	}
	if MainnetHardeningV4ActivationHeight > 0 {
		return MainnetHardeningV4ActivationHeight
	}
	return HardeningV2Disabled
}

// HardeningV4OverrideSet reports whether this binary was built with the
// devnet activation-height override.
func HardeningV4OverrideSet() bool {
	return strings.TrimSpace(hardeningV4ActivationHeightValue) != ""
}

// CheckHardeningV4ActivationForChain returns an error when chainID is mainnet
// and H4 is not set in source, a devnet override is present, the effective
// height differs from the constant, or H4 is not after H3.
func CheckHardeningV4ActivationForChain(chainID string) error {
	if chainID != MainnetChainID {
		return nil
	}
	if MainnetHardeningV4ActivationHeight <= 0 {
		return fmt.Errorf("pqauth: hardening v4 activation height (H4) is not set in this build; %s requires MainnetHardeningV4ActivationHeight to be set in x/pqauth/types/hardening_v4.go", MainnetChainID)
	}
	if HardeningV4OverrideSet() {
		return fmt.Errorf("pqauth: this binary was built with the devnet override hardeningV4ActivationHeightValue=%q; %s requires a build without it", hardeningV4ActivationHeightValue, MainnetChainID)
	}
	if hardeningV4ActivationHeight != MainnetHardeningV4ActivationHeight {
		return fmt.Errorf("pqauth: effective H4 %d differs from %s H4 %d", hardeningV4ActivationHeight, MainnetChainID, MainnetHardeningV4ActivationHeight)
	}
	if MainnetHardeningV3ActivationHeight > 0 && MainnetHardeningV4ActivationHeight <= MainnetHardeningV3ActivationHeight {
		return fmt.Errorf("pqauth: H4 %d must be above H3 %d", MainnetHardeningV4ActivationHeight, MainnetHardeningV3ActivationHeight)
	}
	return nil
}

// HardeningV4ActivationHeight returns the configured activation height, or
// HardeningV2Disabled (MaxInt64) when disabled.
func HardeningV4ActivationHeight() int64 { return hardeningV4ActivationHeight }

// HardeningV4Active reports whether the hardening v4 fixes apply at height.
func HardeningV4Active(height int64) bool { return height >= hardeningV4ActivationHeight }

// SetHardeningV4ActivationHeightForTesting overrides the activation height.
// Tests only.
func SetHardeningV4ActivationHeightForTesting(height int64) (restore func()) {
	prev := hardeningV4ActivationHeight
	hardeningV4ActivationHeight = height
	return func() { hardeningV4ActivationHeight = prev }
}
