package blocksync

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/cosmos/gogoproto/proto"

	"github.com/cometbft/cometbft/p2p"
	bcproto "github.com/cometbft/cometbft/proto/tendermint/blocksync"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cometbft/cometbft/types"
)

const qomMainnetMaxBytes = 22020096 // genesis consensus_params.block.max_bytes

// largestLegalBlockResponse builds a BlockResponse whose block is exactly
// maxBytes when encoded (the largest block validation accepts) with an
// extended commit of nVals validators each carrying a vote extension of
// extBytes (QOM: ML-DSA-87 signature 4627 B plus framing).
func largestLegalBlockResponse(t *testing.T, maxBytes int64, nVals, extBytes int) *bcproto.Message {
	t.Helper()
	sigs := make([]cmtproto.CommitSig, nVals)
	ext := make([]cmtproto.ExtendedCommitSig, nVals)
	for i := range sigs {
		addr := bytes.Repeat([]byte{byte(i)}, 20)
		sigs[i] = cmtproto.CommitSig{BlockIdFlag: cmtproto.BlockIDFlagCommit, ValidatorAddress: addr, Timestamp: time.Now(), Signature: bytes.Repeat([]byte{1}, 64)}
		ext[i] = cmtproto.ExtendedCommitSig{BlockIdFlag: cmtproto.BlockIDFlagCommit, ValidatorAddress: addr, Timestamp: time.Now(), Signature: bytes.Repeat([]byte{1}, 64), Extension: bytes.Repeat([]byte{0xff}, extBytes), ExtensionSignature: bytes.Repeat([]byte{2}, 64)}
	}
	blk := &cmtproto.Block{
		Header:     cmtproto.Header{ChainID: "qom_33303-1", Height: 1 << 40, Time: time.Now(), ProposerAddress: bytes.Repeat([]byte{9}, 20), DataHash: bytes.Repeat([]byte{3}, 32), AppHash: bytes.Repeat([]byte{4}, 32)},
		LastCommit: &cmtproto.Commit{Height: 1<<40 - 1, Signatures: sigs},
	}
	blk.Data.Txs = [][]byte{nil}
	for pad := int(maxBytes) - proto.Size(blk); pad > 0; pad = int(maxBytes) - proto.Size(blk) {
		blk.Data.Txs[0] = append(blk.Data.Txs[0], bytes.Repeat([]byte{0xff}, pad)...)
	}
	for proto.Size(blk) > int(maxBytes) {
		blk.Data.Txs[0] = blk.Data.Txs[0][:len(blk.Data.Txs[0])-1]
	}
	if s := proto.Size(blk); s < int(maxBytes)-8 || s > int(maxBytes) {
		t.Fatalf("block size %d, want ~%d", s, maxBytes)
	}
	return &bcproto.Message{Sum: &bcproto.Message_BlockResponse{BlockResponse: &bcproto.BlockResponse{
		Block:     blk,
		ExtCommit: &cmtproto.ExtendedCommit{Height: 1 << 40, ExtendedSignatures: ext},
	}}}
}

// 46: the fixed blocksync channel cap accepts the largest legal block at
// mainnet max_bytes (22 MB) with a full vote-extension commit, and the
// largest block governance could ever allow (max_bytes = MaxBlockSizeBytes,
// the ConsensusParams validation bound) with QOM's validator set, so a
// max_bytes increase can never make a node reject a legal block.
func TestQOMBlocksyncCapAcceptsLargestLegalBlock(t *testing.T) {
	limit := RecvMessageCapacity
	for _, c := range []struct {
		maxBytes  int64
		vals, ext int
	}{{qomMainnetMaxBytes, 3, 4700}, {qomMainnetMaxBytes, 1000, 8192}, {qomMainnetMaxBytes, 1500, 10000}, {types.MaxBlockSizeBytes, 3, 4700}, {types.MaxBlockSizeBytes, 100, 8192}} {
		m := largestLegalBlockResponse(t, c.maxBytes, c.vals, c.ext)
		size := proto.Size(m)
		if size > limit {
			t.Fatalf("max_bytes %d, %d validators x %d B extensions: message %d B exceeds cap %d", c.maxBytes, c.vals, c.ext, size, limit)
		}
		t.Logf("max_bytes=%d vals=%d ext=%d -> msg %d B, cap %d B, headroom %d B", c.maxBytes, c.vals, c.ext, size, limit, limit-size)
	}
	if limit < MaxMsgSize {
		t.Fatal("cap must never be below upstream MaxMsgSize")
	}
	if got := (&Reactor{}).GetChannels()[0].RecvMessageCapacity; got != limit {
		t.Fatalf("channel cap %d, want %d", got, limit)
	}
	// governance cannot exceed the protocol bound the cap is built from
	p := types.DefaultConsensusParams()
	p.Block.MaxBytes = types.MaxBlockSizeBytes + 1
	if p.ValidateBasic() == nil {
		t.Fatal("ConsensusParams must refuse max_bytes above MaxBlockSizeBytes")
	}
}

func TestQOMSwitchoverGrace(t *testing.T) {
	var s switchoverState
	now := time.Now()
	if s.inGrace("a", now) {
		t.Fatal("no grace before switchover")
	}
	s.record([]p2p.ID{"a"}, now)
	if !s.inGrace("a", now.Add(unsolicitedGrace-time.Second)) {
		t.Fatal("peer with a pending request is in grace right after switchover")
	}
	if s.inGrace("a", now.Add(unsolicitedGrace+time.Second)) || s.inGrace("b", now) {
		t.Fatal("grace is bounded in time and to peers with pending requests")
	}
}

func TestQOMFingerprintHasNoPayload(t *testing.T) {
	m := largestLegalBlockResponse(t, 1<<20, 3, 100)
	br := m.GetBlockResponse()
	br.Block.Data.Txs[0] = bytes.Repeat([]byte("Z"), 1<<20)
	for _, out := range []string{fmt.Sprint(blockResponseFingerprint(br)...), fmt.Sprint(MsgFingerprint(m)...)} {
		if len(out) > 512 || bytes.Contains([]byte(out), []byte("ZZZZZZZZ")) {
			t.Fatalf("fingerprint leaks payload (%d B): %.200s", len(out), out)
		}
	}
}
