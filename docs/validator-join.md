# Run a QOM validator

This guide takes a new operator from an empty Linux server to an active,
signing validator on QOM mainnet (`qom_33303-1`). The binary for each
step is named in section 3. Run the steps in order.

QOM is the network (Quantum Operating Machine). QOMX is its token. QOM is a
hybrid post-quantum chain: accounts and wallets use standard secp256k1 keys,
so MetaMask and other Ethereum tooling work unchanged, and accounts and
validators can add an ML-DSA-87 (FIPS 204, Dilithium) key on top. The
network is built to move to full post-quantum signing as wallets support it.

Every validator signs with two keys:

- an **Ed25519 consensus key** (`priv_validator_key.json`), used by CometBFT
  for votes and proposals, and
- an **ML-DSA-87 validator key** (`mldsa_priv_validator_key.json`), which
  signs every vote extension. The other validators check that signature
  against the ML-DSA-87 public key registered on chain for your consensus
  address.

A validator must have its ML-DSA-87 key registered on chain **before** it
gets voting power. The join step in section 9 creates the validator and
registers the key in one transaction.

## Contents

1. [Network reference](#1-network-reference)
2. [Server requirements](#2-server-requirements)
3. [Build the release binary](#3-build-the-release-binary)
4. [Initialize and configure the node](#4-initialize-and-configure-the-node)
5. [Run the node with systemd](#5-run-the-node-with-systemd)
6. [Sync to the chain tip](#6-sync-to-the-chain-tip)
7. [Securing your keys](#7-securing-your-keys)
8. [Fund the operator account](#8-fund-the-operator-account)
9. [Join the validator set (one transaction)](#9-join-the-validator-set-one-transaction)
10. [Verify that you are signing](#10-verify-that-you-are-signing)
11. [Recover a validator jailed for a missing ML-DSA key](#11-recover-a-validator-jailed-for-a-missing-ml-dsa-key)
12. [Downtime, double signing, and unjailing](#12-downtime-double-signing-and-unjailing)
13. [Post-quantum registration for the operator account (optional)](#13-post-quantum-registration-for-the-operator-account-optional)
14. [Day-to-day operation and upgrades](#14-day-to-day-operation-and-upgrades)
15. [Troubleshooting](#15-troubleshooting)

## 1. Network reference

All values below were read from live mainnet.

| Item | Value |
| --- | --- |
| Cosmos chain ID (`--chain-id`) | `qom_33303-1` |
| EVM chain ID (MetaMask) | `33303` |
| Token | QOMX, 18 decimals |
| Base denom | `aqomx` (1 QOMX = 10^18 aqomx) |
| Minimum gas price | `47619047619048aqomx` |
| Block time | about 5 seconds |
| Genesis file | [`evmd/qom_33303-1-genesis.json`](../evmd/qom_33303-1-genesis.json) |
| Genesis SHA-256 | `51f77bb2646e5a768562e5827c50b2416726c9a6a6249772e9baa5d27644a1bd` |
| Persistent peer | `25c9967d869feb5340d85c01cfa16ff1d1591632@p2p.qomx.io:26656` |
| Public EVM JSON-RPC | `https://rpc.qomx.io` |
| Explorer | `https://scan.qomx.io` |
| Address prefixes | `cosmos` (accounts), `cosmosvaloper` (operators), `cosmosvalcons` (consensus) |

Staking and slashing parameters:

| Parameter | Value |
| --- | --- |
| Bond denom | `aqomx` |
| Max validators | 100 |
| Unbonding time | 14 days (`336h`) |
| Minimum commission rate | 0 |
| Voting power | 1 per whole QOMX bonded |
| `signed_blocks_window` | 100 blocks |
| `min_signed_per_window` | 0.5 |
| Downtime penalty | jailed for 10 minutes, 1% of bonded stake slashed |
| Double-sign penalty | 5% of bonded stake slashed, validator tombstoned (permanently jailed) |
| Inflation | 0 (rewards come from transaction fees) |
| Community tax | 2% |

Governance parameters:

| Parameter | Value |
| --- | --- |
| Minimum deposit | 1 QOMX (`1000000000000000000` aqomx) |
| Expedited minimum deposit | 5 QOMX (`5000000000000000000` aqomx) |
| Deposit period | 48 hours |
| Voting period | 48 hours (expedited: 24 hours) |
| Quorum | 33.4% |
| Pass threshold | 50% (expedited: 66.7%) |
| Veto threshold | 33.4% |

With 5-second blocks, missing more than 50 of the last 100 blocks (about
4 minutes offline) jails you. Plan every restart and upgrade to take well
under that.

## 2. Server requirements

| | Minimum | Recommended |
| --- | --- | --- |
| CPU | 4 x86_64 cores | 8 cores |
| RAM | 8 GB | 16 GB |
| Disk | 200 GB SSD | 500 GB NVMe SSD |
| Network | 100 Mbit/s, static public IP | 1 Gbit/s |
| OS | 64-bit Linux (x86_64) | Debian 13 or Ubuntu 24.04 LTS or newer |

The node stores about 20 KB per block today, roughly 130 GB a year at
5-second blocks. Leave headroom for growth and for traffic spikes.

The published release binaries need glibc 2.38 or newer at runtime, the
same requirement for v1.0.3, v1.1.0 and v1.2.0. Debian 13 and Ubuntu 24.04
meet it (Ubuntu 24.04 has glibc 2.39). Ubuntu 22.04 and Debian 12 do not,
and the binary will not start there.

Ports:

| Port | Service | Exposure |
| --- | --- | --- |
| 26656/tcp | CometBFT P2P | open to the internet |
| 26657/tcp | CometBFT RPC | localhost only |
| 9090/tcp | gRPC | localhost only |
| 1317/tcp | REST API (off by default) | localhost only |
| 8545, 8546/tcp | EVM JSON-RPC and WebSocket (off by default) | localhost only on a validator |
| 26660/tcp | Prometheus metrics (off by default) | your monitoring network only |

Open only P2P to the internet. With `ufw`:

```bash
sudo ufw allow 22/tcp
sudo ufw allow 26656/tcp
sudo ufw enable
```

Do not serve public RPC from a validator. Run a separate full node for
that.

Create a dedicated, unprivileged user to run the node. Run this from your
admin account (the account that can use `sudo`):

```bash
sudo adduser --disabled-password --gecos "" qom
```

The `qom` user has no password and cannot use `sudo`. Keep two shells
open for the rest of this guide:

- an **admin shell** (your own account) for every command that starts
  with `sudo`, and for `journalctl`;
- a **`qom` shell**, opened with `sudo -iu qom`, for every other command.

Each code block below says which shell to use.

## 3. Build the release binary

Every validator must run the same release. Mainnet nodes start only with
the release binary; see "Why the release binary matters" below.

| Release | Tag | Use it | SHA-256 of `evmd` |
| --- | --- | --- | --- |
| v1.0.3 | `qom-v1.0.3` | from genesis until height 266600 (`v1.1.0-quantum-vault`) | `dc9ecf84ffe647582fb0faf0c012144860cfd3e5e719fdd70fe89f1cecdf4dae` |
| v1.1.0 | `qom-v1.1.0` | historical, from height 266600 until height 507600. A new node does not run it. Do not run it at or after 507600. | `b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779` |
| v1.2.0 | `qom-v1.2.0-hardening-v3.1` | **current release**, from height 266600 onward, including across height 507600. Commit `1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc`. | `7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969` |

v1.0.3 and v1.1.0 share the toolchain in section 3.1. v1.2.0 does not:
its hash comes from the recipe in section 3.2 (Go 1.27.3, a different
module-cache path, and no `strip`).

The `v1.1.0-quantum-vault` upgrade ran at height 266600 on 2026-12-03 at
21:00 UTC. v1.2.0 is the current release. It is a binary swap on top of
v1.1.0: there is no second governance proposal and no halt at its
activation block. Consensus fixes switch on at block **507600**, expected
around 15:00 UTC on Friday 2026-12-18. If blocks run faster, that can be
as early as about 11:00 UTC. Below 507600, v1.2.0 produces the same state
as v1.1.0. v1.2.0 also carries the `v1.1.0-quantum-vault` upgrade handler,
so a node that is catching up swaps straight from v1.0.3 to v1.2.0 at
height 266600 and does not stop on v1.1.0 in between.

Mainnet does not publish state-sync snapshots. Syncing from genesis is
the default (section 14.1):

1. Start on **v1.0.3**. The node replays from block 1 and halts at height
   266600 with `UPGRADE "v1.1.0-quantum-vault" NEEDED`.
2. Swap straight to **v1.2.0** (`qom-v1.2.0-hardening-v3.1`) and start
   again.
3. The same v1.2.0 binary crosses height 507600. That height needs no
   second swap and no halt.

A snapshot taken at or after height 266600, including one taken after
507600, starts on **v1.2.0** directly.

Do not start v1.2.0 or v1.1.0 from genesis. Both carry the
`v1.1.0-quantum-vault` handler, so both stop with
`BINARY UPDATED BEFORE TRIGGER` while replaying the blocks before height
266600.

### 3.1 Toolchain for v1.0.3 and v1.1.0

This environment reproduces the v1.0.3 SHA-256, and the historical v1.1.0
SHA-256 in section 3.5. It does not reproduce v1.2.0. Get the current
release in section 3.2.

The v1.0.3 and v1.1.0 SHA-256 values can only be reproduced on Debian 13
(x86_64) with `gcc-14` 14.2.0-19, `binutils` 2.44-3 and `libc6-dev`
2.41-12+deb13u5. On Ubuntu or any other system, a native build of those
tags gives a different hash (for example Ubuntu 26.04, with gcc 15.2,
glibc 2.43 and binutils 2.46). For v1.1.0 on those systems, build in the
pinned Debian 13 container in section 3.5.1. v1.0.3 follows section 3.3
on Debian 13.

Install the build tools (Debian 13). Admin shell:

```bash
sudo apt-get update
sudo apt-get install -y build-essential git curl jq patch python3 gnupg
```

Install Go 1.26.11. Any Go 1.21 or newer can fetch the exact toolchain by
itself when `GOTOOLCHAIN` is set. Without a system Go, install 1.26.11 from
go.dev and check the archive: the SHA-256 below is the one go.dev publishes
for `go1.26.11.linux-amd64.tar.gz`. Admin shell:

```bash
cd /tmp
curl -fsSLO https://go.dev/dl/go1.26.11.linux-amd64.tar.gz
echo "9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec  go1.26.11.linux-amd64.tar.gz" | sha256sum -c -
sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go1.26.11.linux-amd64.tar.gz
```

Set the build environment. These values are part of the v1.0.3 and v1.1.0
release recipe.
`qom` shell (from here to the end of the build):

```bash
export PATH=/usr/local/go/bin:$PATH
export GOTOOLCHAIN=go1.26.11
export CGO_ENABLED=1
export GOMODCACHE=/var/tmp/qom-gomodcache
export GOFLAGS=
go version
# go version go1.26.11 linux/amd64
```

`go.mod` declares `go 1.26.6`, the minimum Go version required by
Cosmos SDK v0.54.5. The release is built with the Go 1.26.11 toolchain set
by `GOTOOLCHAIN`.

**`GOMODCACHE` must be exactly `/var/tmp/qom-gomodcache`.** One dependency
(the gnark-crypto assembly files) records the module-cache path in the
binary, and `-trimpath` does not remove it. A build with any other path
works the same on chain but has a different SHA-256 (for example
`4a7565cf…` for v1.1.0), so it fails the hash check in section 3.3 or 3.5.
v1.2.0 uses a different path, `/home/box/go/pkg/mod`, and only inside the
container in section 3.2.2. Use no `-tags`
and no `-ldflags`, and always pass `-trimpath -buildvcs=false`. Without
`-buildvcs=false` the binary carries a version-control stamp and its hash
differs.

Start from an empty module cache. If you have built before, clear it with
Go's own command (with `GOMODCACHE` still set as above):

```bash
go clean -modcache
```

Do not use a plain `rm -rf` on the cache. Go stores module files
read-only, so `rm` fails part way. If you must delete it by hand, make it
writable first: `chmod -R u+w /var/tmp/qom-gomodcache && rm -rf /var/tmp/qom-gomodcache`.

The build needs several GB of temporary space. If `/tmp` is a small tmpfs,
run `export TMPDIR=$HOME/tmp && mkdir -p $TMPDIR` first.

### 3.2 Get v1.2.0 (current release)

v1.2.0 is tag `qom-v1.2.0-hardening-v3.1`. Either download the prebuilt
release asset (section 3.2.1) or reproduce it from that tag (section 3.2.2).
Both must hash to:

```text
7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
```

| Item | Value |
| --- | --- |
| Chain ID | `qom_33303-1` |
| Tag | `qom-v1.2.0-hardening-v3.1` |
| Tag object | `e2ce0882807194aab5759e381e52335e2b434054` |
| Commit | `1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc` (parent `3db02f2b`, tag `qom-v1.1.0`) |
| Tree | `60ba9a06fbd2769ac1749cd4e39b7f1e818202fe` |
| Prebuilt asset | `evmd-v1.2.0-hardening-v3-linux-amd64` |
| Activation block | 507600 |

The binary needs glibc 2.38 or newer at runtime (section 2). Do not
`strip` it, do not pass `-ldflags`, and do not build it on the host. A
test build on stock Ubuntu 24.04 (gcc 13.3.0, glibc 2.39), with the same
Go version, flags and `GOMODCACHE`, produced a different SHA-256
(`adc6c8ae…`). The source was the same; only the C toolchain differed.
A binary built with a devnet activation-height override refuses to start
on `qom_33303-1`.

Do not run `scripts/prepare-evmd-build.sh` for v1.2.0. As with v1.1.0, the
patched CometBFT and Cosmos SDK are already in `third_party/`.

#### 3.2.1 Prebuilt binary

Download the asset and `SHA256SUMS` from the GitHub release. `qom` shell:

```bash
mkdir -p ~/qom-build && cd ~/qom-build
curl -fsSLO https://github.com/qom-chain/qom/releases/download/qom-v1.2.0-hardening-v3.1/evmd-v1.2.0-hardening-v3-linux-amd64
curl -fsSLO https://github.com/qom-chain/qom/releases/download/qom-v1.2.0-hardening-v3.1/SHA256SUMS
sha256sum -c SHA256SUMS
```

`sha256sum -c` must print `evmd-v1.2.0-hardening-v3-linux-amd64: OK`. The
sum file lists `7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969`.
Install that file as in section 3.4.

#### 3.2.2 Reproducible build

The hash depends on the whole build environment. Follow this recipe
exactly:

- Use a fresh container every time (`docker run --rm`). Do not reuse a
  container.
- Do not mount or reuse a Go module cache, a Go build cache, or any host
  directory except the source tree and the CA bundle below.
- Toolchain pins: Debian 13 image pinned by digest, apt pinned to the
  snapshot.debian.org timestamp `20261215T000000Z` (main and security),
  and these package versions: gcc 14.2.0-19, binutils 2.44-3, libc6 and
  libc6-dev 2.41-12+deb13u6, linux-libc-dev 6.12.121-1. The binary contains
  C code (secp256k1, zstd, hid), so any toolchain change changes the hash.
- `GOMODCACHE` must be exactly `/home/box/go/pkg/mod`. A dependency's
  assembly (gnark-crypto) embeds the module-cache path, and `-trimpath`
  does not strip it. That path is only a directory name inside the
  container. You do not need a user of that name on the host.
- Stop if `dpkg-query` prints versions other than the ones below.

This recipe, run in a fresh container from a clean checkout of the tag,
produces `7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969`.
Admin shell (or a user that may run containers). `podman` works in place
of `docker`. If a Podman image comes up with empty system directories
such as `/tmp` missing, add `--storage-driver vfs`.

1. Clone the tag and check the commit and the tree. `qom` shell, or the
   same user that will run the container:

   ```bash
   mkdir -p ~/qom-build && cd ~/qom-build
   git clone --no-checkout https://github.com/qom-chain/qom.git qom-v1.2.0
   cd qom-v1.2.0
   git checkout qom-v1.2.0-hardening-v3.1
   git rev-parse HEAD
   # 1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc
   git rev-parse 'HEAD^{tree}'
   # 60ba9a06fbd2769ac1749cd4e39b7f1e818202fe
   git status --porcelain
   # must print nothing
   ```

   `git rev-parse qom-v1.2.0-hardening-v3.1` (the tag object, not
   `HEAD`) prints `e2ce0882807194aab5759e381e52335e2b434054`.

2. Set `GO_SHA` to the SHA-256 of `go1.27.3.linux-amd64.tar.gz` as listed
   on <https://go.dev/dl/>. Then, from the repository root (the
   `qom-v1.2.0` directory), run the build. The host CA bundle is mounted
   read-only so apt can reach snapshot.debian.org over HTTPS. On
   Fedora or RHEL hosts, use `/etc/pki/tls/certs/ca-bundle.crt` instead of
   `/etc/ssl/certs/ca-certificates.crt`.

   ```bash
   GO_SHA='<sha256 from go.dev/dl for go1.27.3.linux-amd64.tar.gz>'
   sudo docker run --rm -e GO_SHA="$GO_SHA" \
     -v /etc/ssl/certs/ca-certificates.crt:/host-ca.crt:ro \
     -v "$PWD":/src -w /src \
     docker.io/library/debian@sha256:1c2fd3096624441883bc13fd646c376664b3ee8a990fde0f6246e567349512e9 \
     bash -c '
   set -e
   rm -f /etc/apt/sources.list.d/debian.sources
   printf '\''%s\n'\'' \
     '\''Types: deb'\'' \
     '\''URIs: https://snapshot.debian.org/archive/debian/20261215T000000Z'\'' \
     '\''Suites: trixie trixie-updates'\'' \
     '\''Components: main'\'' \
     '\''Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg'\'' \
     '\''Check-Valid-Until: no'\'' \
     '\'''\'' \
     '\''Types: deb'\'' \
     '\''URIs: https://snapshot.debian.org/archive/debian-security/20261215T000000Z'\'' \
     '\''Suites: trixie-security'\'' \
     '\''Components: main'\'' \
     '\''Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg'\'' \
     '\''Check-Valid-Until: no'\'' > /etc/apt/sources.list.d/snapshot.sources
   APT="apt-get -o Acquire::https::CaInfo=/host-ca.crt"
   $APT update
   $APT install -y --no-install-recommends ca-certificates curl \
     gcc=4:14.2.0-1 gcc-14=14.2.0-19 binutils=2.44-3 \
     libc6=2.41-12+deb13u6 libc6-dev=2.41-12+deb13u6 libc-dev-bin=2.41-12+deb13u6 \
     linux-libc-dev=6.12.121-1
   dpkg-query -W gcc-14 binutils libc6 libc6-dev linux-libc-dev
   # expect: 14.2.0-19, 2.44-3, 2.41-12+deb13u6, 2.41-12+deb13u6, 6.12.121-1 (stop if different)
   curl -fsSLo /tmp/go.tgz https://go.dev/dl/go1.27.3.linux-amd64.tar.gz
   echo "$GO_SHA  /tmp/go.tgz" | sha256sum -c -
   tar -C /usr/local -xzf /tmp/go.tgz
   export PATH=/usr/local/go/bin:$PATH GOMODCACHE=/home/box/go/pkg/mod GOTOOLCHAIN=local \
          CGO_ENABLED=1 GOAMD64=v1 GOOS=linux GOARCH=amd64 GOFLAGS=
   gcc --version | head -1
   # expect: gcc (Debian 14.2.0-19) 14.2.0
   go version
   # expect: go version go1.27.3 linux/amd64
   cd evmd && go build -trimpath -buildvcs=false -o evmd ./cmd/evmd
   sha256sum evmd
   '
   ```

3. The binary is `evmd/evmd` in the clone. Check it again on the host:

   ```bash
   sha256sum evmd/evmd
   # 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969  evmd/evmd
   ```

If the SHA-256 differs, do not install that binary. Use the prebuilt
asset in section 3.2.1. Keep the `dpkg-query` line, `go version`, the
image digest and the hash you got if you need to compare the build with
the recipe.

### 3.3 Build v1.0.3 (from genesis until height 266600)

A node syncing from genesis runs this binary until it halts at height
266600, then swaps to v1.2.0 (section 14.1). That swap does not use
v1.1.0. Use the environment from section 3.1. `qom` shell:

```bash
mkdir -p ~/qom-build && cd ~/qom-build
git clone https://github.com/qom-chain/qom.git
cd qom
git checkout qom-v1.0.3
```

The v1.0.3 release uses CometBFT v0.39.4 and Cosmos SDK v0.54.5 with small
patches that live in this repository (`scripts/cometbft-voteext.patch`,
`scripts/cosmos-sdk-v0.54.5-clifix.patch` and
`scripts/cosmos-sdk-v0.54.5-keepers.patch`). This script downloads the
upstream modules through the Go module proxy, which checks them against
`go.sum`, applies the patches into `../src-voteext/`, and points
`evmd/go.mod` at them:

```bash
sh scripts/prepare-evmd-build.sh
```

Keep the `../src-voteext/` directory name. It is recorded in the binary.

Build, strip, and restore `go.mod`:

```bash
cd evmd
go build -trimpath -buildvcs=false -o build/evmd ./cmd/evmd
strip build/evmd
git checkout -- go.mod go.sum
sha256sum build/evmd
```

The SHA-256 must be `dc9ecf84ffe647582fb0faf0c012144860cfd3e5e719fdd70fe89f1cecdf4dae`.

### 3.4 Install the binary

Which file you install depends on how the node will sync (section 14.1).
Admin shell. `evmd version` prints an empty version string for these
releases. Use the SHA-256 to identify the binary.

**From genesis (the default).** Install v1.0.3 as `/usr/local/bin/evmd`
and leave it there until the node halts at height 266600. Then swap in
v1.2.0. Have the v1.2.0 binary installed beside it before the halt, so
the swap is a copy:

```bash
sudo install -m 0755 /home/qom/qom-build/qom/evmd/build/evmd /usr/local/bin/evmd
sudo cp /usr/local/bin/evmd /usr/local/bin/evmd-v1.0.3
sha256sum /usr/local/bin/evmd
# dc9ecf84ffe647582fb0faf0c012144860cfd3e5e719fdd70fe89f1cecdf4dae
sudo install -m 0755 /home/qom/qom-build/qom-v1.2.0/evmd/evmd /usr/local/bin/evmd-v1.2.0
# prebuilt asset instead of the line above:
# sudo install -m 0755 /home/qom/qom-build/evmd-v1.2.0-hardening-v3-linux-amd64 /usr/local/bin/evmd-v1.2.0
sha256sum /usr/local/bin/evmd-v1.2.0
# 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
/usr/local/bin/evmd version --long | grep -E '^(cosmos_sdk_version|go):'
# cosmos_sdk_version: v0.54.5
# go: go version go1.26.11 linux/amd64
```

**From a snapshot at or after height 266600, including after 507600.**
Install v1.2.0 as `/usr/local/bin/evmd` and start on it. There is no
v1.0.3 phase and no halt at 266600.

```bash
sudo install -m 0755 /home/qom/qom-build/qom-v1.2.0/evmd/evmd /usr/local/bin/evmd
sha256sum /usr/local/bin/evmd
# 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
evmd version --long | grep -E '^(cosmos_sdk_version|go):'
# cosmos_sdk_version: v0.54.5
# go: go version go1.27.3 linux/amd64
```

The v1.2.0 binary needs glibc 2.38 or newer (section 2).

### 3.5 Build v1.1.0 (historical)

v1.1.0 is the binary operators ran from height 266600 until they swapped
to v1.2.0. A new node does not build it and does not run it. At or after
height 507600 it stops with an app-hash mismatch (section 14.2). The
recipe is kept so an operator can still check a backup copy, or roll
back to it before block 507600.

Run these commands in the same `qom` shell where you set the section 3.1
environment (all of its `export` lines, including
`GOMODCACHE=/var/tmp/qom-gomodcache`). Without that environment the
SHA-256 differs.

```bash
mkdir -p ~/qom-build && cd ~/qom-build
git clone https://github.com/qom-chain/qom.git qom-v1.1.0
cd qom-v1.1.0
git checkout qom-v1.1.0
cd evmd
go build -trimpath -buildvcs=false -o build/evmd ./cmd/evmd
strip build/evmd
git status --porcelain
sha256sum build/evmd
```

`git status --porcelain` must print nothing. The SHA-256 must be:

```text
b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779
```

Do **not** run `scripts/prepare-evmd-build.sh` for v1.1.0. The patched
CometBFT and Cosmos SDK are in `third_party/` and `evmd/go.mod` already
points at them, so the source tree builds as it is. `third_party/` holds
exactly the code that the script produced for v1.0.3.

This hash is reproduced only on Debian 13 (x86_64) with `gcc-14`
14.2.0-19, `binutils` 2.44-3 and `libc6-dev` 2.41-12+deb13u5. A different
C compiler, C library or `strip` version gives a different hash, even from
the same source. A native Ubuntu build never matches. On Ubuntu or any
other system, use the container in section 3.5.1.

#### 3.5.1 Build v1.1.0 in the pinned Debian 13 container

This builds v1.1.0 inside a Debian 13 image pinned by digest, with the
package versions above, Go 1.26.11 from go.dev (archive SHA-256 checked)
and `GOMODCACHE=/var/tmp/qom-gomodcache`. It needs Docker or Podman.
Admin shell (or a user that may run containers):

1. Clone the tag and check the commit:

   ```bash
   git clone --branch qom-v1.1.0 https://github.com/qom-chain/qom qom-v1.1.0 && cd qom-v1.1.0
   git rev-parse HEAD
   # 3db02f2bd150df38f869aaf0e5e8cd0d0082da5c
   ```

2. From the repository root (the `qom-v1.1.0` directory), run the build.
   `podman run` works in place of `sudo docker run`:

   ```bash
   sudo docker run --rm -v "$PWD":/src -w /src/evmd \
     docker.io/library/debian@sha256:3cda3ca472ce45507a5109c6a3907093e24d9ae67d55954c9a07a45665dafba2 \
     bash -euo pipefail -c '
   apt-get update -qq
   apt-get install -y -qq gcc=4:14.2.0-1 gcc-14=14.2.0-19 binutils=2.44-3 libc6-dev=2.41-12+deb13u5 g++ make curl ca-certificates git >/dev/null
   curl -sSLo /tmp/go.tgz https://go.dev/dl/go1.26.11.linux-amd64.tar.gz
   echo "9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec  /tmp/go.tgz" | sha256sum -c -
   tar -C /usr/local -xzf /tmp/go.tgz
   export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local CGO_ENABLED=1 GOFLAGS= GOAMD64=v1 GOMODCACHE=/var/tmp/qom-gomodcache
   go build -trimpath -buildvcs=false -o build/evmd ./cmd/evmd
   strip build/evmd
   sha256sum build/evmd'
   ```

3. The binary is `evmd/build/evmd` in the clone. The last line must print
   `b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779`.

Notes:

- Only the source tree is mounted into the container. The Go module cache
  (`/var/tmp/qom-gomodcache`) exists only inside the container; no host
  directory is bind-mounted for it, and the host's module cache is not used
  or changed.
- Rootless Podman can leave an empty file named `oom` in the directory it
  runs from, so `git status --porcelain` may print `?? oom`. It does not
  affect the hash and can be deleted.
- If `apt-get` reports that a version is not found, Debian has published
  a newer point release. Do not remove the version pins.

### Why the release binary matters

- **Vote extensions.** The patched CometBFT passes the vote round and type
  to the application, and validators sign their ML-DSA-87 vote extension
  over them. A binary built against stock CometBFT does not compile, and
  a validator set that mixes patched and stock nodes stops at the first
  round above 0.
- **Activation heights.** Protocol rule changes switch on at fixed block
  heights. v1.0.3 has three built-in heights: 33000, 34000 and 40000.
  v1.1.0 and v1.2.0 also carry the upgrade handler for plan
  `v1.1.0-quantum-vault`, which ran at height 266600 (section 14.1).
  v1.2.0 switches its consensus fixes on at height 507600, with no halt
  (section 14.2). Below 507600, v1.2.0 produces the same state as v1.1.0.
  On chain
  `qom_33303-1`, the node refuses to start if a binary's built-in heights
  differ from the release values. Never build a mainnet binary with `-X`
  linker overrides.
- **Same state machine everywhere.** Every validator must run the same
  release for the current height. A node on the wrong release computes a
  different state and stops with an app hash error. From block 507600
  that release is v1.2.0.

## 4. Initialize and configure the node

Sections 4, 6, 7, 8, 9 and 10 use the `qom` shell unless a command starts
with `sudo`.

```bash
export QOM_HOME=$HOME/.qom
export CHAIN_ID=qom_33303-1
export MONIKER="your-validator-name"

evmd init "$MONIKER" --chain-id "$CHAIN_ID" --home "$QOM_HOME"
```

`init` writes `config/priv_validator_key.json` (your Ed25519 consensus key)
and `config/node_key.json` (your P2P identity). Back them up in section 7.

Install the mainnet genesis and check it:

```bash
curl -fsSL https://raw.githubusercontent.com/qom-chain/qom/qom-v1.0.3/evmd/qom_33303-1-genesis.json \
  -o "$QOM_HOME/config/genesis.json"
echo "51f77bb2646e5a768562e5827c50b2416726c9a6a6249772e9baa5d27644a1bd  $QOM_HOME/config/genesis.json" | sha256sum -c -
evmd genesis validate --home "$QOM_HOME"
```

The genesis file is also in the source tree at
`evmd/qom_33303-1-genesis.json`.

Apply the mainnet settings. `init` writes generic defaults (a test EVM
chain ID, a zero gas price, the `flood` mempool), and these commands
replace them:

```bash
# app.toml
evmd config set app minimum-gas-prices 47619047619048aqomx --home "$QOM_HOME"
evmd config set app evm.evm-chain-id 33303 --home "$QOM_HOME"

# config.toml (-s skips a check that does not apply to config.toml)
evmd config set config mempool.type app -s --home "$QOM_HOME"
evmd config set config p2p.persistent_peers "25c9967d869feb5340d85c01cfa16ff1d1591632@p2p.qomx.io:26656" -s --home "$QOM_HOME"
evmd config set config p2p.external_address "YOUR_PUBLIC_IP:26656" -s --home "$QOM_HOME"
evmd config set config consensus.timeout_commit 5s -s --home "$QOM_HOME"

# client.toml, the defaults for evmd query and tx commands
evmd config set client chain-id "$CHAIN_ID" --home "$QOM_HOME"
evmd config set client keyring-backend file --home "$QOM_HOME"
```

Replace `YOUR_PUBLIC_IP` with your server's public IP or DNS name.

Check the result:

```bash
grep -E '^(minimum-gas-prices|evm-chain-id)' "$QOM_HOME/config/app.toml"
grep -E '^(type|persistent_peers|external_address|timeout_commit) ' "$QOM_HOME/config/config.toml"
```

Notes on the other defaults:

- EVM JSON-RPC (`[json-rpc] enable`) stays off. A validator does not need it.
- CometBFT RPC listens on `127.0.0.1:26657`, gRPC on `localhost:9090`.
  Keep them local.
- `pruning = "default"` keeps the last 362880 states (about 21 days at
  5-second blocks) and prunes every 10 blocks. That is fine for a
  validator. To use less disk, set `pruning = "custom"`,
  `pruning-keep-recent = "100"` and `pruning-interval = "10"` in
  `app.toml`.
- Mainnet nodes do not publish state-sync snapshots, so a new node syncs
  from genesis. That takes minutes at the current chain size.
- The current release is `qom-v1.2.0-hardening-v3.1`. A new node still
  replays from block 1 on `qom-v1.0.3`, which covers the activation heights
  33000, 34000 and 40000. You do not need v1.0.0 or v1.0.1: they stop at
  block 40000. You do not need to run v1.1.0 at all.
- The `v1.1.0-quantum-vault` upgrade ran at height 266600 on 2026-12-03 at
  21:00 UTC. A new node halts there on v1.0.3 and continues on v1.2.0.
  Crossing height 507600 needs no second swap and no halt. See "Syncing
  from genesis" in section 14.1. A snapshot taken at or after height
  266600, including after 507600, starts on v1.2.0 directly.

## 5. Run the node with systemd

Create `/etc/systemd/system/qom.service`. Admin shell:

```bash
sudo tee /etc/systemd/system/qom.service > /dev/null <<'EOF'
[Unit]
Description=QOM node (evmd, qom_33303-1)
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
User=qom
Group=qom
ExecStartPre=/bin/sh -c 'if pgrep -u qom -x evmd >/dev/null; then echo "refusing to start: evmd already running" >&2; exit 1; fi'
ExecStart=/usr/local/bin/evmd start --home /home/qom/.qom
Restart=on-failure
RestartSec=5
KillSignal=SIGINT
TimeoutStopSec=60
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now qom
```

`ExecStartPre` refuses to start while any other `evmd` process of the `qom`
user is running, which guards against two processes signing with one key on
this host. If you happen to run an `evmd` CLI command at the moment the
service starts, the start is refused and systemd retries after 5 seconds.

Follow the logs. Admin shell:

```bash
sudo journalctl -u qom -f -o cat
```

At startup you should see these lines:

```text
INF upstream fixes activation height height=40000 module=server
INF pqauth validator key guard activation height height=34000 module=server
INF pqauth hardening v2 activation height height=33000 module=server
INF loaded hybrid validator consensus_key=ed25519 mldsa_key=/home/qom/.qom/config/mldsa_priv_validator_key.json module=server
```

A genesis sync prints those lines from v1.0.3. After the swap to v1.2.0
(section 14.1), the same lines are there, plus:

```text
INF hardening v3 / GHSA-qcm4 activation height (H3) height=507600 qcm4_height=507600 devnet_override=false module=server
```

`height=507600` is the release value on `qom_33303-1`. A binary that
would log any other H3 height is not the release binary; the node refuses
to start on this chain when the built-in height differs.

One `ERR failed to initialize rechecker context ... module=RecheckMempool`
line can appear at startup, before the first block is processed. It is
expected and harmless.

On first start, a node with no ML-DSA-87 key on chain writes a new
`config/mldsa_priv_validator_key.json`. That file becomes your validator's
ML-DSA-87 key in section 9.

## 6. Sync to the chain tip

```bash
evmd status --home "$QOM_HOME" | jq '.sync_info | {latest_block_height, catching_up}'
```

A sync from genesis runs on v1.0.3 until height 266600, halts once with
`UPGRADE "v1.1.0-quantum-vault" NEEDED`, and continues on v1.2.0
(section 14.1). It does not halt at height 507600. A node restored from
a snapshot taken at or after height 266600 is already on v1.2.0 and does
not halt at 266600 either.

Wait until `catching_up` is `false` and `latest_block_height` matches the
explorer. Check that you have a peer:

```bash
curl -s localhost:26657/net_info | jq '.result.n_peers'
```

Do not create the validator before the node is fully synced. A validator
that cannot sign gets jailed for downtime.

## 7. Securing your keys

A validator has four secrets. Losing one, or letting someone copy it, can
cost you your stake.

| Secret | Location | What it controls | If lost | If stolen |
| --- | --- | --- | --- | --- |
| Operator account key (eth_secp256k1) | keyring in `$QOM_HOME/keyring-file/`, recoverable from the 24-word mnemonic | your funds, self-delegation, commission, validator settings, unjail | recover from mnemonic | funds and validator control lost |
| Consensus key (Ed25519) | `config/priv_validator_key.json` | block signing | you need a new validator | double-sign risk, slashing, tombstoning |
| ML-DSA-87 validator key | `config/mldsa_priv_validator_key.json` | vote-extension signing | node will not start; you must register a new key (see below) | an attacker could sign extensions for you |
| Node key | `config/node_key.json` | P2P identity (node ID) | a new node ID; peers must update | impersonation of your node ID |

### 7.1 Choose a keyring backend

| Backend | Use |
| --- | --- |
| `file` | Recommended on servers. Keys are encrypted with a passphrase in `$QOM_HOME/keyring-file/`. Every signing command asks for the passphrase. |
| `os` | The OS credential store (Secret Service on Linux desktops, Keychain on macOS). Good on a workstation, usually not available on a headless server. |
| `test` | Unencrypted keys on disk. **Never use `test` on mainnet.** |

This guide uses `--keyring-backend file`. Pick a long, unique passphrase
of at least 8 characters and store it in a password manager.

### 7.2 Create the operator key

```bash
evmd keys add operator --keyring-backend file --home "$QOM_HOME"
```

The command asks for a new keyring passphrase twice, then prints the
address and a **24-word mnemonic**. The key type is `eth_secp256k1` with
coin type 60, so the mnemonic also works in MetaMask and other Ethereum
wallets (path `m/44'/60'/0'/0/0`).

Write the mnemonic on paper, or on a steel backup, and store it offline in
two separate places. Do not photograph it, paste it into chat or email, or
save it on the server. Clear the terminal scrollback after the command:

```bash
clear && printf '\033[3J'
```

To create the key without showing a mnemonic on screen (for example while
screen sharing), add `--no-backup`. Then the encrypted export in 7.4 and
the keyring files are your only backups. A mnemonic is the stronger backup.

Show the operator addresses:

```bash
evmd keys show operator --keyring-backend file --home "$QOM_HOME"
evmd keys show operator -a --keyring-backend file --home "$QOM_HOME"                  # cosmos1...
evmd keys show operator --bech val -a --keyring-backend file --home "$QOM_HOME"       # cosmosvaloper1...
```

The `0x` address of the same key is what MetaMask shows. Convert between
the two forms with:

```bash
evmd keys parse cosmos1...         # "bytes:" is the 0x address without the 0x
evmd keys parse <hex-without-0x>   # prints the cosmos1... and cosmosvaloper1... forms
```

### 7.3 Recover the operator key from the mnemonic

Type the mnemonic at the prompt, so it does not end up in your shell
history:

```bash
evmd keys add operator --recover --keyring-backend file --home "$QOM_HOME"
```

It asks for the mnemonic first, then for the keyring passphrase twice.
Check that `evmd keys show operator -a ...` prints the same `cosmos1...`
address as before.

`--source FILE` reads the mnemonic from a file instead. The file must hold
the 24 words with **no trailing newline**, or the command fails with
`Checksum incorrect`. Shred the file afterwards (`shred -u FILE`).

### 7.4 Encrypted export and import

An armored export is the private key encrypted with a passphrase you pick:

```bash
evmd keys export operator --keyring-backend file --home "$QOM_HOME" > operator.armor
```

It asks `Enter passphrase to encrypt the exported key:` first, then for
the keyring passphrase. The file begins with
`-----BEGIN TENDERMINT PRIVATE KEY-----`.

Import it on another machine:

```bash
evmd keys import operator operator.armor --keyring-backend file --home "$QOM_HOME"
```

It asks for the export passphrase, then for a new keyring passphrase twice.

`evmd keys unsafe-export-eth-key` prints the raw private key in hex for
wallets that cannot use a mnemonic. Avoid it on a server, and never leave
its output on disk.

### 7.5 Back up the node key files

```bash
ls -l "$QOM_HOME/config/priv_validator_key.json" \
      "$QOM_HOME/config/node_key.json" \
      "$QOM_HOME/config/mldsa_priv_validator_key.json"
```

All three must be owned by `qom` with mode `-rw-------` (0600). Fix
ownership and mode with:

```bash
chmod 700 "$QOM_HOME/config"
chmod 600 "$QOM_HOME"/config/{priv_validator_key.json,node_key.json,mldsa_priv_validator_key.json}
```

Make one encrypted archive and copy it off the server, for example to an
encrypted USB drive kept offline:

```bash
tar -C "$QOM_HOME" -czf - \
    config/priv_validator_key.json \
    config/node_key.json \
    config/mldsa_priv_validator_key.json \
  | gpg --symmetric --cipher-algo AES256 -o qom-validator-keys.tar.gz.gpg

# check that the archive opens and lists all three files
gpg -d qom-validator-keys.tar.gz.gpg | tar -tzvf -
```

Copy `qom-validator-keys.tar.gz.gpg` and `operator.armor` off the server
with `scp`, then delete the local copies with `shred -u`. Keep the gpg
passphrase in your password manager, separate from the archive.

Record these public values next to the backup. They let you confirm a
restored backup is the right one:

```bash
evmd comet show-validator --home "$QOM_HOME"       # Ed25519 consensus public key
evmd comet show-address --home "$QOM_HOME"         # cosmosvalcons1...
jq -r .address "$QOM_HOME/config/priv_validator_key.json"   # consensus address, hex
evmd comet show-node-id --home "$QOM_HOME"         # node ID
jq -r .pub_key "$QOM_HOME/config/mldsa_priv_validator_key.json" | base64 -d | sha256sum   # ML-DSA-87 public key fingerprint
```

### 7.6 The ML-DSA-87 validator key

- **How it is made.** On its first start, a node with no ML-DSA-87 key on
  chain for its consensus address writes
  `config/mldsa_priv_validator_key.json` (mode 0600). You can also make one
  yourself before the first start with
  `evmd tx pqauth gen-mldsa-key "$QOM_HOME/config/mldsa_priv_validator_key.json"`.
  The file is JSON with base64 `priv_key` and `pub_key` fields. The public
  key is 2592 bytes.
- **When it becomes binding.** Section 9 registers its public key on chain.
  From then on, the node checks the file against the on-chain key at every
  start. If the file is missing or does not match, `evmd start` stops with
  an error and never writes a replacement.
- **If you lose it after registration.** The node will not start. Restore
  the file from your backup. Without a backup, the only fix is a new key,
  registered with `register-validator-mldsa-key --key-file NEW
  --old-key-file OLD`, which needs the old file. So without a backup of
  the original file, that consensus key cannot be used as a validator
  again: you would have to create a new validator with a new consensus
  key and move your stake. **Back up this file.**
- **Never replace it** on a running validator, and never copy it from
  another validator.

### 7.7 Never run two validators with the same key

If two nodes sign with the same `priv_validator_key.json`, they will
double-sign. The penalty is a 5% slash and a permanent ban (tombstoning).

- Run exactly one `evmd start` with your keys at any time. There is no
  safe "hot standby" that shares the key.
- Keep your backups offline. Do not leave a copy of `$QOM_HOME/config` on
  a second running server.
- `data/priv_validator_state.json` records the last height and round you
  signed. CometBFT refuses to sign at or below it, which protects you
  against double-signing after a restart. Never delete or reset it on a
  live validator.

**Moving a validator to a new server:**

1. Build and verify the binaries on the new server (section 3), then
   initialize and sync it as a full node (sections 4 to 6) with the new
   node's own keys. A sync from genesis starts on v1.0.3 and swaps to
   v1.2.0 at height 266600 (section 14.1). Data copied from a node that
   is already at or past height 266600 starts on v1.2.0.
2. On the old server: `sudo systemctl stop qom && sudo systemctl disable qom`.
   Confirm it is stopped (`pgrep -af "evmd start"` prints nothing), and
   make sure it cannot restart, for example by powering it off.
3. On the new server: `sudo systemctl stop qom`.
4. Copy `priv_validator_key.json`, `mldsa_priv_validator_key.json`, and
   optionally `node_key.json` from the old server into the new
   `$QOM_HOME/config/` (mode 0600). Copy the old
   `data/priv_validator_state.json` over the new one, so the new node
   knows the last height signed. If the old file cannot be copied, wait
   until the chain has moved at least a few blocks past the last height the
   old node signed before you start the new one.
   Optionally, set `consensus.double_sign_check_height` to `10` on the new
   server for this first start
   (`evmd config set config consensus.double_sign_check_height 10 -s --home "$QOM_HOME"`),
   then set it back to `0` once the node is signing. With a value above 0,
   the node checks that many recent blocks at start and refuses to start
   if it finds its own signature there, so every later restart would have
   to wait that many blocks, which counts toward the downtime limit.
5. Start the new node: `sudo systemctl start qom`. Check the startup lines
   in section 5 and that you are signing (section 10).

Every minute the move takes counts toward the downtime limit (about 4
minutes). Have both servers ready before you stop the old one.

### 7.8 Remote signers and hardware keys

This release does not support remote signers (tmkms, Horcrux, or
`priv_validator_laddr`). The node always signs with the local
`priv_validator_key.json` and `mldsa_priv_validator_key.json`. Hardware
wallets were not tested with this release; use the `file` keyring.

## 8. Fund the operator account

Send QOMX to the operator `cosmos1...` address, or to its `0x` form from
MetaMask. You need:

- the self-delegation you want to bond, plus
- about 100 QOMX for fees. At the minimum gas price the join transaction
  costs 33.33 QOMX (52.38 QOMX if the operator account is PQ-registered,
  section 13), an ordinary transaction such as `unjail` or
  `edit-validator` about 5 QOMX, and a hybrid-signed transaction about 20
  to 26 QOMX.

```bash
evmd q bank balances $(evmd keys show operator -a --keyring-backend file --home "$QOM_HOME") --home "$QOM_HOME"
```

## 9. Join the validator set (one transaction)

Create the validator and register its ML-DSA-87 key in **one transaction**.
From block 34000, a validator that would join the active set without a
registered ML-DSA-87 key is jailed in the same block. If you send
`create-validator` on its own, you join jailed and must recover with
section 11. The single transaction below avoids that.

If the operator account has its own ML-DSA-87 key registered (section 13),
sign step 9.4 with `evmd tx pqauth sign` instead of `evmd tx sign`. The
section shows how.

### 9.1 Set variables

```bash
export QOM_HOME=$HOME/.qom
export CHAIN_ID=qom_33303-1
export MONIKER="your-validator-name"
export GAS_PRICES=47619047619048aqomx
export OPERATOR=$(evmd keys show operator -a --keyring-backend file --home "$QOM_HOME")
export CONS_HEX=$(jq -r .address "$QOM_HOME/config/priv_validator_key.json")
echo "$OPERATOR $CONS_HEX"
```

`CONS_HEX` is your 20-byte consensus address in hex. It is the same
address as `evmd comet show-address` (`cosmosvalcons1...`); check with
`evmd keys parse $(evmd comet show-address --home "$QOM_HOME")`, whose
`bytes:` line must equal `CONS_HEX`.

### 9.2 Describe the validator

`amount` is the self-delegation in aqomx. The example bonds 10,000 QOMX.

```bash
cat > validator.json <<EOF
{
  "pubkey": $(evmd comet show-validator --home "$QOM_HOME"),
  "amount": "10000000000000000000000aqomx",
  "moniker": "$MONIKER",
  "identity": "",
  "website": "",
  "security": "",
  "details": "",
  "commission-rate": "0.10",
  "commission-max-rate": "0.20",
  "commission-max-change-rate": "0.01",
  "min-self-delegation": "1"
}
EOF
jq . validator.json
```

- `commission-rate`, `commission-max-rate`, `commission-max-change-rate`:
  the max rate and max daily change can never be changed later. The rate
  itself can change once per 24 hours, by at most the max change rate.
- `min-self-delegation` is in aqomx. If your self-delegation falls below
  it, the validator is jailed.
- `identity` is an optional Keybase ID (16 hex characters).

### 9.3 Build the combined transaction

```bash
# 1) create-validator, with the gas limit and fee for the whole transaction
evmd tx staking create-validator validator.json \
  --from "$OPERATOR" \
  --chain-id "$CHAIN_ID" \
  --gas 700000 \
  --gas-prices "$GAS_PRICES" \
  --generate-only \
  --home "$QOM_HOME" > create-validator.json

# 2) register the ML-DSA-87 key. The key file signs a proof of possession
#    locally. --from must be the key name here (it asks for the keyring passphrase).
evmd tx pqauth register-validator-mldsa-key "$CONS_HEX" \
  --key-file "$QOM_HOME/config/mldsa_priv_validator_key.json" \
  --from operator \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --generate-only \
  --home "$QOM_HOME" > register-key.json

# 3) append the key registration to the create-validator transaction
jq --slurpfile r register-key.json '.body.messages += $r[0].body.messages' \
  create-validator.json > join-unsigned.json

jq '{messages: [.body.messages[]."@type"], fee: .auth_info.fee}' join-unsigned.json
```

The last command must show both messages and a 700000 gas limit:

```json
{
  "messages": [
    "/cosmos.staking.v1beta1.MsgCreateValidator",
    "/cosmos.evm.pqauth.v1.MsgRegisterValidatorMLDSAKey"
  ],
  "fee": {
    "amount": [{ "denom": "aqomx", "amount": "33333333333333600000" }],
    "gas_limit": "700000",
    "payer": "",
    "granter": ""
  }
}
```

That fee is 33.33 QOMX. The combined transaction uses about 600,000 gas,
most of it to verify the ML-DSA-87 proof of possession. Cosmos
transactions on QOM do not refund unused gas, and a transaction that runs
out of gas still pays the full fee and creates nothing, so do not lower
the limit. `--gas auto` cannot be used here, because each message is
generated separately.

### 9.4 Sign and broadcast

```bash
evmd tx sign join-unsigned.json \
  --from operator \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --home "$QOM_HOME" > join-signed.json

evmd tx broadcast join-signed.json --home "$QOM_HOME"
```

`broadcast` returns `code: 0` and a `txhash` once the node accepts the
transaction. That is not inclusion yet. Wait one block, then check the
result:

```bash
evmd q tx <txhash> --home "$QOM_HOME" -o json | jq '{height, code, raw_log, gas_used, gas_wanted}'
```

`code` must be `0`.

## 10. Verify that you are signing

```bash
VALOPER=$(evmd keys show operator --bech val -a --keyring-backend file --home "$QOM_HOME")

evmd q staking validator "$VALOPER" --home "$QOM_HOME" -o json \
  | jq '.validator | {moniker: .description.moniker, status, jailed, tokens}'
```

Expect `"status": "BOND_STATUS_BONDED"` and no `"jailed": true` after the
next block.

Check that the ML-DSA-87 key on chain is the one in your file. The
registration event in your join transaction carries the public key in hex:

```bash
evmd q tx <txhash> --home "$QOM_HOME" -o json \
  | jq -j '.events[] | select(.type=="register_validator_mldsa_key") | .attributes[] | select(.key=="mldsa_pub_key") | .value' \
  | sha256sum
jq -r .pub_key "$QOM_HOME/config/mldsa_priv_validator_key.json" | base64 -d | od -An -v -tx1 | tr -d ' \n' | sha256sum
```

The two fingerprints must be equal. A restart is a second check: once the
key is on chain, `evmd start` refuses to run with a file that does not
match it.

Check your signing record:

```bash
evmd q slashing signing-info "$(evmd comet show-validator --home "$QOM_HOME")" --home "$QOM_HOME" -o json
```

`missed_blocks_counter` should stay at or near 0. The field is left out
of the output while it is 0.

Check that your node is in the active set and voting:

```bash
curl -s localhost:26657/validators | jq --arg a "$CONS_HEX" '.result.validators[] | select(.address==$a)'
```

## 11. Recover a validator jailed for a missing ML-DSA key

If a validator was created without registering its ML-DSA-87 key (for
example with a plain `create-validator`), it is jailed in the block it
would have joined. The jail event looks like this:

```bash
evmd q block-results <height> --home "$QOM_HOME" -o json \
  | jq '.finalize_block_events[] | select(.type=="jail_validator_missing_mldsa_key")'
```

Your stake is not slashed. To recover, register the key first, then
unjail. An `unjail` sent before the key is registered is accepted and
charged, but the validator is jailed again in the same block.

```bash
evmd tx pqauth register-validator-mldsa-key "$CONS_HEX" \
  --key-file "$QOM_HOME/config/mldsa_priv_validator_key.json" \
  --from operator \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --gas auto \
  --gas-prices "$GAS_PRICES" \
  --home "$QOM_HOME"

# wait for the registration to be included (evmd q tx <txhash>), then:
evmd tx slashing unjail \
  --from operator \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --gas auto \
  --gas-prices "$GAS_PRICES" \
  --home "$QOM_HOME"
```

The registration uses about 480,000 gas (about 25 QOMX), the unjail about
92,000 gas (about 5 QOMX). After the unjail is included, the validator
returns to the active set at the end of that block. Verify as in section
10.

## 12. Downtime, double signing, and unjailing

- **Downtime.** Each validator must sign at least 50 of every 100 blocks.
  Below that, it is jailed for 10 minutes and loses 1% of its bonded stake
  (delegators included). After 10 minutes, fix the node and unjail:

  ```bash
  evmd tx slashing unjail --from operator --keyring-backend file \
    --chain-id "$CHAIN_ID" --gas auto --gas-prices "$GAS_PRICES" --home "$QOM_HOME"
  ```

  Unjailing before the 10 minutes are up fails.

- **Double signing.** Signing two different blocks at the same height
  slashes 5% and tombstones the validator: it can never be unjailed. Its
  delegators must redelegate. See 7.7.

- **Missing ML-DSA key.** See section 11. There is no slash.

## 13. Post-quantum registration for the operator account (optional)

Section 9 registers the **validator's** ML-DSA-87 key, which every
validator needs. Your **operator account** can also add its own
ML-DSA-87 key. This is optional. It makes the account hybrid: every Cosmos
transaction from it must carry both a secp256k1 and an ML-DSA-87
signature, and EVM transactions (MetaMask) from it only go through while
an EVM window is open.

Before you register, know the costs:

- **Registration is permanent.** It can be rotated to a new ML-DSA-87 key
  (`rotate-mldsa-key`), but not removed.
- **Lose the account ML-DSA-87 key file and the account is frozen.** No
  Cosmos transaction from it can be signed again, and no EVM window can be
  opened, so its funds, its self-delegation, and its validator settings
  can no longer be changed.
- **Higher fees.** Each hybrid-signed Cosmos transaction uses about
  400,000 to 550,000 gas: about 20 to 26 QOMX at the minimum gas price.
- **Two-step signing.** `evmd tx ... --generate-only`, then
  `evmd tx pqauth sign`, then `evmd tx broadcast`.
- Registration deletes authz grants and fee allowances that the account
  has given to others, and the CLI cannot complete authz or feegrant
  spends for a registered granter.

### 13.1 Create and back up the account key

Keep the account key file apart from the validator key file:

```bash
evmd tx pqauth gen-mldsa-key "$QOM_HOME/operator-mldsa.json"
chmod 600 "$QOM_HOME/operator-mldsa.json"
```

The command prints the public key in hex. Back up the file now, encrypted
and offline, the same way as in 7.5:

```bash
gpg --symmetric --cipher-algo AES256 -o operator-mldsa.json.gpg "$QOM_HOME/operator-mldsa.json"
gpg -d operator-mldsa.json.gpg | jq -r .pub_key | base64 -d | sha256sum
jq -r .pub_key "$QOM_HOME/operator-mldsa.json" | base64 -d | sha256sum
```

The two fingerprints must match. Copy the `.gpg` file off the server.

### 13.2 Register the account key

The account is not registered yet, so this transaction uses only the
secp256k1 signature:

```bash
evmd tx pqauth register-mldsa-key \
  --key-file "$QOM_HOME/operator-mldsa.json" \
  --from operator \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --gas auto \
  --gas-prices "$GAS_PRICES" \
  --home "$QOM_HOME"
```

It uses about 490,000 gas (about 26 QOMX at the minimum gas price with the
default `--gas-adjustment 1.1`).

View the registered public key:

```bash
evmd q pqauth mldsa-pub-key "$OPERATOR" --home "$QOM_HOME" -o json
```

Compare it with your file. The query returns the key in base64, the same
encoding as the file:

```bash
evmd q pqauth mldsa-pub-key "$OPERATOR" --home "$QOM_HOME" -o json | jq -r .pub_key | base64 -d | sha256sum
jq -r .pub_key "$QOM_HOME/operator-mldsa.json" | base64 -d | sha256sum
```

### 13.3 Send a hybrid-signed Cosmos transaction

Every Cosmos transaction from the registered account follows this
pattern. Example: update the validator description.

```bash
evmd tx staking edit-validator \
  --details "QOM validator" \
  --from "$OPERATOR" \
  --chain-id "$CHAIN_ID" \
  --gas auto \
  --gas-prices "$GAS_PRICES" \
  --generate-only \
  --home "$QOM_HOME" > unsigned.json

evmd tx pqauth sign unsigned.json \
  --from operator \
  --key-file "$QOM_HOME/operator-mldsa.json" \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --home "$QOM_HOME" > signed.json

evmd tx broadcast signed.json --home "$QOM_HOME"
```

With `--generate-only`, `--gas auto` simulates the transaction (including
the ML-DSA signature it will carry) and prints `gas estimate: N` on stderr;
the unsigned JSON on stdout carries the limit and fee. A hybrid-signed
transaction uses about 400,000 to 550,000 gas, about 20 to 26 QOMX.

To join as a validator from a registered operator account, build
`join-unsigned.json` as in 9.3 but with `--gas 1100000` (the transaction
uses about 930,000 gas; the fee is 52.38 QOMX), then sign it with
`evmd tx pqauth sign` as above instead of `evmd tx sign`.

### 13.4 Open the EVM window

To use the account from MetaMask or any EVM tool, open its EVM window. The
window stays open for 1000 blocks (about 83 minutes) from the block that
includes the transaction. Sending it again extends the window.

```bash
evmd tx pqauth open-evm-window \
  --from "$OPERATOR" \
  --chain-id "$CHAIN_ID" \
  --gas auto \
  --gas-prices "$GAS_PRICES" \
  --generate-only \
  --home "$QOM_HOME" > open-window.json

evmd tx pqauth sign open-window.json \
  --from operator \
  --key-file "$QOM_HOME/operator-mldsa.json" \
  --keyring-backend file \
  --chain-id "$CHAIN_ID" \
  --home "$QOM_HOME" > open-window-signed.json

evmd tx broadcast open-window-signed.json --home "$QOM_HOME"

evmd q pqauth evm-window "$OPERATOR" --home "$QOM_HOME" -o json
```

The query shows `expiry_height` and `open: true` while the window is
open. Opening a window needs only the account's two keys and enough QOMX
for the fee. It does not need any token approval.

```bash
evmd q pqauth params --home "$QOM_HOME" -o json
```

## 14. Day-to-day operation and upgrades

**Monitoring.** At minimum, alert on:

- `evmd status --home "$QOM_HOME" | jq -r .sync_info.catching_up` becoming `true`, or
  `latest_block_height` not increasing for 30 seconds;
- `missed_blocks_counter` in `evmd q slashing signing-info` increasing;
- `jailed: true` in `evmd q staking validator "$VALOPER"`;
- free disk space, and the `qom` service restarting.

For Prometheus, set `instrumentation.prometheus true` in `config.toml`
(`evmd config set config instrumentation.prometheus true -s --home "$QOM_HOME"`)
and scrape port 26660 from your monitoring network only.

**Logs.** `sudo journalctl -u qom -f -o cat` (admin shell). The default level is `info`; set
`log_level` in `config.toml` to change it.

**Edit validator details or commission:**

```bash
evmd tx staking edit-validator \
  --new-moniker "$MONIKER" \
  --website "https://example.com" \
  --details "..." \
  --commission-rate 0.09 \
  --from operator --keyring-backend file \
  --chain-id "$CHAIN_ID" --gas auto --gas-prices "$GAS_PRICES" --home "$QOM_HOME"
```

**Upgrades.** QOM releases are announced with a tag, a binary SHA-256,
and, for rule changes, an activation height. Every validator must install
the new release **before** its activation height. A node still on the old
release when the new rules activate stops with an app hash error.

The current release is v1.2.0. Operators already on v1.1.0 follow section
14.2. A node that is still catching up from genesis follows section 14.1
and lands on v1.2.0 at height 266600.

1. In the `qom` shell, get the new binary as in section 3 and check its
   SHA-256 against the release notes. For v1.2.0 that is section 3.2, and
   the file is either the prebuilt asset or `evmd/evmd` from the
   reproducible build (not `evmd/build/evmd`, and not stripped).
2. In the admin shell, back up the running binary:
   `sudo cp /usr/local/bin/evmd /usr/local/bin/evmd.$(date +%Y%m%d-%H%M%S)`.
3. In the admin shell, swap and restart, keeping downtime short. The
   v1.2.0 paths:

   ```bash
   sudo systemctl stop qom
   sudo install -m 0755 /home/qom/qom-build/qom-v1.2.0/evmd/evmd /usr/local/bin/evmd
   # prebuilt: sudo install -m 0755 /home/qom/qom-build/evmd-v1.2.0-hardening-v3-linux-amd64 /usr/local/bin/evmd
   sha256sum /usr/local/bin/evmd
   sudo systemctl start qom
   ```

4. Check the startup lines (section 5), then `catching_up: false` and your
   signing record (section 10).

Before block 507600, v1.2.0 can be replaced with the backed-up v1.1.0
binary (section 14.2). At or after block 507600, do not roll back. The
`--unsafe-skip-upgrades` flag in section 14.1 applies only to an
announced decision to abandon the already-completed
`v1.1.0-quantum-vault` upgrade.

### 14.1 Upgrade v1.0.3 to v1.1.0 (`v1.1.0-quantum-vault`)

This is a governance software upgrade. The proposal names the plan
`v1.1.0-quantum-vault` and an upgrade height. The chain halts by itself at
that height, and the new binary continues from there. The upgrade turns on
the post-quantum authorisation precompile at address
`0x0000000000000000000000000000000000000402` by adding it to the active
EVM precompiles. It adds no store and no validator setting.

**Status:** done. Proposal 5 passed on 2026-12-01 and the upgrade ran at
height 266600 on 2026-12-03 at 21:00 UTC. Operators swapped to v1.1.0 at
that height. The current release is v1.2.0 (section 14.2). A node joining
now does not install v1.1.0. It follows "Syncing from genesis" or
"Starting from a snapshot" below and runs v1.2.0 from height 266600 on,
including across height 507600.

The "Before the height", "At the height" and historical Cosmovisor steps
are what operators did on 2026-12-03. They install v1.1.0. Do not follow
them for a node you are starting now.

**Before the height (2026-12-03, historical)**

1. Build v1.1.0 as in section 3.5 and check that the SHA-256 is
   `b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779`.
2. Keep v1.0.3 as the running binary. Install the new one **beside** it,
   not over it. Admin shell (the full path is the build output in the `qom`
   user's home):

   ```bash
   sudo install -m 0755 /home/qom/qom-build/qom-v1.1.0/evmd/build/evmd /usr/local/bin/evmd-v1.1.0
   sudo cp /usr/local/bin/evmd /usr/local/bin/evmd-v1.0.3
   sha256sum /usr/local/bin/evmd-v1.0.3 /usr/local/bin/evmd-v1.1.0
   ```

   The first must be `dc9ecf84…4dae`, the second `b9b74065…5779`.
3. If v1.1.0 is started before the upgrade height, it refuses to run with
   `BINARY UPDATED BEFORE TRIGGER`. Put v1.0.3 back and start it. v1.2.0
   does the same if it is started from genesis before height 266600,
   because it carries the same upgrade handler.

**At the height (2026-12-03, historical)**

Manual swap with the systemd service from section 5. This installed
v1.1.0. A node joining now installs v1.2.0 instead; see "Syncing from
genesis" below.

Admin shell:

```bash
# the service stops making blocks and logs: UPGRADE "v1.1.0-quantum-vault" NEEDED at height: <HEIGHT>
QOM_HOME=/home/qom/.qom
sudo systemctl stop qom
sudo -u qom cp -a "$QOM_HOME/data" "/home/qom/qom-data-backup-before-v1.1.0"
sudo install -m 0755 /usr/local/bin/evmd-v1.1.0 /usr/local/bin/evmd
sha256sum /usr/local/bin/evmd
sudo systemctl start qom
journalctl -u qom -o cat | grep -E 'applying upgrade|activated pqauth precompile'
```

Never run two `evmd` processes with the same keys (section 7.7). The data
backup needs free disk space of about the size of `data/`.

**With Cosmovisor (2026-12-03, historical)**

On that day the upgrade directory held v1.1.0. The directory name had to
be exactly the plan name, and automatic downloads stayed off:

```bash
mkdir -p "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin"
install -m 0755 build/evmd "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin/evmd"
sha256sum "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin/evmd"
# b9b74065e318ee39c9a715459f705f73d03e17275aeb3e0baeb9694e017d5779
# DAEMON_ALLOW_DOWNLOAD_BINARIES=false
```

A node syncing from genesis now puts **v1.2.0** in that directory, not
v1.1.0. See "Syncing from genesis" below. There is no second upgrade
directory for block 507600.

**Check (after the 2026-12-03 swap to v1.1.0)**

`qom` shell:

```bash
export QOM_HOME=$HOME/.qom
evmd q evm params --home "$QOM_HOME" -o json | jq -r '.params.active_static_precompiles[]' | grep 0402
evmd status --home "$QOM_HOME" | jq '.sync_info | {latest_block_height, catching_up}'
```

Then confirm your signing record (section 10). On 2026-12-03, blocks
resumed once more than two thirds of the voting power ran v1.1.0.

**Syncing from genesis**

Mainnet publishes no state-sync snapshots (section 4), so a new node, or
a node restored from a backup taken before height 266600, replays the
chain from genesis. Build v1.0.3 (section 3.3) and get v1.2.0 (section
3.2). Check both SHA-256 values. Do not build or install v1.1.0 for this
path. v1.2.0 carries the `v1.1.0-quantum-vault` upgrade handler and
produces the same state as v1.1.0 below height 507600, so the halt at
266600 is the only swap.

1. Install v1.0.3 as `/usr/local/bin/evmd`, and install v1.2.0 beside it
   as `/usr/local/bin/evmd-v1.2.0` (section 3.4). Start the node (section
   5). It replays from block 1 and halts at height 266600 with
   `UPGRADE "v1.1.0-quantum-vault" NEEDED at height: 266600`.
2. Swap straight to v1.2.0. Admin shell:

   ```bash
   QOM_HOME=/home/qom/.qom
   sudo systemctl stop qom
   sudo -u qom cp -a "$QOM_HOME/data" "/home/qom/qom-data-backup-before-v1.2.0"
   sudo install -m 0755 /usr/local/bin/evmd-v1.2.0 /usr/local/bin/evmd
   sha256sum /usr/local/bin/evmd
   # 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
   sudo systemctl start qom
   sudo journalctl -u qom -o cat | grep -E 'applying upgrade|activated pqauth precompile|hardening v3'
   ```

   The log shows the pqauth precompile activation from the
   `v1.1.0-quantum-vault` handler (`activated pqauth precompile`, address
   `0x0000000000000000000000000000000000000402`) and the hardening v3 line
   `height=507600` from section 5. The node then continues from height
   266600.
3. Leave v1.2.0 in place. Height 507600 needs no second swap and no halt.
   In that block the binary applies the consensus fixes, including a
   one-time feegrant index backfill, and keeps producing blocks.

Never run two `evmd` processes with the same keys (section 7.7). The data
backup needs free disk space of about the size of `data/`.

Do not start v1.2.0 or v1.1.0 from genesis. While either binary replays
the blocks between the passing of the proposal and height 266600, it
stops with `BINARY UPDATED BEFORE TRIGGER`.

**With Cosmovisor, syncing from genesis now**

`genesis/bin` holds v1.0.3. `upgrades/v1.1.0-quantum-vault/bin` holds
v1.2.0. Keep automatic downloads off. There is no upgrade-name directory
for block 507600, because that height is not a governance upgrade and the
chain does not halt there. Cosmovisor switches once, at height 266600,
and the v1.2.0 binary that is then current keeps running through 507600.

```bash
mkdir -p "$DAEMON_HOME/cosmovisor/genesis/bin"
mkdir -p "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin"
install -m 0755 /usr/local/bin/evmd-v1.0.3 "$DAEMON_HOME/cosmovisor/genesis/bin/evmd"
install -m 0755 /usr/local/bin/evmd-v1.2.0 "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin/evmd"
sha256sum "$DAEMON_HOME/cosmovisor/genesis/bin/evmd"
# dc9ecf84ffe647582fb0faf0c012144860cfd3e5e719fdd70fe89f1cecdf4dae
sha256sum "$DAEMON_HOME/cosmovisor/upgrades/v1.1.0-quantum-vault/bin/evmd"
# 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
# DAEMON_ALLOW_DOWNLOAD_BINARIES=false
```

**Starting from a snapshot**

A snapshot taken at or after height 266600, including one taken after
507600, starts on v1.2.0 directly. Install that binary (section 3.4),
restore the snapshot into `$QOM_HOME`, and start. There is no halt at
266600 and no swap at 507600.

Mainnet does not publish state-sync snapshots. This path is for a
snapshot you already hold. Use v1.2.0 for every snapshot at or after
266600. v1.0.3 cannot load one. A snapshot loaded with v1.1.0 halts at
507600.

**If the network agrees to abandon the upgrade**

This applied only to `v1.1.0-quantum-vault`, which already ran. Only on
an announced, coordinated decision by the validators: start v1.0.3 again
with `--unsafe-skip-upgrades 266600`. All validators must take the same
path. Do not do this alone. It is not a way to skip block 507600.

### 14.2 Binary swap from v1.1.0 to v1.2.0 (block 507600)

v1.2.0 (tag `qom-v1.2.0-hardening-v3.1`, commit
`1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc`) is a security hardening
release on top of v1.1.0. It is a binary swap. There is no governance
proposal, no upgrade plan name, and no halt at the activation block.
Keys, config and the data directory stay as they are. The precompile set
and chain parameters stay as they are. `0x0400` (bech32) and `0x0402`
(pqauth / Quantum Vault) stay active.

- Below block 507600 the new binary produces the same state as v1.1.0,
  so it can be installed early.
- At block 507600 the consensus fixes switch on, including a one-time
  feegrant index backfill. From that block, v1.1.0 and v1.2.0 disagree.
  Every validator, RPC, archive and explorer node must run v1.2.0 before
  block 507600.
- A few node-local checks (RPC input checks, mempool and peer message
  limits) apply as soon as the node restarts on v1.2.0.

| Item | Value |
| --- | --- |
| Tag | `qom-v1.2.0-hardening-v3.1` |
| Commit | `1d1fdf1ac0c4cf0e247e3049cf462b1db8339bcc` |
| Binary SHA-256 | `7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969` |
| Activation block | **507600** |
| Expected activation | about 15:00 UTC on Friday 2026-12-18. If blocks run faster, as early as about 11:00 UTC. |
| Swap | Thursday 2026-12-17 (UTC). Hard deadline: before about 10:00 UTC on Friday 2026-12-18, so a faster block time still leaves a margin. |

**Get the binary** as in section 3.2 and check the SHA-256. The runtime
needs glibc 2.38 or newer (section 2).

**Swap one validator at a time.** Wait until each node is signing again
before the next one stops, so more than two thirds of voting power stays
online. RPC and explorer nodes can go at any time. Keep the restart
short. When the largest validator restarts, block production pauses for
a few seconds until it is back.

Admin shell. The service name from section 5 is `qom`. If your unit has
another name, use that name in `systemctl` and `journalctl`.

```bash
sudo systemctl stop qom
sudo cp /usr/local/bin/evmd /usr/local/bin/evmd-v1.1.0
sudo install -m 0755 /home/qom/qom-build/qom-v1.2.0/evmd/evmd /usr/local/bin/evmd
# prebuilt: sudo install -m 0755 /home/qom/qom-build/evmd-v1.2.0-hardening-v3-linux-amd64 /usr/local/bin/evmd
sha256sum /usr/local/bin/evmd
# 7f513464c9a74be6d5de285b2560b2e1c91e34009d51248d03df1a0062b37969
sudo systemctl start qom
sudo journalctl -u qom -f -o cat
```

Check that the node is back and signing. `qom` shell:

```bash
export QOM_HOME=$HOME/.qom
curl -s localhost:26657/status | jq '.result.sync_info | {latest_block_height, catching_up}'
# catching_up must be false, and the height must keep rising
evmd q slashing signing-info "$(evmd comet show-validator --home "$QOM_HOME")" --home "$QOM_HOME"
```

Also confirm the startup line `height=507600` from section 5.

- Do not touch `priv_validator_key.json`, `priv_validator_state.json`, the
  ML-DSA validator key, `node_key.json` or the data directory. The swap
  replaces only the binary.
- Never run two instances of the same validator (section 7.7).
- **Cosmovisor.** Replace the `evmd` Cosmovisor is running now
  (`$DAEMON_HOME/cosmovisor/current/bin/evmd`) with v1.2.0 and restart.
  Do not add an `upgrades/<name>/bin` directory for this release and wait
  for a halt. There is no governance upgrade, the chain does not halt at
  507600, and Cosmovisor will not switch by itself. A node that synced
  from genesis with the layout in section 14.1 is already running v1.2.0
  after height 266600 and does not swap again.

**Deadline.** Every node must run v1.2.0 before block 507600. Target:
Thursday 2026-12-17 (UTC). Hard deadline: before about 10:00 UTC on
Friday 2026-12-18. A node still on v1.1.0 at block 507600 stops there
with an app-hash mismatch. Once it has the v1.2.0 binary it can resume.
If validators with more than one third of voting power are still on
v1.1.0, the chain stalls at 507600 until they upgrade.

**Rollback.**

- Before block 507600, going back to v1.1.0 is safe. Below the activation
  block both binaries give the same results, and v1.2.0 writes no extra
  state before then. Stop the node, put the v1.1.0 binary back, and start
  it.
- At or after block 507600, do not roll back. v1.1.0 cannot process
  blocks from 507600 on and will halt. A problem after activation is
  fixed by a new coordinated release.

**What RPC operators may notice**

- `debug_trace*`: JavaScript tracers are refused. Native tracers
  (`callTracer`, `prestateTracer`, and the others) still work, within a
  per-call budget. Explorers and tools that rely on JavaScript tracers
  have to switch to native tracers.
- `eth_feeHistory`: `blockCount` and reward percentiles are capped
  (percentiles at most 100, and strictly increasing).
- Some malformed JSON-RPC inputs return an error instead of failing the
  handler.
- `SIGN_MODE_TEXTUAL` Cosmos transactions are refused.
- Hyperlane, the Quantum Vault (`0x0402`), MetaMask and other EVM
  transactions, UniV2-style swaps and ordinary Cosmos transactions were
  tested working before and after the activation block.

## 15. Troubleshooting

| Symptom | Cause and fix |
| --- | --- |
| `panic: pqauth: this binary has hardening v2 activation height ... but qom_33303-1 requires ...` (or the same for the validator key guard, the upstream fixes, or hardening v3 / H3) at start | Not the release binary (built with an override or from the wrong commit). Rebuild from the release tag (section 3). For v1.2.0 the H3 line must be height 507600 (section 5). |
| `vote-extension round patch missing` at start | Built against stock CometBFT. For v1.0.3, run `sh scripts/prepare-evmd-build.sh` before `go build` (section 3.3). For v1.1.0 and v1.2.0, do not run the script: the patched trees are already in `third_party/`. v1.2.0 is tag `qom-v1.2.0-hardening-v3.1` (section 3.2). v1.1.0 is tag `qom-v1.1.0` (section 3.5). |
| `undefined: state.QOMXABCIVoteExtensionRoundPatched` during the build | The same: the patched CometBFT tree is missing. For v1.0.3, run the prepare script. For v1.1.0, use a clean checkout of tag `qom-v1.1.0` with an unmodified `evmd/go.mod` (section 3.5). For v1.2.0, use a clean checkout of tag `qom-v1.2.0-hardening-v3.1` (section 3.2). |
| `ML-DSA key file ... is missing, but consensus address ... has an on-chain or genesis ML-DSA binding; refusing to auto-generate a new key` | Your validator key file is gone. Restore `config/mldsa_priv_validator_key.json` from backup (7.5), mode 0600. |
| `ML-DSA key file ... does not match the on-chain or genesis binding` | Wrong file in place, for example from another node or a new `gen-mldsa-key`. Restore the registered file. |
| `wrong Block.Header.AppHash` / `CONSENSUS FAILURE` | Wrong binary for this height. v1.0.3 below 266600. v1.2.0 from 266600 on, including at and after 507600. v1.1.0 only from 266600 until just before 507600; a node still on v1.1.0 at 507600 stops with an app-hash mismatch until you install v1.2.0 (section 14.2). If the node had already stored the bad state, run `evmd rollback --home "$QOM_HOME"` once with the correct binary, then start. |
| `UPGRADE "v1.1.0-quantum-vault" NEEDED` while syncing from genesis | Expected halt at height 266600 on v1.0.3. Swap to v1.2.0 (section 14.1). Do not install v1.1.0. |
| `BINARY UPDATED BEFORE TRIGGER` | v1.1.0 or v1.2.0 was started from genesis, before height 266600. Put v1.0.3 back until the halt, then swap to v1.2.0. |
| Logs show rejected vote extensions from your validator | Your on-chain ML-DSA-87 key does not match the running node's file, or the node runs a different release. Check section 10 and the binary SHA-256. |
| `insufficient fee` / `gas price ... below minimum` | Use `--gas-prices 47619047619048aqomx` or higher. |
| `out of gas` | Raise `--gas` or the `--gas-adjustment`. The full fee is charged even when out of gas. |
| Broadcast shows `code: 0` but nothing happens | Broadcast only means the node accepted the transaction. Query `evmd q tx <hash>` after a block; a failed transaction shows a non-zero `code`. |
| `account ... has a registered ML-DSA-87 key but the transaction has no ML-DSA signature for it` | The account is registered (section 13). Build with `--generate-only`, sign with `evmd tx pqauth sign`, then `evmd tx broadcast`. |
| Node has no peers | Check `persistent_peers`, that outbound TCP 26656 is allowed, and `curl -s localhost:26657/net_info`. |
| `refusing to start: evmd already running` | Another `evmd` process of the `qom` user is running (`pgrep -af evmd`). Stop it first. Never run two nodes with one key. |
| `unjail` fails with `validator still jailed` | The 10-minute downtime jail has not passed yet. |
| Validator still jailed after a successful `unjail`, block results show `jail_validator_missing_mldsa_key` | No ML-DSA-87 key registered for the consensus address. Register it, then unjail again (section 11). |

For other questions, open a GitHub issue. Report security problems
privately as described in [SECURITY.md](../SECURITY.md).
