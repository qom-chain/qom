package ics02

import (
	"testing"

	"github.com/cosmos/cosmos-sdk/store/v2/prefix"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"

	clienttypes "github.com/cosmos/ibc-go/v11/modules/core/02-client/types"
	host "github.com/cosmos/ibc-go/v11/modules/core/24-host"
	"github.com/cosmos/ibc-go/v11/modules/core/exported"
	ibctm "github.com/cosmos/ibc-go/v11/modules/light-clients/07-tendermint"

	"github.com/cosmos/evm/encoding"
	ibcutils "github.com/cosmos/evm/ibc"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

type boundFakeCK struct {
	ibcutils.ClientKeeper
	key   storetypes.StoreKey
	reads int
}

func (f *boundFakeCK) ClientStore(ctx sdk.Context, id string) storetypes.KVStore {
	return prefix.NewStore(ctx.KVStore(f.key), []byte("clients/"+id+"/"))
}

func (f *boundFakeCK) GetClientState(sdk.Context, string) (exported.ClientState, bool) {
	f.reads++
	return &ibctm.ClientState{}, true
}

// QOM-SEC-54: getClientState refuses a client state over 32 KiB before
// unmarshalling it in eth_call/queries at any height and in block execution
// from H3; below H3 in FinalizeBlock it is exactly the old keeper read.
func TestQOMICS02ClientStateBound(t *testing.T) {
	const h3 = 100
	defer pqauthtypes.SetHardeningV3ActivationHeightForTesting(h3)()
	key := storetypes.NewKVStoreKey("ibc")
	base := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("t"))
	cfg := encoding.MakeConfig(9001)
	ibctm.RegisterInterfaces(cfg.InterfaceRegistry)
	ck := &boundFakeCK{key: key}
	p := &Precompile{cdc: cfg.Codec, clientKeeper: ck}

	ck.ClientStore(base, "07-tendermint-0").Set(host.ClientStateKey(), make([]byte, clienttypes.MaxClientStateSize+1))
	small := clienttypes.MustMarshalClientState(cfg.Codec, &ibctm.ClientState{ChainId: "fake-1"})
	ck.ClientStore(base, "07-tendermint-1").Set(host.ClientStateKey(), small)

	fin := func(h int64) sdk.Context { return base.WithBlockHeight(h).WithExecMode(sdk.ExecModeFinalize) }
	if _, found, err := p.getClientStateBounded(fin(h3-1), "07-tendermint-0"); err != nil || !found || ck.reads != 1 {
		t.Fatalf("below H3 in FinalizeBlock must be the unchanged keeper read: found=%v err=%v reads=%d", found, err, ck.reads)
	}
	for name, ctx := range map[string]sdk.Context{
		"eth_call H3-1": base.WithBlockHeight(h3 - 1).WithExecMode(sdk.ExecModeCheck),
		"simulate H3-1": base.WithBlockHeight(h3 - 1).WithExecMode(sdk.ExecModeSimulate),
		"finalize H3":   fin(h3),
	} {
		if _, _, err := p.getClientStateBounded(ctx, "07-tendermint-0"); err == nil {
			t.Fatalf("%s: oversized client state accepted", name)
		}
		cs, found, err := p.getClientStateBounded(ctx, "07-tendermint-1")
		if err != nil || !found || cs.(*ibctm.ClientState).ChainId != "fake-1" {
			t.Fatalf("%s: normal client: %v %v %v", name, cs, found, err)
		}
		if _, found, err := p.getClientStateBounded(ctx, "07-tendermint-9"); err != nil || found {
			t.Fatalf("%s: missing client: found=%v err=%v", name, found, err)
		}
	}
	if ck.reads != 1 {
		t.Fatalf("bounded path must not call the unbounded keeper read: %d", ck.reads)
	}
}
