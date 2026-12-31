package ante_test

import (
	"errors"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/auth/ante"
)

type fakeTimeoutTx struct {
	timeoutHeight uint64
}

func (f fakeTimeoutTx) GetMsgs() []sdk.Msg                { return nil }
func (f fakeTimeoutTx) GetMsgsV2() ([]proto.Message, error) { return nil, nil }
func (f fakeTimeoutTx) GetTimeoutHeight() uint64          { return f.timeoutHeight }
func (f fakeTimeoutTx) GetTimeoutTimeStamp() time.Time    { return time.Time{} }

// GHSA-m5cv-cwvp-25hg: CheckTx and ReCheckTx reject timeout_height == blockHeight
// (which can never succeed in blockHeight+1), while FinalizeBlock keeps exact
// consensus semantics (timeout_height == blockHeight remains valid).
func TestQOMTimeoutHeightCheckTxTOCTOU(t *testing.T) {
	dec := ante.NewTxTimeoutHeightDecorator()
	noopNext := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return ctx, nil }

	baseCtx := sdk.NewContext(nil, cmtproto.Header{Height: 100}, false, nil)

	tests := []struct {
		name    string
		ctx     sdk.Context
		timeout uint64
		wantErr bool
	}{
		{"CheckTx timeout==H rejected", baseCtx.WithIsCheckTx(true), 100, true},
		{"CheckTx timeout<H rejected", baseCtx.WithIsCheckTx(true), 99, true},
		{"CheckTx timeout==H+1 accepted", baseCtx.WithIsCheckTx(true), 101, false},
		{"CheckTx timeout==0 accepted", baseCtx.WithIsCheckTx(true), 0, false},
		{"ReCheckTx timeout==H rejected", baseCtx.WithIsReCheckTx(true), 100, true},
		{"ReCheckTx timeout==H+1 accepted", baseCtx.WithIsReCheckTx(true), 101, false},
		{"FinalizeBlock timeout==H accepted", baseCtx, 100, false},
		{"FinalizeBlock timeout==H-1 rejected", baseCtx, 99, true},
		{"FinalizeBlock timeout==H+1 accepted", baseCtx, 101, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := dec.AnteHandle(tc.ctx, fakeTimeoutTx{timeoutHeight: tc.timeout}, false, noopNext)
			if tc.wantErr {
				if !errors.Is(err, sdkerrors.ErrTxTimeoutHeight) {
					t.Fatalf("expected ErrTxTimeoutHeight, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
