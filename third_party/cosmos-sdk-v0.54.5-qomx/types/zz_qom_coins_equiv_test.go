package types

import (
	"fmt"
	"math/rand"
	"testing"
	"time"

	"cosmossdk.io/math"
)

// Upstream (pre-QOM) implementations, kept verbatim for equivalence checks.
func oldCoinsSafeAdd(coins, coinsB Coins) (coalesced Coins) {
	if !coins.isSorted() {
		panic("Coins (self) must be sorted")
	}
	if !coinsB.isSorted() {
		panic("Wrong argument: coins must be sorted")
	}
	uniqCoins := make(map[string]Coins, len(coins)+len(coinsB))
	for _, cL := range []Coins{coins, coinsB} {
		for _, c := range cL {
			uniqCoins[c.Denom] = append(uniqCoins[c.Denom], c)
		}
	}
	for denom, cL := range uniqCoins {
		comboCoin := Coin{Denom: denom, Amount: math.NewInt(0)}
		for _, c := range cL {
			comboCoin = comboCoin.Add(c)
		}
		if !comboCoin.IsZero() {
			coalesced = append(coalesced, comboCoin)
		}
	}
	if coalesced == nil {
		return Coins{}
	}
	return coalesced.Sort()
}

func oldQuoDecTruncate(coins DecCoins, d math.LegacyDec) DecCoins {
	var res DecCoins
	for _, coin := range coins {
		q := DecCoin{Denom: coin.Denom, Amount: coin.Amount.QuoTruncate(d)}
		if !q.IsZero() {
			res = res.Add(q)
		}
	}
	return res
}

func oldTruncateDecimal(coins DecCoins) (t Coins, c DecCoins) {
	for _, coin := range coins {
		tr, ch := coin.TruncateDecimal()
		if !tr.IsZero() {
			t = Coins(oldCoinsSafeAdd(t, Coins{tr}))
		}
		if !ch.IsZero() {
			c = c.Add(ch)
		}
	}
	return t, c
}

func oldDecString(coins DecCoins) string {
	if len(coins) == 0 {
		return ""
	}
	out := ""
	for _, coin := range coins {
		out += fmt.Sprintf("%v,", coin.String())
	}
	return out[:len(out)-1]
}

func randSortedCoins(r *rand.Rand, n int, allowNeg bool) Coins {
	out := Coins{}
	d := 0
	for i := 0; i < n; i++ {
		if r.Intn(3) != 0 {
			d += 1 + r.Intn(3)
		}
		amt := int64(r.Intn(5))
		if allowNeg && r.Intn(4) == 0 {
			amt = -amt
		}
		out = append(out, Coin{Denom: fmt.Sprintf("d%04d", d), Amount: math.NewInt(amt)})
	}
	return out
}

func TestQOMCoinsSafeAddEquivalence(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for it := 0; it < 200000; it++ {
		a := randSortedCoins(r, r.Intn(8), true)
		b := randSortedCoins(r, r.Intn(8), true)
		want := oldCoinsSafeAdd(a, b)
		got := a.safeAdd(b)
		if want.String() != got.String() || len(want) != len(got) || (want == nil) != (got == nil) {
			t.Fatalf("mismatch a=%v b=%v want=%v got=%v", a, b, want, got)
		}
	}
	// panics preserved
	unsorted := Coins{{"b", math.NewInt(1)}, {"a", math.NewInt(1)}}
	for _, f := range []func(){func() { unsorted.safeAdd(Coins{}) }, func() { Coins{}.safeAdd(unsorted) }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			f()
		}()
	}
}

func randDecCoins(r *rand.Rand, n int) DecCoins {
	out := DecCoins{}
	d := 0
	for i := 0; i < n; i++ {
		d += 1 + r.Intn(3)
		amt := math.LegacyNewDecWithPrec(int64(r.Intn(100000)), int64(r.Intn(6)))
		out = append(out, DecCoin{Denom: fmt.Sprintf("d%04d", d), Amount: amt})
	}
	return out
}

func TestQOMDecCoinsEquivalence(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	for it := 0; it < 50000; it++ {
		c := randDecCoins(r, r.Intn(10))
		d := math.LegacyNewDecWithPrec(int64(1+r.Intn(1000)), int64(r.Intn(4)))
		if a, b := oldQuoDecTruncate(c, d), c.QuoDecTruncate(d); a.String() != b.String() || len(a) != len(b) || (a == nil) != (b == nil) {
			t.Fatalf("QuoDecTruncate mismatch %v %v", a, b)
		}
		t1, c1 := oldTruncateDecimal(c)
		t2, c2 := c.TruncateDecimal()
		if t1.String() != t2.String() || c1.String() != c2.String() || (t1 == nil) != (t2 == nil) || (c1 == nil) != (c2 == nil) {
			t.Fatalf("TruncateDecimal mismatch %v/%v %v/%v", t1, t2, c1, c2)
		}
		if oldDecString(c) != c.String() {
			t.Fatalf("String mismatch")
		}
	}
}

// Timing of large inputs (not a pass/fail benchmark).
func TestQOMCoinsQuadraticShapes(t *testing.T) {
	n := 16000
	start := time.Now()
	total := Coins{}
	for i := 0; i < n; i++ {
		total = total.Add(NewInt64Coin(fmt.Sprintf("denom%06d", i), 1))
	}
	t.Logf("vesting-style accumulation, %d distinct denoms: %v (len %d)", n, time.Since(start), len(total))

	dc := DecCoins{}
	for i := 0; i < 4000; i++ {
		dc = append(dc, NewDecCoinFromDec(fmt.Sprintf("denom%06d", i), math.LegacyNewDecWithPrec(15, 1)))
	}
	start = time.Now()
	_ = dc.QuoDecTruncate(math.LegacyNewDec(3))
	t.Logf("QuoDecTruncate, 4000 denoms: %v", time.Since(start))
	start = time.Now()
	tr, ch := dc.TruncateDecimal()
	t.Logf("TruncateDecimal, 4000 denoms: %v (%d, %d)", time.Since(start), len(tr), len(ch))
	start = time.Now()
	_ = dc.String()
	t.Logf("DecCoins.String, 4000 denoms: %v", time.Since(start))
}

func TestQOMCoinsAccumulatorEquivalence(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for it := 0; it < 50000; it++ {
		var start Coins
		if r.Intn(2) == 0 {
			start = randSortedCoins(r, r.Intn(5), true)
		}
		n := r.Intn(6)
		want := start
		acc := NewCoinsAccumulator(start)
		for k := 0; k < n; k++ {
			set := randSortedCoins(r, r.Intn(5), true)
			want = want.Add(set...)
			acc.Add(set...)
		}
		got := acc.Result()
		if want.String() != got.String() || len(want) != len(got) || (want == nil) != (got == nil) {
			t.Fatalf("mismatch start=%v want=%v got=%v", start, want, got)
		}
	}
	start := time.Now()
	acc := NewCoinsAccumulator(nil)
	for i := 0; i < 16000; i++ {
		acc.Add(NewInt64Coin(fmt.Sprintf("denom%06d", i), 1))
	}
	t.Logf("accumulator, 16000 distinct denoms: %v (len %d)", time.Since(start), len(acc.Result()))
}
