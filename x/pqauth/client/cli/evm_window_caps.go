package cli

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/spf13/cobra"

	"github.com/cosmos/evm/crypto/hybrid"
	"github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
)

// Capped-window CLI. Capped open and close exist only as 0x0402 precompile
// calls (there is no Cosmos Msg for them), so these commands build the EVM
// transaction locally: the ML-DSA-87 signature comes from --key-file, the
// transaction is signed with the --from ethsecp256k1 keyring key, and it is
// sent with eth_sendRawTransaction to --evm-rpc. No chain-code change is
// needed and no key material leaves this process. --print-only builds and
// prints the calldata without signing the EVM transaction or sending it.

const (
	flagEVMRPC        = "evm-rpc"
	flagMaxTx         = "max-tx"
	flagMaxValue      = "max-value"
	flagMaxValuePerTx = "max-value-per-tx"
	flagAllowed       = "allowed"
	flagDuration      = "duration"
	flagEVMGas        = "evm-gas"
	flagEVMGasPrice   = "evm-gas-price"
	flagEVMNonce      = "evm-nonce"
	flagEVMChainID    = "evm-chain-id"
	flagPrintOnly     = "print-only"
	unlimited         = "unlimited"
)

const cappedWindowABIJSON = `[
{"type":"function","name":"openEVMWindowSession","stateMutability":"nonpayable","inputs":[{"name":"signature","type":"bytes"},{"name":"duration","type":"uint64"},{"name":"maxTxCount","type":"uint64"},{"name":"maxValue","type":"uint256"},{"name":"maxValuePerTx","type":"uint256"},{"name":"allowedTargets","type":"address[]"}],"outputs":[{"name":"","type":"bool"}]},
{"type":"function","name":"openEVMWindowCapped","stateMutability":"nonpayable","inputs":[{"name":"signature","type":"bytes"},{"name":"maxTxCount","type":"uint64"},{"name":"maxValue","type":"uint256"},{"name":"maxValuePerTx","type":"uint256"},{"name":"allowedTargets","type":"address[]"}],"outputs":[{"name":"","type":"bool"}]},
{"type":"function","name":"closeEVMWindow","stateMutability":"nonpayable","inputs":[{"name":"signature","type":"bytes"}],"outputs":[{"name":"","type":"bool"}]}]`

var cappedWindowABI = func() abi.ABI {
	a, err := abi.JSON(strings.NewReader(cappedWindowABIJSON))
	if err != nil {
		panic(err)
	}
	return a
}()

// NewOpenEVMWindowCappedCmd opens a capped EVM window through the precompile.
func NewOpenEVMWindowCappedCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open-evm-window-capped",
		Short: "Open a capped EVM window (0x0402 openEVMWindowCapped), signed with the ML-DSA-87 key file",
		Long: `Open an EVM authorisation window with caps. The caps are signed with the ML-DSA-87
key in --key-file; the EVM transaction to 0x0402 is signed with the --from keyring key and
sent to --evm-rpc.

--max-tx:            transactions allowed while the window is open (>= 1, or "unlimited")
--max-value:         native spend in the base denom, value + gas limit x gas price per tx ("unlimited")
--max-value-per-tx:  same, per transaction ("unlimited")
--allowed:           comma-separated contract addresses (at most 8). Empty = any contract.
                     Plain transfers to accounts without code are always allowed (Safe mode).
--duration:          session length in blocks (1..100000; needs --max-tx or --max-value).
                     Uses openEVMWindowSession. 0 (default) = the chain's evm_window_duration.

Example:
  evmd tx pqauth open-evm-window-capped --from val0 --key-file val0-mldsa.json \
    --max-tx 3 --max-value 5000000000000000000 --allowed 0x...0800 \
    --chain-id qom_99999-1 --evm-rpc http://127.0.0.1:8545`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			req, err := capsFromFlags(cmd)
			if err != nil {
				return err
			}
			return runPrecompileWindowCmd(cmd, &req)
		},
	}
	cmd.Flags().String(flagMaxTx, "", `max transactions (>= 1) or "unlimited" (required)`)
	cmd.Flags().String(flagMaxValue, unlimited, `max native spend in the base denom, or "unlimited"`)
	cmd.Flags().String(flagMaxValuePerTx, unlimited, `max native spend per tx in the base denom, or "unlimited"`)
	cmd.Flags().String(flagAllowed, "", "comma-separated allowed contract addresses (max 8)")
	cmd.Flags().Uint64(flagDuration, 0, "session length in blocks (1..100000, needs --max-tx or --max-value); 0 = the chain's evm_window_duration (openEVMWindowCapped)")
	addPrecompileWindowFlags(cmd)
	return cmd
}

