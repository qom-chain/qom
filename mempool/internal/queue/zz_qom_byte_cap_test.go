package queue

import (
	"testing"
	"time"

	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	"cosmossdk.io/log/v2"
)

func TestQOMInsertQueueByteCap(t *testing.T) {
	pool := newMockPool()
	pool.setInsertFn(func(txs []*ethtypes.Transaction) []error {
		time.Sleep(200 * time.Millisecond)
		return make([]error, len(txs))
	})
	iq := NewBounded[ethtypes.Transaction]("test", log.NewNopLogger(), pool.insert, 100, 50, func(tx *ethtypes.Transaction) int {
		return 40
	})
	defer iq.Close()

	tx1 := ethtypes.NewTransaction(1, [20]byte{0x01}, nil, 21000, nil, nil)
	tx2 := ethtypes.NewTransaction(2, [20]byte{0x02}, nil, 21000, nil, nil)

	select {
	case err := <-iq.Push(tx1):
		require.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("first push timed out")
	}

	// The first tx is being inserted (already popped) or still queued. Push
	// enough 40-byte items that the 50-byte cap must reject one of them.
	rejected := false
	for i := 0; i < 4; i++ {
		tx := ethtypes.NewTransaction(uint64(10+i), [20]byte{0x03}, nil, 21000, nil, nil)
		select {
		case err := <-iq.Push(tx):
			if err == ErrQueueFull {
				rejected = true
			}
		case <-time.After(20 * time.Millisecond):
		}
		if rejected {
			break
		}
	}
	require.True(t, rejected, "byte cap must reject queued txs once the limit is reached")
	_ = tx2
}
