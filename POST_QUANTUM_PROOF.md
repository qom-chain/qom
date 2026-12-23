# Post-Quantum Proof & Independent Verification

This document summarizes QOM's live post-quantum cryptography on mainnet (`qom_33303-1` / EVM Chain ID `33303`) with explicit caveats so independent researchers and post-quantum trackers can verify what is live today and what remains classical during the hybrid phase.

## Network & Token Summary

| Parameter | Value |
| --- | --- |
| Network | QOM Mainnet (`qom_33303-1`, EVM Chain ID `33303`) |
| License | Apache-2.0 (`LICENSE`, `NOTICE`) |
| Native token | QOMX (18 decimals, base denom `aqomx`) |
| Supply & emissions | `200,000,000 QOMX` fixed supply, `0%` inflation, `0%` burn |
| Fee distribution | `98%` to validators and delegators, `2%` to the on-chain community pool |
| Latest release | [`qom-v1.2.1`](https://github.com/qom-chain/qom/releases/tag/qom-v1.2.1) (Hardening v4 activates at block `615,000`, est. `2026-12-25 04:48 UTC`) |
| Public EVM JSON-RPC | `https://rpc.qomx.io` |
| Block Explorer | `https://scan.qomx.io` |
| Quantum Vault UI | `https://vault.qomx.io` |
| Validator & Governance Portal | `https://validator.qomx.io` |

## What Is Post-Quantum Live Today (and Honest Caveats)

### 1. Validator Consensus — Mandatory ML-DSA-87 Vote Extensions
- Every active validator signs its consensus vote extensions with **ML-DSA-87 (NIST FIPS 204)** from Block 1.
- Implementation: `x/pqauth` and round-aware vote extensions documented in [`docs/voteext-round-aware-cutover.md`](docs/voteext-round-aware-cutover.md).
- **Caveat:** QOM is hybrid by design. CometBFT **Ed25519** block finality remains in place alongside ML-DSA-87 vote extensions. Retiring Ed25519 consensus signing is a later roadmap stage, not live today.

### 2. User Accounts — Opt-In ML-DSA-87 Authorization via Quantum Vault (`0x0402`)
- Active since the `v1.1.0-quantum-vault` upgrade at mainnet block `266,600`.
- **Precompile address:** `0x0000000000000000000000000000000000000402`
- **Source & ABI:** [`precompiles/pq/pqauth/IPqauth.sol`](precompiles/pq/pqauth/IPqauth.sol), [`precompiles/pq/pqauth/`](precompiles/pq/pqauth/), and [`x/pqauth/`](x/pqauth/).
- Any account can register an ML-DSA-87 public key (`register` / `registerAndOpenWindow`) and seal its EVM execution behind ML-DSA-87-signed windows (`openEVMWindow`, `openEVMWindowCapped`, `openEVMWindowSession`, `closeEVMWindow`) and key rotation (`rotate`).
- **Caveat:** Accounts use standard **secp256k1** by default so MetaMask and standard EVM tooling work out of the box. ML-DSA-87 account protection via `0x0402` is **opt-in** per account.

### 3. On-Chain ML-DSA-87 Verification Precompile (`0x0401`)
- **Precompile address:** `0x0000000000000000000000000000000000000401`
- **Source:** [`precompiles/pq/dilithium/`](precompiles/pq/dilithium/)
- Exposes native ML-DSA-87 (FIPS 204) signature verification to EVM smart contracts (used on mainnet by post-quantum smart-contract multisigs and tools).

## Independent Verification Steps

### Verify EVM Chain ID (`33303` / `0x8217`)
```bash
curl -s -X POST https://rpc.qomx.io \
  -H 'Content-Type: application/json' \
  --data '{"jsonrpc":"2.0","method":"eth_chainId","params":[],"id":1}'
```
Expected result: `{"jsonrpc":"2.0","id":1,"result":"0x8217"}`

### Verify a Live ML-DSA-87 Registered Account on `0x0402`
Selector `0xc3c5a547` is `isRegistered(address)` from `IPqauth.sol`. Querying a public registered Quantum Vault address (`0x19eb58de0f919f3945e4Ccf6705d702d6BFbC039`) returns `true` (`0x...01`), while an unregistered address (`0x0000...0000`) returns `false` (`0x...00`):

```bash
curl -s -X POST https://rpc.qomx.io \
  -H 'Content-Type: application/json' \
  --data '{"jsonrpc":"2.0","method":"eth_call","params":[{"to":"0x0000000000000000000000000000000000000402","data":"0xc3c5a54700000000000000000000000019eb58de0f919f3945e4ccf6705d702d6bfbc039"},"latest"],"id":1}'
```
You can also call `pubkey(address)` and `windowOpenUntil(address)` on `0x0000000000000000000000000000000000000402` to inspect the 2,592-byte ML-DSA-87 public key and current EVM window expiry height, or inspect `Registered` / `WindowOpened` / `WindowClosed` logs on [`https://scan.qomx.io`](https://scan.qomx.io).

### Verify Validator ML-DSA-87 Vote Extensions
Sync a mainnet full node using [`docs/mainnet.md`](docs/mainnet.md) and the reproducible release recipe in [`docs/validator-join.md`](docs/validator-join.md), then inspect committed block vote extensions (`extended_commit`) and `x/pqauth` validator key registrations via the node's local CometBFT RPC / `evmd query pqauth` commands.
