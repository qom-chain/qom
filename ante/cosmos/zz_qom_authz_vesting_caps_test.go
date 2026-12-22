package cosmos

import (
	"context"
	"fmt"
	"testing"
	"time"

	sdkmath "cosmossdk.io/math"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	sdkvesting "github.com/cosmos/cosmos-sdk/x/auth/vesting/types"
	"github.com/cosmos/cosmos-sdk/x/authz"
	"github.com/cosmos/cosmos-sdk/x/feegrant"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	anteinterfaces "github.com/cosmos/evm/ante/interfaces"
	"github.com/cosmos/evm/encoding"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

const capH3 = 100

var (
	tGranter = sdk.AccAddress("granter_____________")
	tGrantee = sdk.AccAddress("grantee_____________")
)

func valAddrs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = sdk.ValAddress([]byte(fmt.Sprintf("val%017d", i))).String()
	}
	return out
}

func stakeGrant(t *testing.T, allow, deny []string) *authz.MsgGrant {
	t.Helper()
	sa := &stakingtypes.StakeAuthorization{AuthorizationType: stakingtypes.AuthorizationType_AUTHORIZATION_TYPE_DELEGATE}
	if allow != nil {
		sa.Validators = &stakingtypes.StakeAuthorization_AllowList{AllowList: &stakingtypes.StakeAuthorization_Validators{Address: allow}}
	} else {
		sa.Validators = &stakingtypes.StakeAuthorization_DenyList{DenyList: &stakingtypes.StakeAuthorization_Validators{Address: deny}}
	}
	g, err := authz.NewMsgGrant(tGranter, tGrantee, sa, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func allowanceGrant(t *testing.T, msgs []string) *feegrant.MsgGrantAllowance {
	t.Helper()
	am := &feegrant.AllowedMsgAllowance{AllowedMessages: msgs}
	inner, err := codectypes.NewAnyWithValue(&feegrant.BasicAllowance{})
	if err != nil {
		t.Fatal(err)
	}
	am.Allowance = inner
	any, err := codectypes.NewAnyWithValue(am)
	if err != nil {
		t.Fatal(err)
	}
	return &feegrant.MsgGrantAllowance{Granter: tGranter.String(), Grantee: tGrantee.String(), Allowance: any}
}

func vestingMsg(n int) *sdkvesting.MsgCreatePeriodicVestingAccount {
	ps := make([]sdkvesting.Period, n)
	for i := range ps {
		ps[i] = sdkvesting.Period{Length: 1, Amount: sdk.NewCoins(sdk.NewInt64Coin("aqomx", 1))}
	}
	return &sdkvesting.MsgCreatePeriodicVestingAccount{FromAddress: tGranter.String(), ToAddress: tGrantee.String(), StartTime: 1, VestingPeriods: ps}
}

func msgTypes(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("/qom.test.v1.Msg%d", i)
	}
	return out
}

// 51 (b) + 53 (b): one list policy (max MaxAuthzListEntries, valid, unique)
// for StakeAuthorization allow/deny lists, AllowedMsgAllowance
// allowed_messages and periodic vesting schedules; consensus rule from H3,
// nothing rejected below it in any mode.
func TestQOMSharedListCaps(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	d := NewTransferAuthzLimitDecorator()
	run := func(h int64, check bool, msgs ...sdk.Msg) error {
		_, err := d.AnteHandle(sdk.Context{}.WithBlockHeight(h).WithIsCheckTx(check), fakeProtoTx{msgs: msgs}, false, okNext)
		return err
	}
	vals := valAddrs(MaxAuthzListEntries + 1)
	bad := []sdk.Msg{
		stakeGrant(t, vals, nil),                                // 257
		stakeGrant(t, nil, vals),                                // deny 257
		stakeGrant(t, []string{"", ""}, nil),                    // empty / invalid
		stakeGrant(t, []string{"cosmosvaloper1nope"}, nil),      // invalid bech32
		stakeGrant(t, []string{vals[0], vals[1], vals[0]}, nil), // duplicate
		allowanceGrant(t, msgTypes(MaxAuthzListEntries+1)),
		allowanceGrant(t, []string{""}),
		allowanceGrant(t, []string{"/a", "/a"}),
		vestingMsg(MaxAuthzListEntries + 1),
	}
	execBad := authz.NewMsgExec(tGrantee, []sdk.Msg{stakeGrant(t, vals, nil)})
	bad = append(bad, &execBad)
	for i, m := range bad {
		if err := run(capH3-1, false, m); err != nil {
			t.Fatalf("case %d rejected below H3 in DeliverTx: %v", i, err)
		}
		if err := run(capH3-1, true, m); err != nil {
			t.Fatalf("case %d rejected below H3 in CheckTx: %v", i, err)
		}
		if run(capH3, false, m) == nil || run(capH3, true, m) == nil {
			t.Fatalf("case %d (%T) accepted at H3", i, m)
		}
	}
	good := []sdk.Msg{
		stakeGrant(t, vals[:MaxAuthzListEntries], nil),
		stakeGrant(t, nil, vals[:3]),
		allowanceGrant(t, msgTypes(MaxAuthzListEntries)),
		vestingMsg(MaxAuthzListEntries),
		vestingMsg(1),
	}
	for i, m := range good {
		if err := run(capH3, false, m); err != nil {
			t.Fatalf("good case %d rejected at H3: %v", i, err)
		}
	}
}

type countingAuthz struct {
	n    int
	auth authz.Authorization
}

func (c *countingAuthz) GetAuthorization(context.Context, sdk.AccAddress, sdk.AccAddress, string) (authz.Authorization, *time.Time) {
	c.n++
	return c.auth, nil
}

type registeredPQ struct{ who sdk.AccAddress }

func (p registeredPQ) GetMLDSAPubKey(_ sdk.Context, a sdk.AccAddress) ([]byte, bool) {
	return []byte{1}, a.Equals(p.who)
}
func (registeredPQ) IsEVMWindowOpen(sdk.Context, sdk.AccAddress) bool { return false }
func (registeredPQ) RestrictCosmosPrecompiles(sdk.Context) bool       { return false }
func (registeredPQ) GetAccountRotationEpoch(sdk.Context, sdk.AccAddress) uint64 {
	return 0
}

var _ anteinterfaces.PQAuthKeeper = registeredPQ{}

func delegateExec(n int) *authz.MsgExec {
	inners := make([]sdk.Msg, n)
	for i := range inners {
		inners[i] = &stakingtypes.MsgDelegate{DelegatorAddress: tGranter.String(), ValidatorAddress: sdk.ValAddress(tGranter).String(), Amount: sdk.NewCoin("aqomx", sdkmath.NewInt(int64(i+1)))}
	}
	e := authz.NewMsgExec(tGrantee, inners)
	return &e
}

// 51 (a): one grant read per (grantee, granter, msg type) per tx from H3 and
// in CheckTx/ReCheckTx; below H3, DeliverTx and simulate keep v1.1.0's read
// count exactly (each read is KV gas, so identical reads = identical gas).
// GenericAuthorization is still rejected when served from the cache.
func TestQOMAuthzLookupCache(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	cdc := encoding.MakeConfig(9001).Codec
	stake := &stakingtypes.StakeAuthorization{AuthorizationType: stakingtypes.AuthorizationType_AUTHORIZATION_TYPE_DELEGATE}
	cases := []struct {
		name  string
		ctx   sdk.Context
		sim   bool
		reads int
	}{
		{"deliver H3-1", sdk.Context{}.WithBlockHeight(capH3 - 1), false, 30},
		{"simulate H3-1", sdk.Context{}.WithBlockHeight(capH3 - 1), true, 30},
		{"simulate H3-1 (checktx flag)", sdk.Context{}.WithBlockHeight(capH3 - 1).WithIsCheckTx(true), true, 30},
		{"checktx H3-1", sdk.Context{}.WithBlockHeight(capH3 - 1).WithIsCheckTx(true), false, 1},
		{"recheck H3-1", sdk.Context{}.WithBlockHeight(capH3 - 1).WithIsReCheckTx(true), false, 1},
		{"deliver H3", sdk.Context{}.WithBlockHeight(capH3), false, 1},
		{"simulate H3", sdk.Context{}.WithBlockHeight(capH3), true, 1},
	}
	for _, c := range cases {
		ca := &countingAuthz{auth: stake}
		d := NewMLDSASigDecorator(nil, registeredPQ{who: tGranter}, nil, ca, cdc)
		if err := d.rejectAuthzBypass(c.ctx, fakeProtoTx{msgs: []sdk.Msg{delegateExec(30)}}, c.sim); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ca.n != c.reads {
			t.Fatalf("%s: %d grant reads, want %d", c.name, ca.n, c.reads)
		}
	}
	for _, ctx := range []sdk.Context{sdk.Context{}.WithBlockHeight(capH3 - 1), sdk.Context{}.WithBlockHeight(capH3).WithIsCheckTx(true)} {
		ca := &countingAuthz{auth: authz.NewGenericAuthorization(sdk.MsgTypeURL(&stakingtypes.MsgDelegate{}))}
		d := NewMLDSASigDecorator(nil, registeredPQ{who: tGranter}, nil, ca, cdc)
		if err := d.rejectAuthzBypass(ctx, fakeProtoTx{msgs: []sdk.Msg{delegateExec(5)}}, false); err == nil {
			t.Fatal("GenericAuthorization from a registered granter must stay rejected")
		}
	}
	// unregistered granter: no reads at all (control)
	ca := &countingAuthz{auth: stake}
	d := NewMLDSASigDecorator(nil, registeredPQ{who: tGrantee}, nil, ca, cdc)
	if err := d.rejectAuthzBypass(sdk.Context{}.WithBlockHeight(capH3), fakeProtoTx{msgs: []sdk.Msg{delegateExec(30)}}, false); err != nil || ca.n != 0 {
		t.Fatalf("unregistered granter: err=%v reads=%d", err, ca.n)
	}
}

type countingAK struct {
	anteinterfaces.AccountKeeper
	gets, sets int
	acc        sdk.AccountI
}

func (k *countingAK) GetAccount(context.Context, sdk.AccAddress) sdk.AccountI {
	k.gets++
	return k.acc
}
func (k *countingAK) SetAccount(_ context.Context, a sdk.AccountI) { k.sets++; k.acc = a }

// 53 (a): the per-tx account cache. Repeat GetAccount calls in one tx hit the
// store once from H3 and in CheckTx/ReCheckTx; below H3, DeliverTx and
// simulate read the store every time, exactly as v1.1.0 does (same reads,
// same gas). SetAccount writes through and refreshes the cache. A cache never
// outlives its tx (it lives in the tx's context).
func TestQOMAccountCache(t *testing.T) {
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(capH3)()
	addr := sdk.AccAddress("signer______________")
	cases := []struct {
		name  string
		ctx   sdk.Context
		sim   bool
		reads int
	}{
		{"deliver H3-1", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3 - 1), false, 5},
		{"simulate H3-1", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3 - 1), true, 5},
		{"checktx H3-1", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3 - 1).WithIsCheckTx(true), false, 1},
		{"recheck H3-1", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3 - 1).WithIsReCheckTx(true), false, 1},
		{"deliver H3", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3), false, 1},
		{"simulate H3", sdk.Context{}.WithContext(context.Background()).WithBlockHeight(capH3), true, 1},
	}
	for _, c := range cases {
		inner := &countingAK{acc: authtypes.NewBaseAccountWithAddress(addr)}
		ak := NewCachedAccountKeeper(inner)
		next := func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
			// DeductFee, SetPubKey (+ write), SigGasConsume, SigVerification, IncrementSequence
			a := ak.GetAccount(ctx, addr)
			a = ak.GetAccount(ctx, addr)
			_ = a.SetSequence(7)
			ak.SetAccount(ctx, a)
			ak.GetAccount(ctx, addr)
			ak.GetAccount(ctx, addr)
			if got := ak.GetAccount(ctx, addr); got.GetSequence() != 7 {
				t.Fatalf("%s: stale account after SetAccount", c.name)
			}
			return ctx, nil
		}
		if _, err := NewAccountCacheDecorator().AnteHandle(c.ctx, fakeProtoTx{}, c.sim, next); err != nil {
			t.Fatal(err)
		}
		if inner.gets != c.reads || inner.sets != 1 {
			t.Fatalf("%s: store reads=%d writes=%d, want reads=%d writes=1", c.name, inner.gets, inner.sets, c.reads)
		}
		// next tx: fresh context, no cache carried over
		inner.gets = 0
		ak.GetAccount(c.ctx, addr)
		if inner.gets != 1 {
			t.Fatalf("%s: cache leaked outside the tx", c.name)
		}
	}
}
