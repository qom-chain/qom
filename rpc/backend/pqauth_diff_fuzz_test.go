package backend

import (
	"context"
	"crypto/ecdsa"
	"encoding/binary"
	protov2 "google.golang.org/protobuf/proto"
	"math/big"
	"testing"

	"github.com/cloudflare/circl/sign/mldsa/mldsa87"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"cosmossdk.io/log/v2"

	evmante "github.com/cosmos/evm/ante/evm"
	"github.com/cosmos/evm/crypto/ethsecp256k1"
	pqkeeper "github.com/cosmos/evm/x/pqauth/keeper"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

type diffAK struct{ accs map[string]sdk.AccountI }

func (k diffAK) GetAccount(_ context.Context, a sdk.AccAddress) sdk.AccountI {
	return k.accs[a.String()]
}
func (k diffAK) SetAccount(_ context.Context, acc sdk.AccountI) {
	k.accs[acc.GetAddress().String()] = acc
}

type diffCode struct{}

func (diffCode) GetCodeHash(_ sdk.Context, _ common.Address) common.Hash {
	return common.BytesToHash(evmtypes.EmptyCodeHash)
}
func (diffCode) GetCode(_ sdk.Context, _ common.Hash) []byte { return nil }
func (diffCode) GetParams(_ sdk.Context) evmtypes.Params {
	p := evmtypes.DefaultParams()
	p.ActiveStaticPrecompiles = []string{evmtypes.PQAuthPrecompileAddress}
	return p
}

type diffTx struct{ msgs []sdk.Msg }

func (t diffTx) GetMsgs() []sdk.Msg { return t.msgs }

func (t diffTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }

type diffEnv struct {
	ctx     sdk.Context
	dec     evmante.EVMWindowDecorator
	lookup  *fakePQLookup
	b       *Backend
	key     *ecdsa.PrivateKey
	signer  ethtypes.Signer
	sender  sdk.AccAddress
	open    []byte
	rotate  []byte
	garbage []byte
}

func newDiffEnv(t testing.TB) *diffEnv {
	if evmtypes.GetChainConfig() == nil {
		require.NoError(t, evmtypes.SetChainConfig(evmtypes.DefaultChainConfig(33303)))
	}
	evmID := evmtypes.GetEthChainConfig().ChainID
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	addr := crypto.PubkeyToAddress(key.PublicKey)
	sender := sdk.AccAddress(addr.Bytes())
	acc := authtypes.NewBaseAccountWithAddress(sender)
	require.NoError(t, acc.SetPubKey(&ethsecp256k1.PubKey{Key: crypto.CompressPubkey(&key.PublicKey)}))
	ak := diffAK{accs: map[string]sdk.AccountI{sender.String(): acc}}
	sk := storetypes.NewKVStoreKey(pqauthtypes.StoreKey)
	ctx := testutil.DefaultContext(sk, storetypes.NewTransientStoreKey("t-diff")).WithBlockHeight(50).WithChainID("qom_33303-1")
	pq := pqkeeper.NewKeeper(sk, ak)
	pub, priv, err := mldsa87.GenerateKey(nil)
	require.NoError(t, err)
	pubBz, _ := pub.MarshalBinary()
	require.NoError(t, pq.SetMLDSAPubKey(ctx, sender, pubBz))
	require.NoError(t, pq.SetEVMWindowExpiry(ctx, sender, 50))
	sign := func(msg []byte, p *mldsa87.PrivateKey) []byte {
		s := make([]byte, mldsa87.SignatureSize)
		require.NoError(t, mldsa87.SignTo(p, msg, nil, false, s))
		return s
	}
	op, _ := pqauthtypes.OpenEVMWindowSignBytes(sender, ctx.ChainID(), 0, evmID.Uint64(), common.HexToAddress(evmtypes.PQAuthPrecompileAddress).Bytes())
	npub, npriv, _ := mldsa87.GenerateKey(nil)
	npubBz, _ := npub.MarshalBinary()
	rp, _ := pqauthtypes.RotateSignBytes(sender, ctx.ChainID(), crypto.CompressPubkey(&key.PublicKey), pubBz, npubBz)
	b := &Backend{Logger: log.NewNopLogger(), EvmChainID: evmID}
	b.ClientCtx = b.ClientCtx.WithChainID(ctx.ChainID())
	return &diffEnv{
		ctx: ctx, dec: evmante.NewEVMWindowDecorator(ak, pq, diffCode{}), b: b, key: key,
		signer: ethtypes.LatestSignerForChainID(evmID), sender: sender,
		lookup:  &fakePQLookup{registered: map[string]bool{sender.String(): true}, pubKeys: map[string][]byte{sender.String(): pubBz}},
		open:    exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, sign(op, priv)),
		rotate:  exactBytesCalldata(evmtypes.PQAuthRotateSelector, npubBz, sign(rp, priv), sign(rp, npriv)),
		garbage: exactBytesCalldata(evmtypes.PQAuthOpenEVMWindowSelector, make([]byte, mldsa87.SignatureSize)),
	}
}

