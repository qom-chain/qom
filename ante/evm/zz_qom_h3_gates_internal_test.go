package evm

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/holiman/uint256"

	anteinterfaces "github.com/cosmos/evm/ante/interfaces"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

type fakeBaseFee struct{ codeKeeper }

func (fakeBaseFee) GetBaseFee(sdk.Context) *big.Int { return big.NewInt(1000) }

type fakeUsed struct {
	anteinterfaces.PQAuthKeeper
	used bool
}

func (f fakeUsed) IsAccountMLDSAKeyUsed(sdk.Context, sdk.AccAddress, []byte) bool { return f.used }

const testH3 = 100

func h3ctx(h int64, check bool) sdk.Context {
	return sdk.Context{}.WithBlockHeight(h).WithIsCheckTx(check)
}

// 01: exempt 0x0402 management call fee bound, inactive at H3-1, active at H3.
func TestQOMExemptFeeBoundBoundary(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(testH3)()
	d := EVMWindowDecorator{code: fakeBaseFee{}}
	tx := func(gas uint64, feeCap int64) *ethtypes.Transaction {
		return ethtypes.NewTx(&ethtypes.DynamicFeeTx{Gas: gas, GasFeeCap: big.NewInt(feeCap), GasTipCap: big.NewInt(0)})
	}
	if err := d.checkExemptFeeBound(h3ctx(testH3-1, false), tx(MaxExemptPQAuthGas*10, 1_000_000)); err != nil {
		t.Fatalf("below H3 must be a no-op: %v", err)
	}
	if err := d.checkExemptFeeBound(h3ctx(testH3, false), tx(MaxExemptPQAuthGas, 10*1000)); err != nil {
		t.Fatalf("at the limits must pass: %v", err)
	}
	if d.checkExemptFeeBound(h3ctx(testH3, false), tx(MaxExemptPQAuthGas+1, 1000)) == nil {
		t.Fatal("gas above the cap must fail at H3")
	}
	if d.checkExemptFeeBound(h3ctx(testH3, false), tx(21000, 10*1000+1)) == nil {
		t.Fatal("fee cap above 10x base fee must fail at H3")
	}
	nb := EVMWindowDecorator{code: nil}
	if nb.checkExemptFeeBound(h3ctx(testH3, false), tx(2_000_000, 1_000_000_000_000)) == nil {
		t.Fatal("without a base fee the absolute 1 QOMX bound applies")
	}
}

// 04 (admission): exempt rotate to a used key, inactive at H3-1, refused at H3.
func TestQOMExemptRotateTargetBoundary(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(testH3)()
	d := EVMWindowDecorator{pq: fakeUsed{used: true}}
	addr := sdk.AccAddress(common.HexToAddress("0x00000000000000000000000000000000000000a4").Bytes())
	if err := d.checkExemptRotateTarget(h3ctx(testH3-1, false), addr, []byte{1}); err != nil {
		t.Fatalf("below H3: %v", err)
	}
	if err := d.checkExemptRotateTarget(h3ctx(testH3, false), addr, []byte{1}); err == nil {
		t.Fatal("used key must be refused at H3")
	}
	d2 := EVMWindowDecorator{pq: fakeUsed{used: false}}
	if err := d2.checkExemptRotateTarget(h3ctx(testH3, false), addr, []byte{1}); err != nil {
		t.Fatalf("fresh key at H3: %v", err)
	}
}

// 02: EIP-7702 authorization-list cap: pool always, DeliverTx from H3.
func TestQOMSetCodeCapBoundary(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(testH3)()
	auths := make([]ethtypes.SetCodeAuthorization, evmtypes.MaxSetCodeAuthorizations+1)
	for i := range auths {
		auths[i] = ethtypes.SetCodeAuthorization{ChainID: *uint256.NewInt(1), Address: common.Address{byte(i)}}
	}
	msg := &evmtypes.MsgEthereumTx{}
	msg.FromEthereumTx(ethtypes.NewTx(&ethtypes.SetCodeTx{ChainID: uint256.NewInt(1), To: common.Address{1}, AuthList: auths, GasFeeCap: uint256.NewInt(1), GasTipCap: uint256.NewInt(0), Value: uint256.NewInt(0)}))
	d := EVMWindowDecorator{}
	if err := d.checkSetCodeAuthorities(h3ctx(testH3-1, false), msg); err != nil {
		t.Fatalf("DeliverTx below H3 must not apply the cap: %v", err)
	}
	if d.checkSetCodeAuthorities(h3ctx(testH3-1, true), msg) == nil {
		t.Fatal("CheckTx applies the cap at every height")
	}
	if d.checkSetCodeAuthorities(h3ctx(testH3, false), msg) == nil {
		t.Fatal("DeliverTx applies the cap from H3")
	}
	ok := &evmtypes.MsgEthereumTx{}
	ok.FromEthereumTx(ethtypes.NewTx(&ethtypes.SetCodeTx{ChainID: uint256.NewInt(1), To: common.Address{1}, AuthList: auths[:evmtypes.MaxSetCodeAuthorizations], GasFeeCap: uint256.NewInt(1), GasTipCap: uint256.NewInt(0), Value: uint256.NewInt(0)}))
	if err := d.checkSetCodeAuthorities(h3ctx(testH3, false), ok); err != nil {
		t.Fatalf("exactly the cap must pass: %v", err)
	}
}
