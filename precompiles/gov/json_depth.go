package gov

import "fmt"

// MaxProposalJSONDepth bounds the nesting of the submitProposal JSON blob from
// the hardening v3 activation height. The SDK refuses Any nesting deeper than
// 10 only after decoding, so the nesting is checked first with a single
// linear scan that keeps decoding cost proportional to the gas charged.
// Ten levels of MsgExec nesting need about 30 JSON levels.
const MaxProposalJSONDepth = 64

// checkJSONDepth scans b once and fails if object/array nesting exceeds max.
// Brackets inside JSON strings (including escaped quotes) are ignored. It does
// not validate the JSON; the decoder still does that.
func checkJSONDepth(b []byte, max int) error {
	depth := 0
	inString := false
	escaped := false
	for _, c := range b {
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
			if depth > max {
				return fmt.Errorf("proposal JSON nesting exceeds %d levels", max)
			}
		case '}', ']':
			depth--
		}
	}
	return nil
}