// NewCloseEVMWindowCmd closes the EVM window early through the precompile.
func NewCloseEVMWindowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "close-evm-window",
		Short: "Close the EVM window now (0x0402 closeEVMWindow), signed with the ML-DSA-87 key file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPrecompileWindowCmd(cmd, nil)
		},
	}
	addPrecompileWindowFlags(cmd)
	return cmd
}

func addPrecompileWindowFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagMLDSAKeyFile, "", "ML-DSA-87 key file (written by gen-mldsa-key) (required)")
	cmd.Flags().String(flagEVMRPC, "http://127.0.0.1:8545", "EVM JSON-RPC endpoint")
	cmd.Flags().Uint64(flagEVMGas, 0, "gas limit (default 700000 for capped open, 660000 for close)")
	cmd.Flags().String(flagEVMGasPrice, "", "gas price in the base denom (default: eth_gasPrice)")
	cmd.Flags().String(flagEVMNonce, "", "account nonce (default: pending nonce from --evm-rpc)")
	cmd.Flags().Uint64(flagEVMChainID, 0, "EVM chain ID (default: eth_chainId from --evm-rpc)")
	cmd.Flags().Bool(flagPrintOnly, false, "print the calldata and exit; do not sign the EVM tx or send it")
	flags.AddTxFlagsToCmd(cmd)
	_ = cmd.MarkFlagRequired(flagMLDSAKeyFile)
}

func parseCapValue(s string) (*big.Int, error) {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, unlimited) {
		return new(big.Int).Set(types.MaxUint256), nil
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok || v.Sign() < 0 || v.Cmp(types.MaxUint256) > 0 {
		return nil, fmt.Errorf("invalid value %q (base-denom integer or %q)", s, unlimited)
	}
	return v, nil
}

func capsFromFlags(cmd *cobra.Command) (types.EVMWindowCapsRequest, error) {
	var req types.EVMWindowCapsRequest
	mt, _ := cmd.Flags().GetString(flagMaxTx)
	switch {
	case strings.TrimSpace(mt) == "":
		return req, fmt.Errorf("--%s is required (a number >= 1, or %q)", flagMaxTx, unlimited)
	case strings.EqualFold(mt, unlimited):
		req.MaxTxCount = types.UnlimitedTxCount
	default:
		n, err := strconv.ParseUint(mt, 10, 64)
		if err != nil || n == 0 {
			return req, fmt.Errorf("invalid --%s %q", flagMaxTx, mt)
		}
		req.MaxTxCount = n
	}
	var err error
	mv, _ := cmd.Flags().GetString(flagMaxValue)
	if req.MaxValue, err = parseCapValue(mv); err != nil {
		return req, err
	}
	pv, _ := cmd.Flags().GetString(flagMaxValuePerTx)
	if req.MaxValuePerTx, err = parseCapValue(pv); err != nil {
		return req, err
	}
	al, _ := cmd.Flags().GetString(flagAllowed)
	req.AllowedTargets, err = parseAllowedTargets(al)
	if err != nil {
		return req, err
	}
	if cmd.Flags().Lookup(flagDuration) != nil {
		req.Duration, _ = cmd.Flags().GetUint64(flagDuration)
	}
	return req, req.Validate()
}

