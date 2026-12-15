package backend

import (
	"context"
	"errors"
	"math/big"
	"testing"

	ethtypes "github.com/ethereum/go-ethereum/core/types"

	evmante "github.com/cosmos/evm/ante/evm"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

type usedKeyFake struct {
	*fakePQLookup
	used bool
}

func (u usedKeyFake) AccountMLDSAKeyUsed(context.Context, []byte, []byte) (bool, error) {
	return u.used, nil
}

// V1: RPC mirror of the v3 exempt 0x0402 rules (gas cap, fee cap with one
// block of base-fee growth, key reuse), and off below H3.
func TestQOMExemptPQAuthV3Rules(t *testing.T) {
	sender := sdk.AccAddress([]byte("v1_sender___________"))
	k1, k2 := []byte{1, 1}, []byte{2, 2}
	lookup := &fakePQLookup{pubKeys: map[string][]byte{sender.String(): k1}}
	baseFee := big.NewInt(8000)
	mk := func(gas uint64, cap int64) *ethtypes.Transaction {
		return ethtypes.NewTx(&ethtypes.DynamicFeeTx{Gas: gas, GasFeeCap: big.NewInt(cap), GasTipCap: big.NewInt(0)})
	}
	open := &evmtypes.PQAuthExemptCall{Selector: 0xdeadbeef}
	rot := func(pk []byte) *evmtypes.PQAuthExemptCall {
		return &evmtypes.PQAuthExemptCall{Selector: evmtypes.PQAuthRotateSelector, NewPubKey: pk}
	}
	maxCap := int64(8000 * evmante.MaxExemptPQAuthFeeCapMultiplier * 9 / 8)
	ctx := context.Background()
	if err := exemptPQAuthV3Rules(ctx, lookup, sender, mk(evmante.MaxExemptPQAuthGas, maxCap), open, baseFee); err != nil {
		t.Fatalf("at the limits (with the 9/8 margin): %v", err)
	}
	if exemptPQAuthV3Rules(ctx, lookup, sender, mk(evmante.MaxExemptPQAuthGas+1, 1), open, baseFee) == nil {
		t.Fatal("gas over cap")
	}
	if exemptPQAuthV3Rules(ctx, lookup, sender, mk(21000, maxCap+1), open, baseFee) == nil {
		t.Fatal("fee cap over 10x base fee x 9/8")
	}
	if err := exemptPQAuthV3Rules(ctx, lookup, sender, mk(21000, 1<<60), open, nil); err != nil {
		t.Fatalf("unknown base fee fails open: %v", err)
	}
	if err := exemptPQAuthV3Rules(ctx, lookup, sender, mk(21000, 1), rot(k1), baseFee); !errors.Is(err, pqauthtypes.ErrMLDSAKeyReused) {
		t.Fatalf("rotate to the current key: %v", err)
	}
	if err := exemptPQAuthV3Rules(ctx, usedKeyFake{lookup, true}, sender, mk(21000, 1), rot(k2), baseFee); !errors.Is(err, pqauthtypes.ErrMLDSAKeyReused) {
		t.Fatalf("rotate to a used key: %v", err)
	}
	if err := exemptPQAuthV3Rules(ctx, usedKeyFake{lookup, false}, sender, mk(21000, 1), rot(k2), baseFee); err != nil {
		t.Fatalf("rotate to a fresh key: %v", err)
	}
	lookup.err = errors.New("down")
	if err := exemptPQAuthV3Rules(ctx, lookup, sender, mk(21000, 1), rot(k1), baseFee); err != nil {
		t.Fatalf("lookup failure fails open: %v", err)
	}
	// below H3 (or no query client) the RPC check is off
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(1)()
	if err := (&Backend{}).checkExemptPQAuthV3RPC(ctx, lookup, sender, mk(evmante.MaxExemptPQAuthGas*10, 1<<60), open); err != nil {
		t.Fatalf("inactive: %v", err)
	}
}
