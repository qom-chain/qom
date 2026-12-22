package baseapp

import (
	"testing"

	protov2 "google.golang.org/protobuf/proto"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

type sizedGasTx struct {
	gas uint64
}

func (s sizedGasTx) GetGas() uint64                        { return s.gas }
func (s sizedGasTx) GetMsgs() []sdk.Msg                    { return nil }
func (s sizedGasTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }

func TestQOMPrepareProposalFitsBeforeVerify(t *testing.T) {
	sel := NewDefaultTxSelector().(*defaultTxSelector)
	tx := sizedGasTx{gas: 10}
	fits, stop := sel.Fits(100, 100, tx, []byte("abc"))
	if !fits || stop {
		t.Fatalf("empty selector must fit a small tx, fits=%v stop=%v", fits, stop)
	}
	sel.totalTxBytes = 100
	fits, stop = sel.Fits(100, 100, tx, []byte("abc"))
	if fits || !stop {
		t.Fatalf("full byte capacity must not fit and must stop, fits=%v stop=%v", fits, stop)
	}
}