// parseAllowedTargets parses, de-duplicates and sorts the address list as the chain requires.
func parseAllowedTargets(s string) ([][20]byte, error) {
	seen := map[[20]byte]bool{}
	var out [][20]byte
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == ';' }) {
		if !common.IsHexAddress(f) {
			return nil, fmt.Errorf("invalid address %q", f)
		}
		a := [20]byte(common.HexToAddress(f))
		if !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return bytes.Compare(out[i][:], out[j][:]) < 0 })
	return out, nil
}

// buildCappedCalldata / buildCloseCalldata encode canonical 0x0402 calldata.
func buildCappedCalldata(sig []byte, req types.EVMWindowCapsRequest) ([]byte, error) {
	targets := make([]common.Address, len(req.AllowedTargets))
	for i, t := range req.AllowedTargets {
		targets[i] = common.Address(t)
	}
	if req.Duration > 0 {
		data, err := cappedWindowABI.Pack("openEVMWindowSession", sig, req.Duration, req.MaxTxCount, req.MaxValue, req.MaxValuePerTx, targets)
		if err != nil {
			return nil, err
		}
		if s, r := evmtypes.DecodeOpenEVMWindowSessionCalldata(data); s == nil || r == nil {
			return nil, fmt.Errorf("internal: session calldata is not canonical")
		}
		return data, nil
	}
	data, err := cappedWindowABI.Pack("openEVMWindowCapped", sig, req.MaxTxCount, req.MaxValue, req.MaxValuePerTx, targets)
	if err != nil {
		return nil, err
	}
	if s, r := evmtypes.DecodeOpenEVMWindowCappedCalldata(data); s == nil || r == nil {
		return nil, fmt.Errorf("internal: capped calldata is not canonical")
	}
	return data, nil
}

func buildCloseCalldata(sig []byte) ([]byte, error) {
	data, err := cappedWindowABI.Pack("closeEVMWindow", sig)
	if err != nil {
		return nil, err
	}
	if len(data) != evmtypes.PQAuthCloseEVMWindowCalldataLen {
		return nil, fmt.Errorf("internal: close calldata is %d bytes", len(data))
	}
	return data, nil
}

type evmRPC struct{ url string }

