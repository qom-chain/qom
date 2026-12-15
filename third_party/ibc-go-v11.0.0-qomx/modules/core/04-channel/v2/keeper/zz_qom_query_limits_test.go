package keeper

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// QOM-SEC-49: sequence-list cap and dedup for the Unreceived* queries.
func TestQOMQuerySequences(t *testing.T) {
	got, err := qomQuerySequences([]uint64{5, 1, 5, 2, 1, 5}, true)
	if err != nil || len(got) != 3 || got[0] != 5 || got[1] != 1 || got[2] != 2 {
		t.Fatalf("dedup keeps first occurrence in order: %v %v", got, err)
	}
	if _, err := qomQuerySequences([]uint64{1, 0}, true); status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "packet sequence 1 cannot be 0" {
		t.Fatalf("zero sequence keeps the original error and index: %v", err)
	}
	if got, err := qomQuerySequences([]uint64{0, 3}, false); err != nil || len(got) != 2 {
		t.Fatalf("zero allowed where the handler allowed it: %v %v", got, err)
	}
	ones := make([]uint64, MaxQuerySequences)
	for i := range ones {
		ones[i] = 1
	}
	if got, err := qomQuerySequences(ones, true); err != nil || len(got) != 1 {
		t.Fatalf("%d copies of one sequence collapse to one lookup: %d %v", MaxQuerySequences, len(got), err)
	}
	if _, err := qomQuerySequences(append(ones, 1), true); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("over the cap must be rejected: %v", err)
	}
	if got, err := qomQuerySequences(nil, true); err != nil || len(got) != 0 {
		t.Fatalf("empty list: %v %v", got, err)
	}
}
