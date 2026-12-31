package types

import (
	"strings"
	"testing"
)

func TestQOMH5Boundary(t *testing.T) {
	const h5 = 2345
	defer SetHardeningV5ActivationHeightForTesting(h5)()
	for _, c := range []struct {
		h    int64
		want bool
	}{{0, false}, {h5 - 1, false}, {h5, true}, {h5 + 1, true}} {
		if got := HardeningV5Active(c.h); got != c.want {
			t.Fatalf("HardeningV5Active(%d)=%v, want %v", c.h, got, c.want)
		}
	}
}

func TestQOMH5MainnetGuard(t *testing.T) {
	if err := CheckHardeningV5ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet must not be guarded: %v", err)
	}
	err := CheckHardeningV5ActivationForChain(MainnetChainID)
	if MainnetHardeningV5ActivationHeight == 0 {
		if err == nil || !strings.Contains(err.Error(), "not set") {
			t.Fatalf("mainnet with unset H5 must refuse to start, got %v", err)
		}
	} else if err != nil {
		t.Fatalf("mainnet with H5 set must pass the start guard, got %v", err)
	}
	prev := hardeningV5ActivationHeightValue
	hardeningV5ActivationHeightValue = "10"
	defer func() { hardeningV5ActivationHeightValue = prev }()
	if CheckHardeningV5ActivationForChain(MainnetChainID) == nil {
		t.Fatal("mainnet with a devnet override must refuse to start")
	}
	if err := CheckHardeningV5ActivationForChain("qom_77041-1"); err != nil {
		t.Fatalf("devnet override must be allowed off mainnet: %v", err)
	}
}

func TestQOMH5MainnetReleaseValue(t *testing.T) {
	const want int64 = 739000
	if MainnetHardeningV5ActivationHeight != want {
		t.Fatalf("MainnetHardeningV5ActivationHeight = %d, want %d", MainnetHardeningV5ActivationHeight, want)
	}
	if want <= MainnetHardeningV4ActivationHeight {
		t.Fatalf("H5 %d must be above H4 %d", want, MainnetHardeningV4ActivationHeight)
	}
	if HardeningV5OverrideSet() {
		t.Skip("built with the devnet override")
	}
	if HardeningV5ActivationHeight() != want {
		t.Fatalf("effective H5 %d, want %d", HardeningV5ActivationHeight(), want)
	}
	if err := CheckHardeningV5ActivationForChain(MainnetChainID); err != nil {
		t.Fatalf("mainnet guard must pass with H5 set: %v", err)
	}
	if HardeningV5Active(want-1) || !HardeningV5Active(want) {
		t.Fatal("mainnet gate must switch exactly at H5")
	}
}