func (r evmRPC) call(ctx context.Context, method string, params []interface{}, out interface{}) error {
	body, _ := json.Marshal(map[string]interface{}{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("content-type", "application/json")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var env struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(res.Body).Decode(&env); err != nil {
		return err
	}
	if env.Error != nil {
		return fmt.Errorf("%s: %s", method, env.Error.Message)
	}
	return json.Unmarshal(env.Result, out)
}

func (r evmRPC) big(ctx context.Context, method string, params ...interface{}) (*big.Int, error) {
	var h hexutil.Big
	if err := r.call(ctx, method, params, &h); err != nil {
		return nil, err
	}
	return (*big.Int)(&h), nil
}

func runPrecompileWindowCmd(cmd *cobra.Command, caps *types.EVMWindowCapsRequest) error {
	clientCtx, err := client.GetClientTxContext(cmd)
	if err != nil {
		return err
	}
	if clientCtx.ChainID == "" {
		return fmt.Errorf("--chain-id is required")
	}
	from := clientCtx.GetFromAddress()
	if from.Empty() {
		return fmt.Errorf("--from is required")
	}
	keyFile, _ := cmd.Flags().GetString(flagMLDSAKeyFile)
	priv, err := hybrid.LoadMLDSAKey(keyFile)
	if err != nil {
		return err
	}
	pub, err := publicKeyBytes(priv)
	if err != nil {
		return err
	}
	url, _ := cmd.Flags().GetString(flagEVMRPC)
	rpc := evmRPC{url: url}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	evmAddr := common.BytesToAddress(from.Bytes())

	evmChain, _ := cmd.Flags().GetUint64(flagEVMChainID)
	if evmChain == 0 {
		c, err := rpc.big(ctx, "eth_chainId")
		if err != nil {
			return fmt.Errorf("eth_chainId (pass --%s offline): %w", flagEVMChainID, err)
		}
		evmChain = c.Uint64()
	}
	var nonce uint64
	if ns, _ := cmd.Flags().GetString(flagEVMNonce); ns != "" {
		if nonce, err = strconv.ParseUint(ns, 10, 64); err != nil {
			return fmt.Errorf("invalid --%s: %w", flagEVMNonce, err)
		}
	} else {
		n, err := rpc.big(ctx, "eth_getTransactionCount", evmAddr.Hex(), "pending")
		if err != nil {
			return fmt.Errorf("nonce (pass --%s offline): %w", flagEVMNonce, err)
		}
		nonce = n.Uint64()
	}
	pc := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)

	var payload, data []byte
	gas := uint64(660000)
	label := "closeEVMWindow"
	if caps != nil {
		gas, label = 700000, "openEVMWindowCapped"
		if caps.Duration > 0 {
			label = "openEVMWindowSession"
		}
		payload, err = types.OpenEVMWindowCappedSignBytes(from.Bytes(), clientCtx.ChainID, nonce, evmChain, pc.Bytes(), *caps)
	} else {
		payload, err = types.CloseEVMWindowSignBytes(from.Bytes(), clientCtx.ChainID, nonce, evmChain, pc.Bytes())
	}
	if err != nil {
		return err
	}
	sig, err := signMLDSA(priv, payload)
	if err != nil {
		return err
	}
	if err := types.VerifyMLDSA(pub, payload, sig); err != nil {
		return fmt.Errorf("ML-DSA self-check failed: %w", err)
	}
	if caps != nil {
		data, err = buildCappedCalldata(sig, *caps)
	} else {
		data, err = buildCloseCalldata(sig)
	}
	if err != nil {
		return err
	}
	if g, _ := cmd.Flags().GetUint64(flagEVMGas); g != 0 {
		gas = g
	}
	if po, _ := cmd.Flags().GetBool(flagPrintOnly); po {
		return printJSON(clientCtx, map[string]interface{}{
			"method": label, "to": pc.Hex(), "from": evmAddr.Hex(), "nonce": nonce, "evm_chain_id": evmChain,
			"gas": gas, "calldata": "0x" + hex.EncodeToString(data),
		})
	}
	var gasPrice *big.Int
	if gp, _ := cmd.Flags().GetString(flagEVMGasPrice); gp != "" {
		var ok bool
		if gasPrice, ok = new(big.Int).SetString(gp, 10); !ok || gasPrice.Sign() < 0 {
			return fmt.Errorf("invalid --%s", flagEVMGasPrice)
		}
	} else if gasPrice, err = rpc.big(ctx, "eth_gasPrice"); err != nil {
		return err
	}
	chainID := new(big.Int).SetUint64(evmChain)
	msg := evmtypes.NewTx(&evmtypes.EvmTxArgs{Nonce: nonce, GasLimit: gas, Input: data, GasPrice: gasPrice, ChainID: chainID, Amount: big.NewInt(0), To: &pc})
	msg.From = from.Bytes()
	if err := msg.Sign(ethtypes.LatestSignerForChainID(chainID), clientCtx.Keyring); err != nil {
		return fmt.Errorf("sign EVM tx with --from: %w", err)
	}
	raw, err := msg.AsTransaction().MarshalBinary()
	if err != nil {
		return err
	}
	var hash string
	if err := rpc.call(ctx, "eth_sendRawTransaction", []interface{}{hexutil.Encode(raw)}, &hash); err != nil {
		return err
	}
	return printJSON(clientCtx, map[string]interface{}{"method": label, "tx_hash": hash, "from": evmAddr.Hex(), "nonce": nonce, "gas": gas})
}

// printJSON prints a plain map as JSON. PrintObjectLegacy uses amino, which
// cannot encode map[string]interface{} ("Unregistered interface interface {}").
func printJSON(clientCtx client.Context, v map[string]interface{}) error {
	bz, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return clientCtx.PrintRaw(bz)
}
