package types

import (
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// ethereumTxContextKey stores the signed Ethereum transaction on the SDK
// context so stateful precompiles can recover the secp256k1 public key and
// read the signed nonce. The value is set in ApplyTransaction and is not
// user-supplied.
type ethereumTxContextKey struct{}

// ContextWithEthereumTx returns a context that carries the signed Ethereum
// transaction being applied. A nil transaction is ignored.
func ContextWithEthereumTx(ctx sdk.Context, tx *ethtypes.Transaction) sdk.Context {
	if tx == nil {
		return ctx
	}
	return ctx.WithValue(ethereumTxContextKey{}, tx)
}

// EthereumTxFromContext returns the signed Ethereum transaction attached to
// ctx, if any. It is absent during eth_call / estimateGas that do not go
// through ApplyTransaction with a signed transaction.
func EthereumTxFromContext(ctx sdk.Context) (*ethtypes.Transaction, bool) {
	tx, ok := ctx.Value(ethereumTxContextKey{}).(*ethtypes.Transaction)
	return tx, ok && tx != nil
}

type evmOriginContextKey struct{}

// ContextWithEVMOrigin returns a context that carries the EVM transaction
// origin (tx.origin) for a stateful precompile call. The ERC-20 precompiles
// set it so the pqauth window rules can tell the transaction's own sender
// from a third party.
func ContextWithEVMOrigin(ctx sdk.Context, origin common.Address) sdk.Context {
	return ctx.WithValue(evmOriginContextKey{}, origin)
}

// EVMOriginFromContext returns the origin attached by ContextWithEVMOrigin.
func EVMOriginFromContext(ctx sdk.Context) (common.Address, bool) {
	o, ok := ctx.Value(evmOriginContextKey{}).(common.Address)
	return o, ok
}
