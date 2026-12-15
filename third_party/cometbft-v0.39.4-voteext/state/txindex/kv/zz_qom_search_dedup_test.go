package kv

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	db "github.com/cometbft/cometbft-db"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cometbft/cometbft/libs/pubsub/query"
	"github.com/cometbft/cometbft/types"
)

// countingDB counts Gets of 32-byte keys (tx result loads by hash).
type countingDB struct {
	db.DB
	hashGets int
}

func (c *countingDB) Get(k []byte) ([]byte, error) {
	if len(k) == 32 {
		c.hashGets++
	}
	return c.DB.Get(k)
}

// QOM-SEC-48: a tx with N identical indexed events is loaded once per
// query, not once per matching event occurrence.
func TestQOMSearchLoadsEachTxOnce(t *testing.T) {
	const n = 3000
	store := &countingDB{DB: db.NewMemDB()}
	indexer := NewTxIndex(store)
	events := make([]abci.Event, 0, n+1)
	for i := 0; i < n; i++ {
		events = append(events, abci.Event{Type: "message", Attributes: []abci.EventAttribute{
			{Key: "action", Value: "/cosmos.distribution.v1beta1.MsgSetWithdrawAddress", Index: true},
			{Key: "sender", Value: "cosmos1planted", Index: true},
		}})
	}
	planted := txResultWithEvents(events)
	planted.Tx = types.Tx("planted")
	require.NoError(t, indexer.Index(planted))
	other := txResultWithEvents([]abci.Event{{Type: "message", Attributes: []abci.EventAttribute{{Key: "action", Value: "/other", Index: true}}}})
	other.Tx = types.Tx("other")
	other.Index = 1
	require.NoError(t, indexer.Index(other))

	for _, q := range []string{
		"message.action='/cosmos.distribution.v1beta1.MsgSetWithdrawAddress'",
		"message.action EXISTS",
		"message.sender='cosmos1planted' AND message.action='/cosmos.distribution.v1beta1.MsgSetWithdrawAddress'",
		"tx.height=1",
	} {
		store.hashGets = 0
		start := time.Now()
		res, err := indexer.Search(context.Background(), query.MustCompile(q))
		require.NoError(t, err, q)
		want := 1
		if q == "message.action EXISTS" || q == "tx.height=1" {
			want = 2
		}
		require.Len(t, res, want, q)
		require.LessOrEqual(t, store.hashGets, want, "%s: %d tx result loads", q, store.hashGets)
		t.Logf("%s -> %d results, %d loads, %s", q, len(res), store.hashGets, time.Since(start))
	}
	got, err := indexer.Search(context.Background(), query.MustCompile("message.action='/cosmos.distribution.v1beta1.MsgSetWithdrawAddress'"))
	require.NoError(t, err)
	require.Equal(t, planted.Tx, got[0].Tx)
}
