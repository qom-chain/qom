package keeper_test

import (
	"bytes"
	"testing"

	"github.com/cosmos/cosmos-sdk/x/feegrant"
)

// TestQOMGranterIndexPrefixReserved pins the QOM granter-index prefix and
// checks that it neither equals nor overlaps the upstream feegrant prefixes
// or any small integer prefix an upstream release could add.
func TestQOMGranterIndexPrefixReserved(t *testing.T) {
	got := feegrant.FeeAllowanceByGranterKeyPrefix.Bytes()
	if !bytes.Equal(got, []byte("\xffqom/granter")) {
		t.Fatalf("granter index prefix changed: %x", got)
	}
	if !bytes.Equal(feegrant.FeeAllowanceKeyPrefix.Bytes(), []byte{0}) || !bytes.Equal(feegrant.FeeAllowanceQueueKeyPrefix.Bytes(), []byte{1}) {
		t.Fatal("upstream feegrant prefixes changed")
	}
	for i := 0; i < 0xff; i++ {
		p := []byte{byte(i)}
		if bytes.HasPrefix(got, p) || bytes.HasPrefix(p, got) {
			t.Fatalf("granter index prefix overlaps integer prefix %d", i)
		}
	}
	for _, up := range [][]byte{feegrant.FeeAllowanceKeyPrefix.Bytes(), feegrant.FeeAllowanceQueueKeyPrefix.Bytes()} {
		if bytes.HasPrefix(got, up) || bytes.HasPrefix(up, got) {
			t.Fatalf("overlap with upstream prefix %x", up)
		}
	}
}
