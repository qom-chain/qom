package mempool

import (
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/gogoproto/proto"
)

// cosmosTxQueueBytes estimates the queued size of a Cosmos tx. Proto size is
// used when available; otherwise a 1 MiB ceiling is assumed so an unsized tx
// cannot bypass the byte cap.
func cosmosTxQueueBytes(tx *sdk.Tx) int {
	if tx == nil || *tx == nil {
		return 0
	}
	if s, ok := (*tx).(interface{ Size() int }); ok {
		if n := s.Size(); n > 0 {
			return n
		}
	}
	if p, ok := (*tx).(interface{ GetProtoTx() proto.Message }); ok {
		if msg := p.GetProtoTx(); msg != nil {
			if n := proto.Size(msg); n > 0 {
				return n
			}
		}
	}
	return 1 << 20
}
