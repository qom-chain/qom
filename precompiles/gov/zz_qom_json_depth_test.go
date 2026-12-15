package gov

import (
	"strings"
	"testing"
)

// 18: proposal JSON nesting pre-scan.
func TestQOMCheckJSONDepth(t *testing.T) {
	mk := func(d int) []byte { return []byte(strings.Repeat("[", d) + strings.Repeat("]", d)) }
	if err := checkJSONDepth(mk(10), 10); err != nil {
		t.Fatalf("depth 10 at max 10: %v", err)
	}
	if checkJSONDepth(mk(11), 10) == nil {
		t.Fatal("depth 11 at max 10 must fail")
	}
	if err := checkJSONDepth([]byte(`{"a":"[[[[[[[[[[[[[[[["}`), 3); err != nil {
		t.Fatalf("brackets inside strings must not count: %v", err)
	}
}
