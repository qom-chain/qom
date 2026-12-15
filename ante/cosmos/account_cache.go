package cosmos

import (
	"context"

	anteinterfaces "github.com/cosmos/evm/ante/interfaces"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// QOM-SEC-53: the Cosmos ante chain reads the signer / fee payer account
// once per decorator (DeductFee, SetPubKey, SigGasConsume, SigVerification,
// EIP712, ML-DSA, IncrementSequence). A per-tx cache serves the repeat
// reads, so each account record is read and decoded once per tx.
// The cache never changes the result of a read.
//
// AccountCacheDecorator installs a per-tx cache in the context and
// CachedAccountKeeper serves repeat GetAccount calls from it. Skipping the
// repeat store reads lowers the gas ante consumes, and DeliverTx gas is
// consensus-relevant, so the cache is only installed:
//   - at and after the hardening v3 height (all modes), or
//   - in CheckTx / ReCheckTx (not simulate) at any height; CheckTx then only
//     consumes less gas than DeliverTx, so it never rejects a tx that
//     DeliverTx would accept.
// Below H3, DeliverTx and simulate never see the cache, so their gas is
// byte-for-byte what v1.1.0 consumes.

type accountCacheKey struct{}

type accountCache struct {
	accounts map[string]sdk.AccountI
}

// AccountCacheDecorator must run before any decorator that reads accounts
// through CachedAccountKeeper.
type AccountCacheDecorator struct{}

func NewAccountCacheDecorator() AccountCacheDecorator { return AccountCacheDecorator{} }

func accountCacheEnabled(ctx sdk.Context, simulate bool) bool {
	return pqauthtypes.HardeningV3Active(ctx.BlockHeight()) ||
		((ctx.IsCheckTx() || ctx.IsReCheckTx()) && !simulate)
}

func (AccountCacheDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if accountCacheEnabled(ctx, simulate) {
		ctx = ctx.WithValue(accountCacheKey{}, &accountCache{accounts: make(map[string]sdk.AccountI)})
	}
	return next(ctx, tx, simulate)
}

// CachedAccountKeeper wraps the ante account keeper. Without a cache in the
// context it is a pure pass-through.
type CachedAccountKeeper struct {
	anteinterfaces.AccountKeeper
}

func NewCachedAccountKeeper(ak anteinterfaces.AccountKeeper) CachedAccountKeeper {
	return CachedAccountKeeper{AccountKeeper: ak}
}

func cacheFrom(ctx context.Context) *accountCache {
	c, _ := sdk.UnwrapSDKContext(ctx).Value(accountCacheKey{}).(*accountCache)
	return c
}

func (k CachedAccountKeeper) GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI {
	c := cacheFrom(ctx)
	if c == nil {
		return k.AccountKeeper.GetAccount(ctx, addr)
	}
	if acc, ok := c.accounts[string(addr)]; ok {
		return acc
	}
	acc := k.AccountKeeper.GetAccount(ctx, addr)
	if acc != nil {
		c.accounts[string(addr)] = acc
	}
	return acc
}

func (k CachedAccountKeeper) SetAccount(ctx context.Context, acc sdk.AccountI) {
	k.AccountKeeper.SetAccount(ctx, acc)
	if c := cacheFrom(ctx); c != nil && acc != nil {
		c.accounts[string(acc.GetAddress())] = acc
	}
}

func (k CachedAccountKeeper) RemoveAccount(ctx context.Context, acc sdk.AccountI) {
	k.AccountKeeper.RemoveAccount(ctx, acc)
	if c := cacheFrom(ctx); c != nil && acc != nil {
		delete(c.accounts, string(acc.GetAddress()))
	}
}
