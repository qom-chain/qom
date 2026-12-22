package mempool_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/mempool"

	ethtypes "github.com/ethereum/go-ethereum/core/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/tx"
	protov2 "google.golang.org/protobuf/proto"
)

func TestQOMRecheckCosmosSetsTxBytesAndKeepsInsertVerification(t *testing.T) {
	var sawLen int
	var sawRecheck bool
	ante := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		sawLen = len(ctx.TxBytes())
		sawRecheck = ctx.IsReCheckTx()
		return ctx, nil
	}
	encoded := []byte("qom-recheck-tx-bytes")
	rechecker := mempool.NewTxRechecker(ante, bytesEncoder{bz: encoded})
	_, err := rechecker.RecheckCosmos(sdk.Context{}.WithGasMeter(storetypes.NewInfiniteGasMeter()), dummyMsgTx{})
	require.NoError(t, err)
	require.Equal(t, len(encoded), sawLen)
	require.False(t, sawRecheck, "Insert and recheck share RecheckCosmos; IsReCheckTx must stay unset")
}

func TestQOMAdmissionRejectsTooManySignersBeforeValidateBasic(t *testing.T) {
	anteCalled := false
	ante := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		anteCalled = true
		return ctx, nil
	}
	rechecker := mempool.NewTxRechecker(ante, nil)
	_, err := rechecker.RecheckCosmos(sdk.Context{}, protoSignerTx{n: 8})
	require.Error(t, err)
	require.Contains(t, err.Error(), "admission: signatures")
	require.False(t, anteCalled)
}

type bytesEncoder struct{ bz []byte }

func (e bytesEncoder) EVMTxToCosmosTx(_ *ethtypes.Transaction) (sdk.Tx, error) {
	return nil, nil
}

func (e bytesEncoder) CosmosTx(sdk.Tx) ([]byte, error) { return e.bz, nil }

type dummyMsgTx struct{}

func (dummyMsgTx) GetMsgs() []sdk.Msg { return []sdk.Msg{dummyMsg{}} }
func (dummyMsgTx) GetMsgsV2() ([]protov2.Message, error) {
	return nil, nil
}

type dummyMsg struct{}

func (dummyMsg) Reset()               {}
func (dummyMsg) String() string       { return "dummy" }
func (dummyMsg) ProtoMessage()        {}
func (dummyMsg) ValidateBasic() error { return nil }

type protoSignerTx struct{ n int }

func (p protoSignerTx) GetMsgs() []sdk.Msg { return []sdk.Msg{dummyMsg{}} }
func (p protoSignerTx) GetMsgsV2() ([]protov2.Message, error) {
	return nil, nil
}
func (p protoSignerTx) GetProtoTx() *tx.Tx {
	infos := make([]*tx.SignerInfo, p.n)
	for i := range infos {
		infos[i] = &tx.SignerInfo{ModeInfo: &tx.ModeInfo{Sum: &tx.ModeInfo_Single_{Single: &tx.ModeInfo_Single{}}}}
	}
	return &tx.Tx{AuthInfo: &tx.AuthInfo{SignerInfos: infos}}
}
