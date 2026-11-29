# Vendored forks

The release build is self-contained: `evmd/go.mod` replaces `github.com/cometbft/cometbft` and
`github.com/cosmos/cosmos-sdk` with the directories below, and the root `go.mod` replaces `cometbft` only.
Both trees are copies of the upstream releases plus the small changes listed here. Upstream `docs/` and
`spec/` directories are not included because they are not built and nothing embeds them. The upstream
test file `x/distribution/keeper/hooks_test.go` is removed from the cosmos-sdk copy.

## cometbft-v0.39.4-voteext

Upstream CometBFT v0.39.4 plus the vote round/type patch (`scripts/cometbft-voteext.patch`). Files that differ from upstream:

- `abci/types/types.pb.go`
- `state/execution.go`
- `state/qomx_round_patch.go` (new file)

## cosmos-sdk-v0.54.5-qomx

Upstream Cosmos SDK v0.54.5 plus the QOMX changes. Files that differ from upstream:

- `client/cmd.go`
- `client/context.go`
- `client/flags/flags.go`
- `client/tx/factory.go`
- `client/tx/tx.go`
- `x/bank/autocli.go`
- `x/bank/client/cli/tx.go`
- `x/distribution/keeper/delegation.go`
- `x/distribution/keeper/delegation_test.go`
- `x/distribution/keeper/hooks.go`
- `x/distribution/keeper/keeper.go`
- `x/distribution/keeper/keeper_test.go`
- `x/distribution/keeper/msg_server.go`
- `x/distribution/keeper/store.go`
- `x/distribution/keeper/validator.go`
- `x/staking/app_test.go`
- `x/staking/keeper/delegation.go`
- `x/staking/keeper/delegation_test.go`
- `x/staking/keeper/msg_server.go`
