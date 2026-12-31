# QOM changelog

Releases of QOM, the network (`qom_33303-1`). QOMX is its token. Build
steps for every release are in
[docs/validator-join.md, section 3](docs/validator-join.md#3-build-the-release-binary).
The upstream Cosmos EVM changelog is kept in
[docs/upstream/CHANGELOG.md](docs/upstream/CHANGELOG.md).

## qom-v1.2.2

- Current release. Published 2026-12-31 18:12 UTC; the current binary and
  checksum file replaced the earlier build at 2026-12-31 18:42 UTC.
  Commit `9e7b65e4624c954453088dc41c1461f0b5f5266a`.
- Coordinated binary swap on `qom_33303-1`, before block 739000
  (H5, expected around 2027-01-01 18:28 UTC). No governance proposal, no
  upgrade handler, and no change to keys, precompile set or chain
  parameters. Below 739000, behaves as v1.2.1
  ([docs/validator-join.md, section 14.4](docs/validator-join.md#144-binary-swap-to-v122-h5--739000)).
- Consensus fixes from block 739000: isolates non-transaction precompile
  queries and meters their gas; fixes CometBFT BFT Time calculation;
  reconciles EVM self-destruct accounting with x/bank supply; protects
  registered module addresses.
- Node-local fixes on restart: limits `eth_getProof` to 256 storage keys
  per request, applies JS tracer timeouts before construction and setup,
  and tightens mempool `timeout_height` checks.
- Binary SHA-256 (`evmd-v1.2.2-linux-amd64`, Go 1.27.5):
  `fd39508f139200e0bd66f36ca6e9ada56608f6ad6a5a8eee6807cec165d0f14b`
- Replaces the earlier v1.2.2 build (commit
  `6a8519dcc955a6568d4583c7854f1438281880aa`). Do not roll back at or after block 739000.

## qom-v1.2.1

- Published 2026-12-23 05:50 UTC. Commit
  `e584e1c6fef150b25add1a6c895ffcbbd577f365`.
- Coordinated binary swap, active from block 615000 (H4, expected around
  2026-12-25 04:48 UTC). No governance proposal, no upgrade handler, and
  no change to keys, precompile set or chain parameters
  ([docs/validator-join.md, section 14.3](docs/validator-join.md#143-binary-swap-to-v121-h4--615000)).
- Consensus fixes for IBC misbehaviour and compressed Merkle proofs,
  signatures with a nil public key, precompile gas and state handling,
  and EVM transaction validation and gas accounting.
- From block 615000, ML-DSA key rotation signatures use v2 payloads bound
  to a rotation epoch. First-time registration is unchanged.
- Node-local mempool and proposal preparation hardening on restart.
- Binary SHA-256 (`evmd-v1.2.1-linux-amd64`, Go 1.26.11):
  `57bfc7c0cc310781e06f12da6a2f7dd6f9df9c9467e68667e8a96f6abbfc5192`
- Superseded by v1.2.2. Cannot sync past block 739000.

## qom-v1.2.0

- Tag `qom-v1.2.0-hardening-v3.1`, published 2026-12-15 16:20 UTC.
  Commit `1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc`.
- Coordinated binary swap, active from block 507600 (expected around
  2026-12-18 15:00 UTC). No governance proposal. No state migration beyond
  a one-time feegrant index backfill at the activation block; no change
  to keys, precompile set or chain parameters
  ([docs/validator-join.md, section 14.2](docs/validator-join.md#142-binary-swap-from-v110-to-v120-block-507600)).
- Fixes resource-exhaustion and gas-accounting issues: indexed fee
  allowances, precompile gas accounting, input-based pricing for the
  bech32 precompile, and caps on grants, lists and IBC client data.
  Also updates governance and staking checks.
- Node-local hardening for JSON-RPC, tracing, IBC queries, blocksync and
  the mempool on restart.
- Reproducible build SHA-256 (Go 1.27.3, pinned Debian 13 container in
  docs/validator-join.md section 3.2.2):
  `7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969`
- Superseded by v1.2.1 and v1.2.2. Cannot sync past block 615000.

## qom-v1.1.0

- Governance software upgrade from v1.0.3, plan `v1.1.0-quantum-vault`,
  at block height 266600 (expected around 2026-12-03 21:00 UTC). The chain
  halts at that height and validators swap in v1.1.0
  ([docs/validator-join.md, section 14.1](docs/validator-join.md#141-upgrade-v103-to-v110-v110-quantum-vault)).
- Activates the post-quantum authorisation precompile at
  `0x0000000000000000000000000000000000000402` and capped EVM
  authorisation windows. No store migration, no validator-set or
  consensus-parameter change.
- The patched CometBFT and Cosmos SDK trees are vendored in `third_party/`.
  Do not run `scripts/prepare-evmd-build.sh` for this release.
- Reproducible build SHA-256:
  `b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779`
  (Debian 13 x86_64 with the pinned toolchain, or the pinned Debian 13
  container in docs/validator-join.md section 3.2.1; native Ubuntu builds
  give a different hash).
- Do not install or start it before the upgrade height.

## qom-v1.0.3

- Dependency updates: Cosmos SDK v0.54.5, CometBFT v0.39.4, grpc v1.85.0,
  golang.org/x/net v0.63.0.
- No state change, no gas change, no activation height. Stop the node,
  replace the binary, restart.
- Replays the whole chain from genesis.
- Runs from genesis until the `v1.1.0-quantum-vault` upgrade height 266600.
- Reproducible build SHA-256:
  `dc9ecf84ffe647582fb0faf0c012144860cfd3e5e719fdd70fe89f1cecdf4dae`

## qom-v1.0.2

- Upstream Cosmos EVM maintenance fixes, active from block 40000.
  Below that height, behaviour is the same as v1.0.1.
- Startup log line: `upstream fixes activation height height=40000`.
- No chain parameter changes.
- Reproducible build SHA-256:
  `bed715bc4cb6d838b2a1837619cc419edbb04853da3ab9e380c0b6981f56cc66`
- Superseded by v1.0.3.

## qom-v1.0.1

- Mempool stability updates from upstream.
- No consensus, state or parameter changes.
- Reproducible build SHA-256:
  `b1d311a17600f4f0874100d771fc9fa762347df8b00aab5d556b21f57d5626eb`
- Superseded. Cannot sync past block 40000.

## qom-v1.0.0

- Mainnet code for `qom_33303-1`.
- Post-quantum hardening (pqauth v2), active from block 33000.
- Validator ML-DSA-87 key guard, active from block 34000.
- Round-aware ML-DSA-87 vote extensions.
- Reproducible build SHA-256:
  `411d48b335215bd629f31b3303b0cccb5a67373a1426cf520e8e36537f25e7e2`
- Superseded. Cannot sync past block 40000.
