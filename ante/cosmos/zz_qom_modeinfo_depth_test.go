package cosmos

import (
	"testing"

	"github.com/cosmos/cosmos-sdk/types/tx"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
)

func nest(levels int) *tx.ModeInfo {
	mi := &tx.ModeInfo{Sum: &tx.ModeInfo_Single_{Single: &tx.ModeInfo_Single{Mode: signing.SignMode_SIGN_MODE_DIRECT}}}
	for i := 1; i < levels; i++ {
		mi = &tx.ModeInfo{Sum: &tx.ModeInfo_Multi_{Multi: &tx.ModeInfo_Multi{ModeInfos: []*tx.ModeInfo{mi}}}}
	}
	return mi
}

func TestQOMModeInfoDepth(t *testing.T) {
	for levels, want := range map[int]bool{1: false, 2: false, 3: false, 4: true, 5000: true} {
		if got := modeInfoDepthExceeds(nest(levels), MaxModeInfoDepth); got != want {
			t.Fatalf("levels %d: got %v want %v", levels, got, want)
		}
	}
}
