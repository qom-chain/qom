package types

import (
	"strings"
	"testing"
)

// B1 / R1: H3 is one source constant shared by the hardening v3 and qcm4 gates.
func TestQOMH3SingleSource(t *testing.T) {
	if hardeningV3ActivationHeight != qcm4FixActivationHeight {
		t.Fatalf("qcm4 %d != hardening v3 %d", qcm4FixActivationHeight, hardeningV3ActivationHeight)
	}
	if !HardeningV3OverrideSet() && MainnetHardeningV3ActivationHeight == 0 && hardeningV3ActivationHeight != HardeningV2Disabled {
		t.Fatal("unset H3 without override must mean disabled")
	}
}

func TestQOMH3Boundary(t *testing.T) {
	const h3 = 1234
	r1 := SetHardeningV3ActivationHeightForTesting(h3)
	defer r1()
	r2 := SetQcm4FixActivationHeightForTesting(h3)
	defer r2()
	for _, c := range []struct {
		h    int64
		want bool
	}{{0, false}, {h3 - 1, false}, {h3, true}, {h3 + 1, true}} {
		if got := HardeningV3Active(c.h); got != c.want {
			t.Fatalf("HardeningV3Active(%d)=%v", c.h, got)
		}
		if got := Qcm4FixActive(c.h); got != c.want {
			t.Fatalf("Qcm4FixActive(%d)=%v", c.h, got)
		}
	}
}

func TestQOMH3MainnetGuard(t *testing.T) {
	if err := CheckHardeningV3ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet must not be guarded: %v", err)
	}
	err := CheckHardeningV3ActivationForChain(MainnetChainID)
	if MainnetHardeningV3ActivationHeight == 0 {
		if err == nil || !strings.Contains(err.Error(), "not set") {
			t.Fatalf("mainnet with unset H3 must refuse to start, got %v", err)
		}
	}
	prev := hardeningV3ActivationHeightValue
	hardeningV3ActivationHeightValue = "40"
	defer func() { hardeningV3ActivationHeightValue = prev }()
	if CheckHardeningV3ActivationForChain(MainnetChainID) == nil {
		t.Fatal("mainnet with a devnet override must refuse to start")
	}
	if err := CheckHardeningV3ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet override must be allowed off mainnet: %v", err)
	}
}

// Release: H3 on qom_33303-1 is 507600, shared by the qcm4 gate, and the
// start-up guard accepts mainnet in a build without the devnet override.
func TestQOMH3MainnetReleaseValue(t *testing.T) {
	const want int64 = 507600
	if MainnetHardeningV3ActivationHeight != want {
		t.Fatalf("MainnetHardeningV3ActivationHeight = %d, want %d", MainnetHardeningV3ActivationHeight, want)
	}
	if HardeningV3OverrideSet() {
		t.Skip("built with the devnet override")
	}
	if HardeningV3ActivationHeight() != want || qcm4FixActivationHeight != want {
		t.Fatalf("effective H3 %d / qcm4 %d, want %d", HardeningV3ActivationHeight(), qcm4FixActivationHeight, want)
	}
	if err := CheckHardeningV3ActivationForChain(MainnetChainID); err != nil {
		t.Fatalf("mainnet guard must pass with H3 set: %v", err)
	}
	if want <= MainnetUpstreamFixesActivationHeight {
		t.Fatalf("H3 %d must be above the upstream fixes height %d", want, MainnetUpstreamFixesActivationHeight)
	}
	if HardeningV3Active(want-1) || !HardeningV3Active(want) || Qcm4FixActive(want-1) || !Qcm4FixActive(want) {
		t.Fatal("mainnet gates must switch exactly at H3")
	}
}
