# Vendored forks

The release build is self-contained. The root `go.mod` and `evmd/go.mod` use `replace` directives that point
the modules below at these directories (relative paths only), so a clean checkout builds without fetching any
QOM-modified dependency from the network. Each tree is a copy of the named upstream release plus the small
changes listed here. Every file not listed is byte-identical to the upstream module. Upstream `docs/` and
`spec/` directories are left out where noted because they are not built and nothing embeds them.

| Directory | Replaces | Upstream base |
|---|---|---|
| `cometbft-v0.39.4-voteext` | `github.com/cometbft/cometbft` | CometBFT v0.39.4 |
| `cosmos-sdk-v0.54.5-qomx` | `github.com/cosmos/cosmos-sdk` | Cosmos SDK v0.54.5 |
| `go-ethereum-v1.17.2-cosmos-0-qomx` | `github.com/ethereum/go-ethereum` | cosmos/go-ethereum v1.17.2-cosmos-0 |
| `math-v1.5.3-qomx` | `cosmossdk.io/math` | cosmossdk.io/math v1.5.3 |
| `ibc-go-v11.0.0-qomx` | `github.com/cosmos/ibc-go/v11` | ibc-go v11.0.0 |

To check a tree against upstream, compare it with the module copy Go downloads, for example
`diff -rq $(go env GOMODCACHE)/github.com/cosmos/go-ethereum@v1.17.2-cosmos-0 third_party/go-ethereum-v1.17.2-cosmos-0-qomx`.

## cometbft-v0.39.4-voteext

Upstream CometBFT v0.39.4 plus the vote round/type patch (`scripts/cometbft-voteext.patch`) and QOM hardening v3 node-local changes (blocksync, consensus send pacing, evidence pool, RPC bounds, tx indexer). Do not mix this binary with stock CometBFT: a mixed validator set halts at round >= 1.

Files that differ from upstream:

- `abci/types/types.pb.go`
- `blocksync/reactor.go`
- `blocksync/reactor_test.go`
- `consensus/reactor.go`
- `evidence/pool.go`
- `mempool/reactor.go`
- `rpc/core/net.go`
- `state/execution.go`
- `state/txindex/kv/kv.go`
- `statesync/reactor.go`

Files added (QOM):

- `blocksync/qom_peer_msg_v3.go`
- `blocksync/zz_qom_peer_msg_v3_test.go`
- `rpc/core/zz_qom_rpc_bounds_test.go`
- `state/qomx_round_patch.go`
- `state/txindex/kv/zz_qom_search_dedup_test.go`

Upstream paths not included:

- `docs`
- `spec`

## cosmos-sdk-v0.54.5-qomx

Upstream Cosmos SDK v0.54.5 plus the QOMX changes (client and bank CLI, distribution and staking, and QOM hardening v3: coin arithmetic, mempool, ante simulation metering, amino conversion bounds, vesting, feegrant granter index, gov and slashing hooks).

Files that differ from upstream:

- `client/cmd.go`
- `client/context.go`
- `client/flags/flags.go`
- `client/tx/factory.go`
- `client/tx/tx.go`
- `types/coin.go`
- `types/dec_coin.go`
- `types/mempool/priority_nonce.go`
- `types/mempool/signer_extraction_adapter.go`
- `x/auth/ante/setup.go`
- `x/auth/ante/basic.go`
- `x/auth/ante/sigverify.go`
- `x/auth/tx/service.go`
- `x/authz/keeper/msg_server.go`
- `baseapp/baseapp.go`
- `baseapp/abci_utils.go`
- `types/tx_msg.go`
- `x/auth/vesting/msg_server.go`
- `x/auth/vesting/types/vesting_account.go`
- `x/bank/autocli.go`
- `x/bank/client/cli/tx.go`
- `x/bank/types/inputs_outputs.go`
- `x/distribution/keeper/delegation.go`
- `x/distribution/keeper/delegation_test.go`
- `x/distribution/keeper/hooks.go`
- `x/distribution/keeper/keeper.go`
- `x/distribution/keeper/keeper_test.go`
- `x/distribution/keeper/msg_server.go`
- `x/distribution/keeper/store.go`
- `x/distribution/keeper/validator.go`
- `x/feegrant/keeper/keeper.go`
- `x/feegrant/key.go`
- `x/gov/abci.go`
- `x/slashing/keeper/hooks.go`
- `x/staking/app_test.go`
- `x/staking/keeper/delegation.go`
- `x/staking/keeper/delegation_test.go`
- `x/staking/keeper/msg_server.go`

Files added (QOM):

- `types/mempool/zz_qom_nil_pubkey_test.go`
- `types/zz_qom_coins_equiv_test.go`
- `x/auth/ante/zz_qom_sigcount_h4_test.go`
- `baseapp/zz_qom_prepare_proposal_budget_test.go`
- `x/feegrant/keeper/zz_qom_granter_index_gate_test.go`
- `x/feegrant/keeper/zz_qom_granter_prefix_test.go`

Upstream paths not included:

- `docs`
- `x/distribution/keeper/hooks_test.go`

## go-ethereum-v1.17.2-cosmos-0-qomx

The cosmos/go-ethereum v1.17.2-cosmos-0 fork used by cosmos/evm plus one QOM change: precompile input-copy handling in `core/vm/contracts.go`. The upstream `build/` directory is included (force-added past `.gitignore`) so a clean checkout is complete; it holds only upstream build scripts and is not part of the evmd build.

Files that differ from upstream:

- `core/vm/contracts.go`

## math-v1.5.3-qomx

Upstream cosmossdk.io/math v1.5.3 plus a linear length pre-check for integer and decimal text parsing.

Files that differ from upstream:

- `int.go`
- `legacy_dec.go`
- `uint.go`

Files added (QOM):

- `qom_textlen.go`
- `qom_textlen_test.go`

## ibc-go-v11.0.0-qomx

Upstream ibc-go v11.0.0 plus QOM changes: ICS-20 memo handling, connection client-existence check, and Unreceived* query limits.

Files that differ from upstream:

- `modules/apps/transfer/types/transfer_authorization.go`
- `modules/core/02-client/types/msgs.go`
- `modules/core/03-connection/keeper/keeper.go`
- `modules/core/04-channel/keeper/grpc_query.go`
- `modules/core/04-channel/v2/keeper/grpc_query.go`
- `modules/core/23-commitment/types/merkle.go`
- `modules/light-clients/07-tendermint/client_state.go`
- `modules/light-clients/07-tendermint/misbehaviour.go`
- `modules/light-clients/07-tendermint/update.go`
- `modules/light-clients/07-tendermint/upgrade.go`

Files added (QOM):

- `modules/apps/transfer/types/zz_qom_memo_trim_test.go`
- `modules/core/04-channel/keeper/qom_query_limits.go`
- `modules/core/04-channel/keeper/zz_qom_query_limits_test.go`
- `modules/core/04-channel/v2/keeper/qom_query_limits.go`
- `modules/core/04-channel/v2/keeper/zz_qom_query_limits_test.go`
- `modules/core/23-commitment/types/qom_h4.go`
- `modules/core/23-commitment/types/zz_qom_h4_merkle_test.go`
- `modules/light-clients/07-tendermint/qom_h4.go`
- `modules/light-clients/07-tendermint/zz_qom_h4_misbehaviour_test.go`
