package types

import (
	"fmt"
	"strings"
)

// Hardening v3 (security review findings of 2026-12-14) activation.
//
// Below the activation height every v1.1.0 code path is kept unchanged so
// historical blocks replay to the same app hash. At and above it the
// consensus-affecting fixes of the hardening v3 release apply:
//   - x/pqauth: fee allowances are found through the feegrant granter
//     index; rotations to a previously used ML-DSA key
//     are refused (account and validator).
//   - ante/evm: exempt 0x0402 management calls have a bounded fee; EIP-7702
//     authorization lists are capped.
//   - precompiles: bech32 is priced per input byte with an input-length cap;
//     the gov precompile pre-scans proposal JSON nesting; the EVM charges for
//     the precompile input copy.
//   - SDK hooks: expedited proposals that are vetoed are rejected (deposit
//     burned) instead of converted; a tombstoned consensus key cannot create a
//     validator; a rebond does not refresh the downtime grace period while the
//     missed-block counter is already over the limit.
//
// H3 is one source-code constant, used by both this gate and the GHSA-qcm4
// gate (ghsa_qcm4.go). It is not a build flag on mainnet (review B1).
//
// MainnetHardeningV3ActivationHeight is H3 on qom_33303-1.
//
// Coordinated upgrade height: 507600, expected around Fri 2026-12-18 15:00 UTC
// (height 457415 at 2026-12-15 13:20:18 UTC, 5.287 s average block time).
// 0 would mean "not set": evmd refuses to start on qom_33303-1 while it is
// unset (see CheckHardeningV3ActivationForChain, called from evmd/app.go).
const MainnetHardeningV3ActivationHeight int64 = 507600

// hardeningV3ActivationHeightValue is a devnet-only build override:
//
//	-ldflags "-X github.com/cosmos/evm/x/pqauth/types.hardeningV3ActivationHeightValue=40"
//
// Empty (the default) means: use MainnetHardeningV3ActivationHeight, or never
// activate while that is unset. A binary built with any override refuses to
// start on qom_33303-1.
var hardeningV3ActivationHeightValue = ""

var hardeningV3ActivationHeight = initialHardeningV3ActivationHeight()

func initialHardeningV3ActivationHeight() int64 {
	if strings.TrimSpace(hardeningV3ActivationHeightValue) != "" {
		return mustParseActivationHeight(hardeningV3ActivationHeightValue)
	}
	if MainnetHardeningV3ActivationHeight > 0 {
		return MainnetHardeningV3ActivationHeight
	}
	return HardeningV2Disabled
}

// HardeningV3OverrideSet reports whether this binary was built with the
// devnet activation-height override.
func HardeningV3OverrideSet() bool {
	return strings.TrimSpace(hardeningV3ActivationHeightValue) != ""
}

// CheckHardeningV3ActivationForChain returns an error when chainID is mainnet
// and H3 is not set in source, a devnet override is present, the effective
// heights differ from the constant, the qcm4 gate does not use the same
// height, or H3 is not after the upstream fixes height.
func CheckHardeningV3ActivationForChain(chainID string) error {
	if chainID != MainnetChainID {
		return nil
	}
	if MainnetHardeningV3ActivationHeight <= 0 {
		return fmt.Errorf("pqauth: hardening v3 activation height (H3) is not set in this build; %s requires MainnetHardeningV3ActivationHeight to be set in x/pqauth/types/hardening_v3.go", MainnetChainID)
	}
	if HardeningV3OverrideSet() {
		return fmt.Errorf("pqauth: this binary was built with the devnet override hardeningV3ActivationHeightValue=%q; %s requires a build without it", hardeningV3ActivationHeightValue, MainnetChainID)
	}
	if hardeningV3ActivationHeight != MainnetHardeningV3ActivationHeight || qcm4FixActivationHeight != MainnetHardeningV3ActivationHeight {
		return fmt.Errorf("pqauth: effective H3 %d / qcm4 %d differ from %s H3 %d", hardeningV3ActivationHeight, qcm4FixActivationHeight, MainnetChainID, MainnetHardeningV3ActivationHeight)
	}
	if MainnetHardeningV3ActivationHeight <= MainnetUpstreamFixesActivationHeight {
		return fmt.Errorf("pqauth: H3 %d must be above the upstream fixes height %d", MainnetHardeningV3ActivationHeight, MainnetUpstreamFixesActivationHeight)
	}
	return nil
}

// HardeningV3ActivationHeight returns the configured activation height, or
// HardeningV2Disabled (MaxInt64) when disabled.
func HardeningV3ActivationHeight() int64 { return hardeningV3ActivationHeight }

// HardeningV3Active reports whether the hardening v3 fixes apply at height.
func HardeningV3Active(height int64) bool { return height >= hardeningV3ActivationHeight }

// SetHardeningV3ActivationHeightForTesting overrides the activation height.
// Tests only.
func SetHardeningV3ActivationHeightForTesting(height int64) (restore func()) {
	prev := hardeningV3ActivationHeight
	hardeningV3ActivationHeight = height
	return func() { hardeningV3ActivationHeight = prev }
}
