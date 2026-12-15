package cosmos

import (
	"context"
	"testing"
	"time"

	"github.com/cosmos/cosmos-sdk/codec"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	anteinterfaces "github.com/cosmos/evm/ante/interfaces"
	"github.com/cosmos/evm/encoding"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

// kvAccountKeeper reads and writes accounts through ctx.KVStore, so every
// read and write is charged by the gas KV store exactly as the real keeper's
// store access is (flat + per-byte cost). It stands in for the x/auth keeper
// to measure what the cache changes in DeliverTx gas.
type kvAccountKeeper struct {
	anteinterfaces.AccountKeeper
	key storetypes.StoreKey
	cdc codec.Codec
}

func (k kvAccountKeeper) GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI {
	bz := sdk.UnwrapSDKContext(ctx).KVStore(k.key).Get(append([]byte{0x01}, addr...))
	if bz == nil {
		return nil
	}
	var acc authtypes.BaseAccount
	k.cdc.MustUnmarshal(bz, &acc)
	return &acc
}

func (k kvAccountKeeper) SetAccount(ctx context.Context, acc sdk.AccountI) {
	ba := acc.(*authtypes.BaseAccount)
	sdk.UnwrapSDKContext(ctx).KVStore(k.key).Set(append([]byte{0x01}, acc.GetAddress()...), k.cdc.MustMarshal(ba))
}

func gasCtx(base sdk.Context, h int64, check bool) sdk.Context {
	return base.WithBlockHeight(h).WithIsCheckTx(check).WithGasMeter(storetypes.NewGasMeter(1 << 40))
}

// anteAccountPattern is the account access pattern of the Cosmos ante chain
// for one signer: DeductFee and SetPubKey read, SetPubKey writes, then
// SigGasConsume, SigVerification and IncrementSequence read again.
func anteAccountPattern(ctx sdk.Context, ak anteinterfaces.AccountKeeper, addr sdk.AccAddress) {
	ak.GetAccount(ctx, addr)
	a := ak.GetAccount(ctx, addr)
	_ = a.SetSequence(a.GetSequence() + 1)
	ak.SetAccount(ctx, a)
	ak.GetAccount(ctx, addr)
	ak.GetAccount(ctx, addr)
	ak.GetAccount(ctx, addr)
}

// R1 gas boundary for 53: the same tx at H3-1 and H3 in DeliverTx. Below H3
// the gas equals the uncached (v1.1.0) access pattern to the unit; from H3 it
// is exactly that minus the four repeat reads the cache serves.
func TestQOMAccountCacheGasBoundary(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	cdc := encoding.MakeConfig(9001).Codec
	key := storetypes.NewKVStoreKey("acc")
	base := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("t"))
	addr := sdk.AccAddress("signer______________")
	plain := kvAccountKeeper{key: key, cdc: cdc}

	measure := func(h int64, check bool, cached bool) uint64 {
		cms := base.MultiStore().CacheMultiStore() // same starting state each run
		ctx := gasCtx(base.WithMultiStore(cms), h, check)
		acc := authtypes.NewBaseAccountWithAddress(addr)
		acc.Sequence = 41
		plain.SetAccount(ctx.WithGasMeter(storetypes.NewInfiniteGasMeter()), acc)
		start := ctx.GasMeter().GasConsumed()
		if !cached {
			anteAccountPattern(ctx, plain, addr)
			return ctx.GasMeter().GasConsumed() - start
		}
		ak := NewCachedAccountKeeper(plain)
		_, err := NewAccountCacheDecorator().AnteHandle(ctx, fakeProtoTx{}, false, func(c sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
			anteAccountPattern(c, ak, addr)
			return c, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return ctx.GasMeter().GasConsumed() - start
	}
	// cost of one read before and after the sequence write (value length may change)
	readGas := func(seq uint64) uint64 {
		cms := base.MultiStore().CacheMultiStore()
		ctx := gasCtx(base.WithMultiStore(cms), 1, false)
		acc := authtypes.NewBaseAccountWithAddress(addr)
		acc.Sequence = seq
		plain.SetAccount(ctx.WithGasMeter(storetypes.NewInfiniteGasMeter()), acc)
		s := ctx.GasMeter().GasConsumed()
		plain.GetAccount(ctx, addr)
		return ctx.GasMeter().GasConsumed() - s
	}
	v110 := measure(capH3-1, false, false)
	below := measure(capH3-1, false, true)
	at := measure(capH3, false, true)
	after := measure(capH3+1, false, true)
	checkBelow := measure(capH3-1, true, true)
	saved := readGas(41) + 3*readGas(42)
	t.Logf("53 DeliverTx gas: v1.1.0 pattern %d, H3-1 %d, H3 %d (saved %d), H3+1 %d; CheckTx H3-1 %d", v110, below, at, saved, after, checkBelow)
	if below != v110 {
		t.Fatalf("H3-1 DeliverTx gas %d != v1.1.0 gas %d", below, v110)
	}
	if at != v110-saved || after != at {
		t.Fatalf("H3 gas %d (H3+1 %d), want %d", at, after, v110-saved)
	}
	if checkBelow != at {
		t.Fatalf("CheckTx below H3 gas %d, want the cached %d (lenient: CheckTx <= DeliverTx)", checkBelow, at)
	}
}

// kvAuthz serves one StakeAuthorization from the KV store with gas.
type kvAuthz struct {
	key storetypes.StoreKey
	cdc codec.Codec
}

func (k kvAuthz) GetAuthorization(ctx context.Context, grantee, granter sdk.AccAddress, msgType string) (authz.Authorization, *time.Time) {
	bz := sdk.UnwrapSDKContext(ctx).KVStore(k.key).Get(append(append(append([]byte{0x02}, granter...), grantee...), msgType...))
	if bz == nil {
		return nil, nil
	}
	var sa stakingtypes.StakeAuthorization
	k.cdc.MustUnmarshal(bz, &sa)
	return &sa, nil
}

// R1 gas boundary for 51: 30 delegations through MsgExec from a registered
// granter. Below H3 DeliverTx reads the grant 30 times (v1.1.0), from H3 once.
func TestQOMAuthzCacheGasBoundary(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	cdc := encoding.MakeConfig(9001).Codec
	key := storetypes.NewKVStoreKey("authz")
	base := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("t"))
	sa := &stakingtypes.StakeAuthorization{AuthorizationType: stakingtypes.AuthorizationType_AUTHORIZATION_TYPE_DELEGATE,
		Validators: &stakingtypes.StakeAuthorization_AllowList{AllowList: &stakingtypes.StakeAuthorization_Validators{Address: valAddrs(200)}}}
	msgType := sdk.MsgTypeURL(&stakingtypes.MsgDelegate{})
	base.KVStore(key).Set(append(append(append([]byte{0x02}, tGranter...), tGrantee...), msgType...), cdc.MustMarshal(sa))
	ka := kvAuthz{key: key, cdc: cdc}
	run := func(h int64, check, sim bool) uint64 {
		ctx := gasCtx(base.WithMultiStore(base.MultiStore().CacheMultiStore()), h, check)
		d := NewMLDSASigDecorator(nil, registeredPQ{who: tGranter}, nil, ka, cdc)
		if err := d.rejectAuthzBypass(ctx, fakeProtoTx{msgs: []sdk.Msg{delegateExec(30)}}, sim); err != nil {
			t.Fatal(err)
		}
		return ctx.GasMeter().GasConsumed()
	}
	one := func() uint64 {
		ctx := gasCtx(base, 1, false)
		ka.GetAuthorization(ctx, tGrantee, tGranter, msgType)
		return ctx.GasMeter().GasConsumed()
	}()
	below, at, sim, check := run(capH3-1, false, false), run(capH3, false, false), run(capH3-1, false, true), run(capH3-1, true, false)
	t.Logf("51 DeliverTx gas: H3-1 %d (30 reads x %d), H3 %d; simulate H3-1 %d; CheckTx H3-1 %d", below, one, at, sim, check)
	if below != 30*one || sim != below {
		t.Fatalf("below H3: gas %d / simulate %d, want v1.1.0 %d", below, sim, 30*one)
	}
	if at != one || check != one {
		t.Fatalf("H3 gas %d / CheckTx %d, want one read %d", at, check, one)
	}
}
