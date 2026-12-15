package math

// QOM hardening (QOM-SEC-01b0): big.Int.UnmarshalText parses the whole digit
// string before the 256-bit overflow check, at a cost that grows faster
// than linearly with the digit count, so values that cannot fit go first.
// textExceedsBits is a linear pre-check that
// reports true only when the text certainly encodes a value wider than
// maxBits, so it never rejects a value the full parse would accept (leading
// zeros, signs, base prefixes and underscores are all handled as
// big.Int.SetString(s, 0) handles them). Rejected inputs were already
// rejected by the overflow check; only the error text and the cost differ.
func textExceedsBits(data []byte, maxBits int) bool {
	s := data
	if len(s) > 0 && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	bitsPerDigit := 3 // base 10 (3.32 bits) and base 8: use the lower bound 3
	if len(s) >= 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			bitsPerDigit, s = 4, s[2:]
		case 'b', 'B':
			bitsPerDigit, s = 1, s[2:]
		case 'o', 'O':
			bitsPerDigit, s = 3, s[2:]
		}
	}
	// A value with n significant digits is at least base^(n-1) >= 2^((n-1)*bitsPerDigit).
	limit := maxBits/bitsPerDigit + 2
	significant := 0
	for _, c := range s {
		if c == '_' {
			continue
		}
		if significant == 0 && c == '0' {
			continue
		}
		significant++
		if significant > limit {
			return true
		}
	}
	return false
}

// maxLegacyDecBits bounds the scaled integer of a LegacyDec well above its
// valid range (IsInValidRange allows about 315 bits).
const maxLegacyDecBits = 320
