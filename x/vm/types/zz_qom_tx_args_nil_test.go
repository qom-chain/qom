package types

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
)

// QOM-SEC-55: CheckToTransaction flags every args shape that would make
// ToTransaction dereference a nil pointer, and accepts every shape that
// ToTransaction handles (so the JSON-RPC result for those is unchanged).
func TestQOMCheckToTransaction(t *testing.T) {
	n, g := hexutil.Uint64(0), hexutil.Uint64(21000)
	to := common.HexToAddress("0x1111111111111111111111111111111111111111")
	one := (*hexutil.Big)(common.Big1)
	base := func() TransactionArgs {
		return TransactionArgs{Nonce: &n, Gas: &g, ChainID: one, MaxFeePerGas: one, MaxPriorityFeePerGas: one, Value: one}
	}
	bad := []TransactionArgs{}
	a := base()
	a.AuthorizationList = []ethtypes.SetCodeAuthorization{}
	bad = append(bad, a) // empty authorizationList, no to
	a = base()
	a.BlobHashes = []common.Hash{}
	bad = append(bad, a) // empty blobVersionedHashes, no to
	a = base()
	a.Nonce = nil
	bad = append(bad, a)
	a = base()
	a.Gas = nil
	bad = append(bad, a)
	for i, args := range bad {
		if args.CheckToTransaction(ethtypes.LegacyTxType) == nil {
			t.Fatalf("bad case %d accepted", i)
		}
	}
	good := []TransactionArgs{}
	a = base()
	a.To = &to
	a.AuthorizationList = []ethtypes.SetCodeAuthorization{}
	good = append(good, a)
	a = base()
	a.AuthorizationList = []ethtypes.SetCodeAuthorization{}
	a.GasPrice = one // legacy wins: contract creation without to is fine
	good = append(good, a)
	a = base()
	good = append(good, a) // dynamic fee contract creation
	for i, args := range good {
		if err := args.CheckToTransaction(ethtypes.LegacyTxType); err != nil {
			t.Fatalf("good case %d rejected: %v", i, err)
		}
		_ = args.ToTransaction(ethtypes.LegacyTxType) // must not panic
	}
}
