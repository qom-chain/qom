package types

import (
	"strings"
	"testing"
)

func TestQOMH4UnsetMeansDisabled(t *testing.T) {
	if MainnetHardeningV4ActivationHeight != 0 {
		t.Skip("H4 is set in this build")
	}
	if HardeningV4OverrideSet() {
		t.Skip("built with the devnet override")
	}
	if HardeningV4ActivationHeight() != HardeningV2Disabled {
		t.Fatalf("unset H4 must be disabled, got %d", HardeningV4ActivationHeight())
	}
	if HardeningV4Active(1) || HardeningV4Active(1<<62) {
		t.Fatal("unset H4 must never activate")
	}
}

func TestQOMH4Boundary(t *testing.T) {
	const h4 = 2345
	defer SetHardeningV4ActivationHeightForTesting(h4)()
	for _, c := range []struct {
		h    int64
		want bool
	}{{0, false}, {h4 - 1, false}, {h4, true}, {h4 + 1, true}} {
		if got := HardeningV4Active(c.h); got != c.want {
			t.Fatalf("HardeningV4Active(%d)=%v", c.h, got)
		}
	}
}

func TestQOMH4MainnetGuard(t *testing.T) {
	if err := CheckHardeningV4ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet must not be guarded: %v", err)
	}
	err := CheckHardeningV4ActivationForChain(MainnetChainID)
	if MainnetHardeningV4ActivationHeight == 0 {
		if err == nil || !strings.Contains(err.Error(), "not set") {
			t.Fatalf("mainnet with unset H4 must refuse to start, got %v", err)
		}
	} else if err != nil {
		t.Fatalf("mainnet with H4 set must pass the start guard, got %v", err)
	}
	prev := hardeningV4ActivationHeightValue
	hardeningV4ActivationHeightValue = "40"
	defer func() { hardeningV4ActivationHeightValue = prev }()
	if CheckHardeningV4ActivationForChain(MainnetChainID) == nil {
		t.Fatal("mainnet with a devnet override must refuse to start")
	}
	if err := CheckHardeningV4ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet override must be allowed off mainnet: %v", err)
	}
}

// Release: H4 on qom_33303-1 is 615000, strictly above H3, and the start-up
// guard accepts mainnet in a build without the devnet override.
func TestQOMH4MainnetReleaseValue(t *testing.T) {
	const want int64 = 615000
	if MainnetHardeningV4ActivationHeight != want {
		t.Fatalf("MainnetHardeningV4ActivationHeight = %d, want %d", MainnetHardeningV4ActivationHeight, want)
	}
	if want <= MainnetHardeningV3ActivationHeight {
		t.Fatalf("H4 %d must be above H3 %d", want, MainnetHardeningV3ActivationHeight)
	}
	if HardeningV4OverrideSet() {
		t.Skip("built with the devnet override")
	}
	if HardeningV4ActivationHeight() != want {
		t.Fatalf("effective H4 %d, want %d", HardeningV4ActivationHeight(), want)
	}
	if err := CheckHardeningV4ActivationForChain(MainnetChainID); err != nil {
		t.Fatalf("mainnet guard must pass with H4 set: %v", err)
	}
	if HardeningV4Active(want-1) || !HardeningV4Active(want) {
		t.Fatal("mainnet gate must switch exactly at H4")
	}
}
