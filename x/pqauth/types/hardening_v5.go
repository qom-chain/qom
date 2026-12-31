package types

import (
	"fmt"
	"strings"
)

// Hardening v5 (QOM v1.2.2) activation.
//
// Below the activation height every v1.2.1 code path is kept unchanged so
// historical blocks replay to the same app hash. At and above it the
// consensus-affecting fixes of this release apply:
//   - precompiles: non-transaction precompile queries (including 0x0805 gov
//     GetTallyResult and 0x0801 distribution DelegationRewards /
//     DelegationTotalRewards) execute on a discarded CacheContext so SDK query
//     handlers cannot mutate live store state (GHSA-jm8v-28c7-5pf6).
//   - cometbft: MedianTime skips all non-BlockIDFlagCommit signatures
//     (GHSA-c32p-wcqj-j677, Tachyon) and WeightedMedian uses a strict
//     totalVotingPower/2 < weight boundary (GHSA-xhmq-g59g-c4cv).
//   - x/vm: DeleteAccount burns any remaining EVM-denom balance through x/bank
//     so TotalSupply stays consistent with account balances (GHSA-r2rq-4qfm-5rqc).
//   - x/vm: SetBalanceWithLocked and SetAccount reject registered module
//     addresses even when unmaterialized in x/auth (GHSA-m8j9-7x4m-73vw).
//
// Node-local RPC, tracer, and CheckTx mempool changes in this release are not
// gated: they never change ProcessProposal or FinalizeBlock validity.
//
// H5 is one source-code constant. It is not a build flag on mainnet.
//
// MainnetHardeningV5ActivationHeight is H5 on qom_33303-1.
//
// Coordinated upgrade height: 739000, expected around Fri 2027-01-01 ~18:28 UTC
// (~55.7h from block 721,841 at ~5.25s/block). Strictly above H4 (615000).
// 0 means "not set": evmd refuses to start on qom_33303-1 while it is unset
// (see CheckHardeningV5ActivationForChain, called from evmd/app.go).
const MainnetHardeningV5ActivationHeight int64 = 739000

// hardeningV5ActivationHeightValue is a devnet-only build override:
//
//	-ldflags "-X github.com/cosmos/evm/x/pqauth/types.hardeningV5ActivationHeightValue=10"
//
// Empty (the default) means: use MainnetHardeningV5ActivationHeight, or never
// activate while that is unset. A binary built with any override refuses to
// start on qom_33303-1.
var hardeningV5ActivationHeightValue = ""

var hardeningV5ActivationHeight = initialHardeningV5ActivationHeight()

func initialHardeningV5ActivationHeight() int64 {
	if strings.TrimSpace(hardeningV5ActivationHeightValue) != "" {
		return mustParseActivationHeight(hardeningV5ActivationHeightValue)
	}
	if MainnetHardeningV5ActivationHeight > 0 {
		return MainnetHardeningV5ActivationHeight
	}
	return HardeningV2Disabled
}

// HardeningV5OverrideSet reports whether this binary was built with the
// devnet activation-height override.
func HardeningV5OverrideSet() bool {
	return strings.TrimSpace(hardeningV5ActivationHeightValue) != ""
}

// CheckHardeningV5ActivationForChain returns an error when chainID is mainnet
// and H5 is not set in source, a devnet override is present, the effective
// height differs from the constant, or H5 is not after H4.
func CheckHardeningV5ActivationForChain(chainID string) error {
	if chainID != MainnetChainID {
		return nil
	}
	if MainnetHardeningV5ActivationHeight <= 0 {
		return fmt.Errorf("pqauth: hardening v5 activation height (H5) is not set in this build; %s requires MainnetHardeningV5ActivationHeight to be set in x/pqauth/types/hardening_v5.go", MainnetChainID)
	}
	if HardeningV5OverrideSet() {
		return fmt.Errorf("pqauth: devnet H5 override (%q) is forbidden on %s", hardeningV5ActivationHeightValue, MainnetChainID)
	}
	if hardeningV5ActivationHeight != MainnetHardeningV5ActivationHeight {
		return fmt.Errorf("pqauth: effective H5 %d differs from %s H5 %d", hardeningV5ActivationHeight, MainnetChainID, MainnetHardeningV5ActivationHeight)
	}
	if MainnetHardeningV4ActivationHeight > 0 && MainnetHardeningV5ActivationHeight <= MainnetHardeningV4ActivationHeight {
		return fmt.Errorf("pqauth: H5 %d must be above H4 %d", MainnetHardeningV5ActivationHeight, MainnetHardeningV4ActivationHeight)
	}
	return nil
}

// HardeningV5ActivationHeight returns the configured activation height, or
// HardeningV2Disabled (MaxInt64) when disabled.
func HardeningV5ActivationHeight() int64 { return hardeningV5ActivationHeight }

// HardeningV5Active reports whether the hardening v5 fixes apply at height.
func HardeningV5Active(height int64) bool { return height >= hardeningV5ActivationHeight }

// SetHardeningV5ActivationHeightForTesting overrides the activation height.
// Tests only.
func SetHardeningV5ActivationHeightForTesting(height int64) (restore func()) {
	prev := hardeningV5ActivationHeight
	hardeningV5ActivationHeight = height
	return func() { hardeningV5ActivationHeight = prev }
}