// decide returns (anteAccepts, rpcAccepts) for the same signed transaction.
func (e *diffEnv) decide(t testing.TB, to common.Address, value int64, nonce uint64, data []byte) (bool, bool) {
	tx, err := ethtypes.SignNewTx(e.key, e.signer, &ethtypes.LegacyTx{Nonce: nonce, To: &to, Value: big.NewInt(value), Gas: 2_000_000, GasPrice: big.NewInt(1), Data: data})
	require.NoError(t, err)
	msg := &evmtypes.MsgEthereumTx{}
	require.NoError(t, msg.FromSignedEthereumTx(tx, e.signer))
	_, aerr := e.dec.AnteHandle(e.ctx, diffTx{msgs: []sdk.Msg{msg}}, false, func(c sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) { return c, nil })
	rerr := e.b.checkPQAuthSenderWindowWith(context.Background(), e.lookup, e.sender, tx)
	return aerr == nil, rerr == nil
}

func TestPQAuthAnteRPCAgree(t *testing.T) {
	e := newDiffEnv(t)
	pq := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	for name, c := range map[string]struct {
		to    common.Address
		value int64
		nonce uint64
		data  []byte
		want  bool
	}{
		"valid open":       {pq, 0, 0, e.open, true},
		"valid rotate":     {pq, 0, 0, e.rotate, true},
		"garbage open":     {pq, 0, 0, e.garbage, false},
		"open wrong nonce": {pq, 0, 1, e.open, false},
		"open with value":  {pq, 1, 0, e.open, false},
		"transfer":         {common.HexToAddress("0xdead"), 0, 0, nil, false},
	} {
		a, r := e.decide(t, c.to, c.value, c.nonce, c.data)
		require.Equal(t, c.want, a, name+" ante")
		require.Equal(t, a, r, name+" ante vs rpc")
	}
}

// FuzzPQAuthAnteRPCDifferential mutates valid/garbage exempt calldata and
// asserts the RPC pre-check and the ante decorator always agree.
func FuzzPQAuthAnteRPCDifferential(f *testing.F) {
	e := newDiffEnv(f)
	f.Add(uint8(0), uint16(0), byte(0), false, uint8(0))
	f.Add(uint8(1), uint16(100), byte(1), false, uint8(0))
	f.Add(uint8(2), uint16(4700), byte(0xff), true, uint8(1))
	f.Fuzz(func(t *testing.T, base uint8, pos uint16, x byte, value bool, nonce uint8) {
		var data []byte
		switch base % 4 {
		case 0:
			data = append([]byte{}, e.open...)
		case 1:
			data = append([]byte{}, e.rotate...)
		case 2:
			data = append([]byte{}, e.garbage...)
		default:
			data = make([]byte, 4+int(pos)%64)
			binary.BigEndian.PutUint32(data, evmtypes.PQAuthOpenEVMWindowSelector)
		}
		data[int(pos)%len(data)] ^= x
		v := int64(0)
		if value {
			v = 1
		}
		a, r := e.decide(t, common.HexToAddress(evmtypes.PQAuthPrecompileAddress), v, uint64(nonce%3), data)
		if a != r {
			t.Fatalf("ante=%v rpc=%v disagree (base=%d pos=%d x=%d value=%v nonce=%d)", a, r, base%4, pos, x, value, nonce%3)
		}
	})
}
