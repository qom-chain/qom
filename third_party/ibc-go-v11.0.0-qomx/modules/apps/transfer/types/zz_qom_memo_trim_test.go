package types

import (
	"math/rand"
	"slices"
	"strings"
	"testing"

	errorsmod "cosmossdk.io/errors"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// v11.0.0 validateMemo, kept verbatim for the differential test.
func validateMemoV1100(ctx sdk.Context, memo string, allowedMemos []string) error {
	if len(allowedMemos) == 0 {
		if len(strings.TrimSpace(memo)) != 0 {
			return errorsmod.Wrapf(ErrInvalidAuthorization, "memo must be empty because allowed packet data in allocation is empty")
		}
		return nil
	}
	if len(allowedMemos) == 1 && allowedMemos[0] == AllowAllPacketDataKeys {
		return nil
	}
	gasCostPerIteration := ctx.KVGasConfig().IterNextCostFlat
	isMemoAllowed := slices.ContainsFunc(allowedMemos, func(allowedMemo string) bool {
		ctx.GasMeter().ConsumeGas(gasCostPerIteration, "transfer authorization")
		return strings.TrimSpace(memo) == strings.TrimSpace(allowedMemo)
	})
	if !isMemoAllowed {
		return errorsmod.Wrapf(ErrInvalidAuthorization, "not allowed memo: %s", memo)
	}
	return nil
}

type memoRun struct {
	err      string
	gas      uint64
	panicked string
}

func runMemo(f func(sdk.Context, string, []string) error, limit uint64, memo string, list []string) (out memoRun) {
	var gm storetypes.GasMeter
	if limit == 0 {
		gm = storetypes.NewInfiniteGasMeter()
	} else {
		gm = storetypes.NewGasMeter(limit)
	}
	ctx := sdk.Context{}.WithGasMeter(gm).WithKVGasConfig(storetypes.KVGasConfig())
	defer func() {
		out.gas = gm.GasConsumed()
		if r := recover(); r != nil {
			if oog, ok := r.(storetypes.ErrorOutOfGas); ok {
				out.panicked = "oog:" + oog.Descriptor
			} else {
				panic(r)
			}
		}
	}()
	if err := f(ctx, memo, list); err != nil {
		out.err = err.Error()
	}
	return out
}

var wsPieces = []string{"", " ", "\t", "\n", "\r", "\v", "\f", "\u00a0", "\u0085", "\u1680", "\u2000", "\u200a", "\u2028", "\u2029", "\u202f", "\u205f", "\u3000", "\ufeff", "\u200b"}
var corePieces = []string{"", "a", "y", "x", "*", "{\"wasm\":{}}", "memo", "\u00e9", "\xff", "a b", " * "}

func randStr(r *rand.Rand) string {
	var b strings.Builder
	for i := r.Intn(3); i > 0; i-- {
		b.WriteString(wsPieces[r.Intn(len(wsPieces))])
	}
	b.WriteString(corePieces[r.Intn(len(corePieces))])
	if r.Intn(4) == 0 {
		b.WriteString(corePieces[r.Intn(len(corePieces))])
	}
	for i := r.Intn(3); i > 0; i-- {
		b.WriteString(wsPieces[r.Intn(len(wsPieces))])
	}
	return b.String()
}

func TestQOMValidateMemoDifferential(t *testing.T) {
	r := rand.New(rand.NewSource(45))
	check := func(memo string, list []string, limit uint64) {
		a := runMemo(validateMemoV1100, limit, memo, list)
		b := runMemo(validateMemo, limit, memo, list)
		if a != b {
			t.Fatalf("mismatch memo=%q list=%q limit=%d\nold=%+v\nnew=%+v", memo, list, limit, a, b)
		}
	}
	// edge cases
	big := strings.Repeat("\u3000", 2000) + "x"
	edges := []struct {
		memo string
		list []string
	}{
		{"", nil}, {" ", nil}, {"\u3000", nil}, {"a", nil},
		{"", []string{}}, {"", []string{""}}, {" ", []string{""}}, {"", []string{" "}},
		{"*", []string{"*"}}, {"anything", []string{"*"}}, {"anything", []string{"*", "*"}}, {" * ", []string{"*", "x"}},
		{"x", []string{"x", "y", "z"}}, {"z", []string{"x", "y", "z"}}, {"q", []string{"x", "y", "z"}},
		{big, []string{"x", "y"}}, {big, []string{"y", "x"}}, {big, []string{"y", "y", "y"}},
		{"\u3000x\u3000", []string{"x"}}, {"x", []string{"\u3000x\u3000"}}, {"\u200bx", []string{"x"}},
		{"\xffx", []string{"\xffx "}}, {"a b", []string{"a  b"}},
	}
	for _, e := range edges {
		for _, lim := range []uint64{0, 1, 29, 30, 31, 59, 60, 61, 89, 90, 1000} {
			check(e.memo, e.list, lim)
		}
	}
	// random cases, including first-entry and last-entry matches
	for i := 0; i < 200000; i++ {
		n := r.Intn(12)
		list := make([]string, n)
		for j := range list {
			list[j] = randStr(r)
		}
		memo := randStr(r)
		switch {
		case n > 0 && i%5 == 0:
			memo = " " + strings.TrimSpace(list[0]) + "\u3000"
		case n > 0 && i%5 == 1:
			memo = "\t" + list[n-1]
		}
		lim := uint64(0)
		if i%3 == 0 {
			lim = uint64(r.Intn(400))
		}
		check(memo, list, lim)
	}
}
