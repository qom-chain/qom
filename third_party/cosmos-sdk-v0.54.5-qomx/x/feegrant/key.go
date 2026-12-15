package feegrant

import (
	"cosmossdk.io/collections"
)

const (
	// ModuleName is the module name constant used in many places
	ModuleName = "feegrant"

	// StoreKey is the store key string for supply
	StoreKey = ModuleName

	// RouterKey is the message route for supply
	RouterKey = ModuleName

	// QuerierRoute is the querier route for supply
	QuerierRoute = ModuleName
)

var (
	// FeeAllowanceKeyPrefix is the set of the kvstore for fee allowance data
	// - 0x00<allowance_key_bytes>: allowance
	FeeAllowanceKeyPrefix = collections.NewPrefix(0)

	// FeeAllowanceQueueKeyPrefix is the set of the kvstore for fee allowance keys data
	// - 0x01<allowance_prefix_queue_key_bytes>: <bool value>
	FeeAllowanceQueueKeyPrefix = collections.NewPrefix(1)

	// FeeAllowanceByGranterKeyPrefix is the QOM granter -> grantee index of
	// fee allowances (written only once the index is active, see keeper).
	//
	// QOM-reserved prefix 0xFF "qom/granter" (review R2), not the next
	// upstream integer (2): upstream modules take small sequential integer
	// prefixes, so a future cosmos-sdk feegrant prefix 2, 3, ... can never
	// equal or overlap this one. Only an upstream prefix of exactly 0xFF could
	// overlap, and the collections schema check in NewKeeper (sb.Build) and
	// TestQOMGranterIndexPrefixReserved fail loudly if that ever happens.
	FeeAllowanceByGranterKeyPrefix = collections.NewPrefix(QOMGranterIndexPrefix)

	// QOMGranterIndexPrefix is the raw store prefix of the granter index.
	QOMGranterIndexPrefix = []byte("\xffqom/granter")
)
