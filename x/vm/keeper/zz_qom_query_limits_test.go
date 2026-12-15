package keeper

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"

	rpctypes "github.com/cosmos/evm/rpc/types"
)

// 21: query gas cap clamp.
func TestQOMClampQueryGasCap(t *testing.T) {
	if clampQueryGasCap(0) != QueryGasCeiling || clampQueryGasCap(QueryGasCeiling+1) != QueryGasCeiling {
		t.Fatal("clamp above ceiling")
	}
	if clampQueryGasCap(21000) != 21000 || clampQueryGasCap(QueryGasCeiling) != QueryGasCeiling {
		t.Fatal("clamp must keep caps at or below the ceiling")
	}
}

// C: state override caps.
func TestQOMStateOverrideCaps(t *testing.T) {
	mk := func(accounts, slotsEach int) *rpctypes.StateOverride {
		o := rpctypes.StateOverride{}
		for i := 0; i < accounts; i++ {
			st := map[common.Hash]common.Hash{}
			for j := 0; j < slotsEach; j++ {
				st[common.BigToHash(common.Big1.Lsh(common.Big1, uint(j%200)).Add(common.Big0, common.Big1))] = common.Hash{1}
				st[common.BytesToHash([]byte{byte(i), byte(j), byte(j >> 8)})] = common.Hash{1}
			}
			o[common.BytesToAddress([]byte{byte(i), byte(i >> 8), 1})] = rpctypes.OverrideAccount{State: &st}
		}
		return &o
	}
	if err := checkStateOverrides(nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := checkStateOverrides([]byte("{}"), mk(MaxOverrideAccounts, 0)); err != nil {
		t.Fatalf("100 accounts must pass: %v", err)
	}
	if checkStateOverrides([]byte("{}"), mk(MaxOverrideAccounts+1, 0)) == nil {
		t.Fatal("101 accounts must be rejected")
	}
	if checkStateOverrides(make([]byte, MaxOverrideBytes+1), nil) == nil {
		t.Fatal("body above 2 MiB must be rejected")
	}
	// slots: 2 accounts with more than MaxOverrideSlots/2 distinct slots each
	o := mk(2, MaxOverrideSlots/2+10)
	if checkStateOverrides([]byte("{}"), o) == nil {
		t.Fatal("more than 1000 slots must be rejected")
	}
}
