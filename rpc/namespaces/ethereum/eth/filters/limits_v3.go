package filters

import (
	"errors"

	"github.com/ethereum/go-ethereum/common"
)

// MaxFilterAddresses caps the address list of a log filter, matching upstream
// geth (eth/filters maxAddresses). QOM hardening v3, node-local: this keeps
// filter cost bounded (QOM-SEC-99fb).
const MaxFilterAddresses = 1000

var errExceedMaxAddresses = errors.New("exceed max addresses")

// CheckFilterAddresses rejects an over-long address list and removes
// duplicates, keeping first-seen order. Matching is "any of", so removing
// duplicates never changes the result.
func CheckFilterAddresses(addrs []common.Address) ([]common.Address, error) {
	if len(addrs) > MaxFilterAddresses {
		return nil, errExceedMaxAddresses
	}
	if len(addrs) < 2 {
		return addrs, nil
	}
	seen := make(map[common.Address]struct{}, len(addrs))
	out := make([]common.Address, 0, len(addrs))
	for _, a := range addrs {
		if _, ok := seen[a]; ok {
			continue
		}
		seen[a] = struct{}{}
		out = append(out, a)
	}
	return out, nil
}
