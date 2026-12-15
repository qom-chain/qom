package math

import (
	"math/big"
	"math/rand"
	"strings"
	"testing"
	"time"
)

func oldIntAccepts(data []byte) (*big.Int, bool) {
	z := new(big.Int)
	if err := z.UnmarshalText(data); err != nil {
		return nil, false
	}
	if bigIntOverflows(z) {
		return nil, false
	}
	return z, true
}

func randNumText(r *rand.Rand) string {
	bits := r.Intn(330)
	v := new(big.Int).Rand(r, new(big.Int).Lsh(big.NewInt(1), uint(bits)+1))
	var body string
	prefix := ""
	switch r.Intn(5) {
	case 0:
		body, prefix = v.Text(16), []string{"0x", "0X"}[r.Intn(2)]
	case 1:
		body, prefix = v.Text(2), "0b"
	case 2:
		body, prefix = v.Text(8), "0o"
	case 3:
		body, prefix = v.Text(8), "0"
	default:
		body = v.Text(10)
	}
	if r.Intn(3) == 0 {
		body = strings.Repeat("0", r.Intn(200)) + body
	}
	if r.Intn(4) == 0 && len(body) > 1 {
		var sb strings.Builder
		for i, c := range body {
			if i > 0 && r.Intn(3) == 0 {
				sb.WriteByte('_')
			}
			sb.WriteRune(c)
		}
		body = sb.String()
	}
	sign := []string{"", "", "-", "+"}[r.Intn(4)]
	s := sign + prefix + body
	if r.Intn(20) == 0 && len(s) > 2 {
		i := r.Intn(len(s))
		s = s[:i] + string("_xz9"[r.Intn(4)]) + s[i:]
	}
	return s
}

func TestQOMIntUnmarshalEquivalence(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for it := 0; it < 300000; it++ {
		s := randNumText(r)
		want, ok := oldIntAccepts([]byte(s))
		var got Int
		err := got.Unmarshal([]byte(s))
		if ok != (err == nil) {
			t.Fatalf("%q: old ok=%v new err=%v", s, ok, err)
		}
		if ok && want.Cmp(got.BigInt()) != 0 {
			t.Fatalf("%q: value mismatch", s)
		}
		// Uint
		var u Uint
		uerr := u.Unmarshal([]byte(s))
		z := new(big.Int)
		uok := z.UnmarshalText([]byte(s)) == nil && UintOverflow(z) == nil
		if uok != (uerr == nil) {
			t.Fatalf("uint %q: old ok=%v new err=%v", s, uok, uerr)
		}
		// LegacyDec
		var d LegacyDec
		derr := d.Unmarshal([]byte(s))
		dz := LegacyDec{new(big.Int)}
		dok := dz.i.UnmarshalText([]byte(s)) == nil && dz.IsInValidRange()
		if dok != (derr == nil) {
			t.Fatalf("dec %q: old ok=%v new err=%v", s, dok, derr)
		}
		// JSON path
		var j Int
		jerr := j.UnmarshalJSON([]byte("\"" + s + "\""))
		if ok != (jerr == nil) {
			t.Fatalf("json %q: old ok=%v new err=%v", s, ok, jerr)
		}
	}
}

func TestQOMIntUnmarshalHugeDigits(t *testing.T) {
	huge := []byte("1" + strings.Repeat("7", 1_040_000))
	start := time.Now()
	var i Int
	if err := i.Unmarshal(huge); err == nil {
		t.Fatal("expected overflow")
	}
	el := time.Since(start)
	t.Logf("1,040,001-digit amount rejected in %v", el)
	if el > 50*time.Millisecond {
		t.Fatalf("too slow: %v", el)
	}
	zeros := []byte(strings.Repeat("0", 1_000_000) + "5")
	if err := i.Unmarshal(zeros); err != nil || i.Int64() != 5 {
		t.Fatalf("leading zeros must still parse: %v", err)
	}
}
