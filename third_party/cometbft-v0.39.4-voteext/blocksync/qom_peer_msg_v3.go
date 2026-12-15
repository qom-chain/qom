package blocksync

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/cosmos/gogoproto/proto"

	"github.com/cometbft/cometbft/p2p"
	bcproto "github.com/cometbft/cometbft/proto/tendermint/blocksync"
)

// QOM hardening v3 (QOM-SEC-46), node-local, no consensus state.

// ExtCommitOverheadBytes is the room left above the consensus block max_bytes
// for the BlockResponse envelope and the extended commit (vote extensions are
// not counted in max_bytes). QOM vote extensions carry an ML-DSA-87 signature,
// about 7.5 KB per validator with the commit signature; 16 MiB covers more
// than 2,000 validators.
const ExtCommitOverheadBytes = 16 << 20

// RecvMessageCapacity is the blocksync channel receive cap. It is a fixed
// protocol bound, not derived from the current consensus params (QOM-SEC-46
// review): the upstream MaxMsgSize (types.MaxBlockSizeBytes plus the
// BlockResponse framing) plus ExtCommitOverheadBytes for the extended commit,
// which upstream does not count.
//
// Why a fixed cap is safe under max_bytes governance: ConsensusParams
// validation (types/params.go, ValidateBasic) refuses any block.max_bytes
// above types.MaxBlockSizeBytes, so no governance change can make a legal
// block plus its extended commit larger than this cap, and a node never has to
// restart or start from a particular height to accept every legal block. The
// value is node-local (it never enters consensus), so it can be changed
// without coordination. Its cost: a peer can make the node buffer one message
// of up to this size per connection, the same order as upstream's
// MaxMsgSize; the unsolicited-response and grace-window checks below and the
// log fingerprints are what limit repeated abuse.
//
// An earlier draft derived the cap from the startup max_bytes; that could
// reject legal blocks after a max_bytes increase on nodes that had not
// restarted, or on a node syncing from genesis with older params.
const RecvMessageCapacity = MaxMsgSize + ExtCommitOverheadBytes

// unsolicitedGrace is how long after the switch to consensus a BlockResponse
// from a peer we still had an outstanding request to is quietly dropped
// instead of being treated as unsolicited.
const unsolicitedGrace = 60 * time.Second

// switchoverState remembers which peers had outstanding requests when the
// pool stopped, so their in-flight answers are dropped without a disconnect.
type switchoverState struct {
	mtx       sync.Mutex
	stoppedAt time.Time
	pending   map[p2p.ID]struct{}
}

func (s *switchoverState) record(peers []p2p.ID, now time.Time) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.stoppedAt = now
	s.pending = make(map[p2p.ID]struct{}, len(peers))
	for _, p := range peers {
		s.pending[p] = struct{}{}
	}
}

// inGrace reports whether peer had an outstanding request when the pool
// stopped and the grace period has not elapsed.
func (s *switchoverState) inGrace(peer p2p.ID, now time.Time) bool {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if s.stoppedAt.IsZero() || now.Sub(s.stoppedAt) > unsolicitedGrace {
		return false
	}
	_, ok := s.pending[peer]
	return ok
}

// PendingRequestPeers returns the peers that have at least one outstanding
// block request.
func (pool *BlockPool) PendingRequestPeers() []p2p.ID {
	pool.mtx.Lock()
	defer pool.mtx.Unlock()
	seen := make(map[p2p.ID]struct{})
	var out []p2p.ID
	for id := range pool.peers {
		for _, r := range pool.requesters {
			if r.didRequestFrom(id) {
				if _, ok := seen[id]; !ok {
					seen[id] = struct{}{}
					out = append(out, id)
				}
				break
			}
		}
	}
	return out
}

// blockResponseFingerprint is what peer-error paths log instead of the whole
// message: the claimed height, the wire size and a short hash of the header.
func blockResponseFingerprint(msg *bcproto.BlockResponse) []any {
	if msg == nil {
		return []any{"msg_type", "BlockResponse", "msg", "nil"}
	}
	var height int64
	hh := "none"
	if msg.Block != nil {
		height = msg.Block.Header.Height
		if bz, err := msg.Block.Header.Marshal(); err == nil {
			s := sha256.Sum256(bz)
			hh = hex.EncodeToString(s[:8])
		}
	}
	return []any{"msg_type", "BlockResponse", "msg_height", height, "msg_size", msg.Size(), "header_sha256_8", hh}
}

// MsgFingerprint returns a short log description of a peer message: its type
// and wire size, never its contents. Used by the blocksync, statesync and
// consensus reactors on peer-error paths.
func MsgFingerprint(m proto.Message) []any {
	if m == nil {
		return []any{"msg_type", "nil"}
	}
	if br, ok := m.(*bcproto.BlockResponse); ok {
		return blockResponseFingerprint(br)
	}
	return []any{"msg_type", proto.MessageName(m), "msg_size", proto.Size(m)}
}
