package pqauth

import (
	"github.com/ethereum/go-ethereum/accounts/abi"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// IsRegistered reports whether account has a registered ML-DSA-87 public key.
func (p Precompile) IsRegistered(ctx sdk.Context, method *abi.Method, args []interface{}) ([]byte, error) {
	account, err := addressArg(args, 0, "account")
	if err != nil {
		return nil, err
	}
	return method.Outputs.Pack(p.pqauthKeeper.HasMLDSAPubKey(ctx, bech32Acc(account)))
}

// Pubkey returns the registered ML-DSA-87 public key, or empty bytes if the
// account is not registered.
func (p Precompile) Pubkey(ctx sdk.Context, method *abi.Method, args []interface{}) ([]byte, error) {
	account, err := addressArg(args, 0, "account")
	if err != nil {
		return nil, err
	}
	pub, found := p.pqauthKeeper.GetMLDSAPubKey(ctx, bech32Acc(account))
	if !found {
		pub = []byte{}
	}
	return method.Outputs.Pack(pub)
}

// WindowOpenUntil returns the stored EVM window expiry height, or 0 if none.
func (p Precompile) WindowOpenUntil(ctx sdk.Context, method *abi.Method, args []interface{}) ([]byte, error) {
	account, err := addressArg(args, 0, "account")
	if err != nil {
		return nil, err
	}
	acc := bech32Acc(account)
	expiry, found := p.pqauthKeeper.GetEVMWindowExpiry(ctx, acc)
	if !found || expiry < 0 {
		return method.Outputs.Pack(uint64(0))
	}
	// A capped window whose transaction count is used up keeps
	// its future expiry (so the last tx stays metered), but it is closed.
	// Report the current height, as before the fix (closed: no further tx
	// can land), so wallets and dapps do not show it as open.
	if p.pqauthKeeper.IsEVMWindowInFlight(ctx, acc) && ctx.BlockHeight() > 0 {
		return method.Outputs.Pack(uint64(ctx.BlockHeight()))
	}
	return method.Outputs.Pack(uint64(expiry))
}

// Params returns the pqauth module parameters.
func (p Precompile) Params(ctx sdk.Context, method *abi.Method, args []interface{}) ([]byte, error) {
	params := p.pqauthKeeper.GetParams(ctx)
	return method.Outputs.Pack(uint64(params.WindowDuration()), params.RestrictCosmosPrecompiles)
}
