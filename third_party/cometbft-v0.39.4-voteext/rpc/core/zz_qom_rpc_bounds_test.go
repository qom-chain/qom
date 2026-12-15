package core

import (
	"math"
	"testing"
)

// QOM-SEC-52: genesis_chunked must reject every chunk >= len(genChunks)
// without panicking, including values >= 2^63 that wrap negative as int.
func TestQOMGenesisChunkedBounds(t *testing.T) {
	env := &Environment{genChunks: []string{"YQ==", "Yg=="}}
	for _, c := range []uint{0, 1} {
		res, err := env.GenesisChunked(nil, c)
		if err != nil || res.ChunkNumber != int(c) || res.TotalChunks != 2 {
			t.Fatalf("chunk %d: res=%v err=%v", c, res, err)
		}
	}
	for _, c := range []uint{2, 3, math.MaxInt64, math.MaxInt64 + 1, math.MaxUint64 - 1, math.MaxUint64} {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("chunk %d panicked: %v", c, p)
				}
			}()
			if res, err := env.GenesisChunked(nil, c); err == nil {
				t.Fatalf("chunk %d accepted: %v", c, res)
			}
		}()
	}
}

// Sweep companions: the other caller-controlled integer parameters of
// rpc/core (page, per_page, limit, heights) are already signed and bounded;
// these pin that behaviour at the extremes.
func TestQOMPaginationAndHeightExtremes(t *testing.T) {
	env := &Environment{}
	for _, pp := range []int{math.MinInt, -1, 0} {
		if got := env.validatePerPage(&pp); got != defaultPerPage {
			t.Fatalf("per_page %d -> %d", pp, got)
		}
	}
	big := math.MaxInt
	if got := env.validatePerPage(&big); got != maxPerPage {
		t.Fatalf("per_page max -> %d", got)
	}
	for _, p := range []int{math.MinInt, -1, 0, 3, math.MaxInt} {
		if _, err := validatePage(&p, maxPerPage, 2*maxPerPage); err == nil {
			t.Fatalf("page %d accepted", p)
		}
	}
	if p := 2; true {
		if got, err := validatePage(&p, maxPerPage, 2*maxPerPage); err != nil || got != 2 {
			t.Fatalf("page 2: %d %v", got, err)
		}
	}
	if got := validateSkipCount(math.MinInt, maxPerPage); got != 0 {
		t.Fatalf("skip %d", got)
	}
	if _, _, err := filterMinMax(1, 100, math.MaxInt64, math.MaxInt64, 20); err == nil {
		t.Fatalf("min > height accepted")
	}
	if _, _, err := filterMinMax(1, 100, -1, math.MinInt64, 20); err == nil {
		t.Fatalf("negative heights accepted")
	}
	if lo, hi, err := filterMinMax(1, 100, 0, math.MaxInt64, 20); err != nil || lo != 81 || hi != 100 {
		t.Fatalf("clamp: %d %d %v", lo, hi, err)
	}
}
