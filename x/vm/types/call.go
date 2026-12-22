package types

type CallType int

const (
	// RPC call type is used on requests to eth_estimateGas rpc API endpoint
	RPC CallType = iota + 1
	// Internal call type is used in case of smart contract methods calls
	Internal
)

// MaxPrecompileCalls is the maximum number of precompile
// calls within a transaction. We want to limit this because
// for each precompile tx we're creating a cached context
const MaxPrecompileCalls uint8 = 20

// MaxLogsPerTx and MaxLogDataBytesPerTx bound retained EVM logs from H4
// (GHSA-7cxm-ggr3-5j9j). The values match cosmos/evm v0.7.5. They sit far
// above the logs emitted by QomSwap, DCA, limit-order, Treasury Sentinel,
// Session Key, and Quantum Lockbox transactions, and they bound retention
// under the live 100,000,000 block gas limit.
const (
	MaxLogsPerTx         = 65_536
	MaxLogDataBytesPerTx = 4 * 1024 * 1024
)
