package keeper

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// QOM-SEC-49: UnreceivedPackets / UnreceivedAcks deduplicate the listed
// sequences and cap how many one query may list, bounding the work
// and response size per query.
// Queries only (node-local); no state transition depends on this.

// MaxQuerySequences caps the sequence list of one UnreceivedPackets or
// UnreceivedAcks query. Relayers query pending sequences of one channel;
// larger sets can be split across queries.
const MaxQuerySequences = 10_000

// qomQuerySequences validates a query's sequence list (length cap, no zero
// sequence where the handler rejects it, with the same error and index as
// before) and returns it with
// duplicates removed, first occurrence kept, order unchanged.
func qomQuerySequences(seqs []uint64, rejectZero bool) ([]uint64, error) {
	if len(seqs) > MaxQuerySequences {
		return nil, status.Errorf(codes.InvalidArgument, "too many packet sequences: %d, maximum %d per query", len(seqs), MaxQuerySequences)
	}
	for i, seq := range seqs {
		if rejectZero && seq == 0 {
			return nil, status.Errorf(codes.InvalidArgument, "packet sequence %d cannot be 0", i)
		}
	}
	seen := make(map[uint64]struct{}, len(seqs))
	out := make([]uint64, 0, len(seqs))
	for _, seq := range seqs {
		if _, dup := seen[seq]; dup {
			continue
		}
		seen[seq] = struct{}{}
		out = append(out, seq)
	}
	return out, nil
}
