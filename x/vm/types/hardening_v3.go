package types

// MaxSetCodeAuthorizations is the largest EIP-7702 authorization list QOM
// nodes accept: in the tx pool and the JSON-RPC pre-check (node-local policy,
// always), and in the ante handler (CheckTx always; DeliverTx from the
// hardening v3 activation height). Each authority costs an ecrecover in pool
// admission and again in the ante handler, and a transaction rejected there
// pays nothing for the work.
const MaxSetCodeAuthorizations = 16
