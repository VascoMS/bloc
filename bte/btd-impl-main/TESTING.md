# Testing Coverage

Supplemental module note. The cross-repo validation matrix now lives in
[docs/VALIDATION.md](../../docs/VALIDATION.md), and the canonical construction,
wire-format, planning, and security discussion lives in
[docs/modules/bte.md](../../docs/modules/bte.md).

This document explains what the current test and benchmark suite checks after the cluster-facing BTE integration.

Run all tests from the module root:

```sh
GOCACHE=/private/tmp/bte-go-cache go test ./...
```

The explicit `GOCACHE` avoids macOS sandbox/cache permission issues in this workspace.

## Cluster BTE Tests

These tests live in `be/cluster_test.go`. They cover the new library API intended for DVT/cluster use.

### `TestBatchCombineMessagesReturnsPlaintexts`

Checks the lower-level BTE refactor.

What it does:

- Creates a BTE instance with `B=8`, `n=10`, `t=5`.
- Samples four random `GT` messages.
- Encrypts them with `BTD.Enc`.
- Generates exactly `t` partial decryption shares.
- Calls `BatchCombineMessages`.
- Verifies that the returned `GT` messages equal the original messages.

Why it matters:

- Confirms combine now returns plaintext messages instead of relying on hidden plaintext fields inside ciphertext structs.
- Confirms the original BTE math still works after removing benchmark-only plaintext storage.

### `TestVerifyCTRejectsMutations`

Checks CCA-style ciphertext binding at the API level.

What it does:

- Creates one valid BTE capsule with context metadata.
- Confirms `VerifyCT` accepts the original capsule.
- Mutates each of these fields independently:
  - `Gamma`
  - punctured key `Kp`
  - ElGamal component `C.A`
  - index `I`
  - proof scalar `Pi.KHat`
  - proof `Context`
- Confirms each mutation makes `VerifyCT` return `false`.

Why it matters:

- Confirms proof verification is non-panicking and rejects malformed capsules.
- Confirms the proof transcript is bound to the capsule contents and selected
  CRS/public inputs.

### `TestHybridEncryptionRoundTrip`

Checks the full cluster-facing encryption/decryption path for raw transaction bytes.

What it does:

- Encrypts four raw byte payloads with `EncryptTx`.
- Computes a deterministic `BatchPlan`.
- Generates one share per sub-batch from the first `t` operators.
- Combines all shares with `CombineShares`.
- Verifies that each result:
  - has no error,
  - returns the original raw bytes in consensus order.

Why it matters:

- Confirms the hybrid encryption strategy works end to end.
- Confirms BTE decrypts the `GT` capsule secret and AES-GCM decrypts the raw transaction bytes.
- Confirms AES-GCM authentication verifies the recovered capsule secret,
  canonical capsule binding, and raw transaction bytes.

### `TestCiphertextSerializationRoundTrip`

Checks deterministic binary encoding for placeholder transport.

What it does:

- Encrypts one raw byte payload.
- Calls `Ciphertext.MarshalBinary`.
- Decodes it with `ClusterBTE.UnmarshalCiphertext`.
- Re-encodes the decoded value.
- Confirms both encodings are identical.
- Verifies the decoded BTE capsule proof.

Why it matters:

- Confirms encrypted placeholder payloads can be serialized and recovered by cluster nodes.
- Confirms group elements/scalars survive binary round-trip.

### AEAD shape, capsule binding, and decoded-batch ownership

`TestCiphertextAEADShapeValidation`,
`TestCombineSharesRejectsMutatedNonceWithoutPanic`,
`TestDecodedBatchFreezesCanonicalIdentity`, and
`TestDecodedBatchCiphertextsAreDeepCopies` check the post-ACS safety boundary.

They confirm that:

- capsule/payload substitution fails authenticated opening;
- malformed nonce and authenticated-payload lengths are rejected during decode and planning;
- defensive decryption returns an error rather than allowing GCM to panic;
- caller mutation of canonical input bytes cannot change a decoded batch's `BatchID`;
- exported ciphertext copies do not alias internal bytes, points, or scalars.

### `TestPlanBatchSeparatesDuplicateIndices`

Checks deterministic sub-batching for repeated puncture indices.

What it does:

- Creates six ciphertexts.
- Forces the first three ciphertexts to use the same index.
- Calls `PlanBatch`.
- Verifies no sub-batch contains duplicate indices.

Why it matters:

- Confirms the BEAT-MEV index collision constraint is handled by planning.
- Confirms repeated indices can be distributed across sub-batches rather than immediately failing the entire batch.

`TestPlanBatchUsesDeterministicCollisionFallback` covers the interleaved index
layout `[0,1,2,1,2,3,0,3]` that made the original round-robin assignment
collide. It checks the exact fallback membership and a complete
encrypt/share/combine round trip. `TestPlanBatchPreservesExistingRoundRobinMembership`
locks the prior collision-free membership, while
`TestArrangeBatchAlwaysSeparatesIndexesUpToBMax` exercises deterministic index
patterns through the full configured batch bound.

### `TestBatchDecRejectsDuplicateIndices`

Checks the low-level batch decryption invariant.

What it does:

- Creates two valid BTE capsules with the same index.
- Calls `BatchDec` directly on both in the same batch.
- Expects an error.

Why it matters:

- Confirms the implementation explicitly rejects invalid same-index batches/sub-batches.
- Prevents silent incorrect decryption when callers bypass `PlanBatch`.

### `TestPlanBatchRejectsMetadataMismatch`

Checks metadata binding between the outer cluster ciphertext and the inner BTE capsule.

What it does:

- Encrypts transactions with repeated puncture indexes.
- Calls `PlanBatch`.
- Verifies equal indexes are assigned to distinct sub-batches.

Why it matters:

- Confirms the deterministic planner preserves the collision constraint.

### `TestCombineSharesRequiresThreshold`

Checks threshold enforcement.

What it does:

- Encrypts one transaction.
- Computes a `BatchPlan`.
- Generates only `t-1` shares.
- Calls `CombineShares`.
- Expects an error.

Why it matters:

- Confirms the cluster API does not reconstruct plaintexts without the threshold number of shares.

### `TestBatchPlanDeterministic`

Checks deterministic planning.

What it does:

- Creates eight ciphertexts with repeated indices.
- Calls `PlanBatch` twice on the same ordered input.
- Confirms both plans have the same:
  - `BatchID`,
  - `Alpha`,
  - number of sub-batches,
  - original positions per sub-batch,
  - ciphertext encodings.

Why it matters:

- Confirms all cluster operators will compute the same sub-batches from the same consensus-ordered batch.
- This is required before operators can independently generate compatible decryption shares.

## Core ElGamal Test

This test lives in `elgamal/elgamal_test.go`.

### `TestElGamal`

Checks threshold ElGamal correctness.

What it does:

- Creates an ElGamal instance over `G1`.
- Generates trusted-dealer Shamir shares for `n=10`, `t=5`.
- Encrypts one random `G1` point.
- Computes five partial decryptions.
- Combines the shares.
- Expects successful recovery.

Why it matters:

- Confirms the threshold ElGamal building block still works after removing plaintext assertions from the ciphertext struct.

## Original BEAT-MEV Benchmarks

These benchmarks live in `main_test.go`. They are inherited from the original proof of concept and are performance-oriented rather than correctness-oriented.

### `BenchmarkEnc`

Measures BTE encryption time for one index with `B=16`, `n=10`, `t=5`.

### `BenchmarkPDec8`, `BenchmarkPDec32`, `BenchmarkPDec128`, `BenchmarkPDec512`

Measure partial decryption/share generation for batch sizes:

- `B=8`
- `B=32`
- `B=128`
- `B=512`

Each benchmark includes:

- normal full-batch partial decryption,
- `alpha = sqrt(B)` sub-batching,
- `alpha = 2*sqrt(B)` sub-batching.

### `BenchmarkBatchCombine8`, `BenchmarkBatchCombine32`, `BenchmarkBatchCombine128`

Measure combine/reconstruction cost for batch sizes:

- `B=8`
- `B=32`
- `B=128`

Each benchmark includes normal combine plus sub-batched variants.

### `BenchmarkBatchCombine512Slow`

Measures normal combine for `B=512`. This is expected to be slow because normal combine has quadratic pairing cost.

### `BenchmarkBatchCombine512Fast`

Measures sub-batched combine variants for `B=512`.

### `BenchmarkBatchCombineParSqrt`

Measures parallel sub-batch combine behavior for `B=128` and `B=512`, with:

- `alpha = sqrt(B)`
- `alpha = 2*sqrt(B)`

These inherited benchmarks are the correct surface for comparing the paper's
optimization variants. They are not the same thing as the integrated M1
`bloc-node` evaluator.

## Cluster Full-Path Benchmarks

These benchmarks live in `be/cluster_test.go`. They measure the new cluster-facing full path.

Available benchmarks:

- `BenchmarkHybridFullPath8`
- `BenchmarkHybridFullPath32`
- `BenchmarkHybridFullPath128`
- `BenchmarkHybridFullPath512`

Each benchmark performs the full prototype path:

1. Encrypt raw byte payloads with `EncryptTx`.
2. Compute `PlanBatch`.
3. Generate threshold shares for every sub-batch.
4. Combine shares with `CombineShares`.
5. Check the number of returned plaintext results.

`PlanBatch` uses deterministic BEAT-MEV `Opt-2` sub-batching by default:
`alpha = ceil(2*sqrt(B))`, raised only if repeated indices require more
sub-batches. This is the same cluster-facing planning behavior used by
`bloc-node` and the M1 evaluator. These full-path benchmarks therefore measure
the optimized integrated path, not the normal/unoptimized combine path and not a
variant comparison.

Run one benchmark:

```sh
GOCACHE=/private/tmp/bte-go-cache go test ./be -run '^$' -bench '^BenchmarkHybridFullPath8$' -benchtime=1x
```

Run all cluster full-path benchmarks:

```sh
GOCACHE=/private/tmp/bte-go-cache go test ./be -run '^$' -bench '^BenchmarkHybridFullPath' -benchtime=1x
```

### Isolated B=512 bounded-decode campaign

`BenchmarkDecodeBatchBoundedB512` exercises the bounded decode API across the
same 12 `(n,t)` × `1/2/4/8` leaves. `DecodeBatch` remains the worker-one
compatibility path; bounded decoding preserves canonical order and returns the
lowest malformed index.

The retained local campaign is reproducible from the repository root:

```sh
bash bloc-node/scripts/run-parallel-decode-campaign.sh \
  --campaign-id b512-workers-1-2-4-8-20260927 --resume --report-only
```

Its benchmark stage uses `GOMAXPROCS=8`, `-count=30`, and `-timeout=90m`:

```sh
env GOMAXPROCS=8 go test ./be -run '^$' -bench '^BenchmarkDecodeBatchBoundedB512$' \
  -benchtime=1x -count=30 -benchmem -timeout=90m
```

The immutable retained source `b8d37043fd961f02771032da03457cfe823a5dcf` on
Darwin/arm64 has 360 observations (30 per leaf). Per-committee Type-7 values
from `decision.json` are ns/op; bytes and allocations are medians.

| Committee | w1 p50 / p95 | w2 p50 / p95 | w1 → w2 B/op | w1 → w2 allocs/op |
| --- | ---: | ---: | ---: | ---: |
| n4/t3 | 566021041.50 / 570333521.20 | 293703896 / 297703685.35 | 31236800 → 31237184 | 231435 → 231437 |
| n7/t5 | 571413729.50 / 575491235.05 | 300778646 / 301045584.90 | 31236800 → 31237184 | 231435 → 231437 |
| n10/t7 | 583675666.50 / 588906701.90 | 301150312.50 / 301520397.40 | 31236800 → 31237072 | 231435 → 231436 |

Worker two improved decode p50 in all committees; neither allocation median nor
bytes/op grew more than the 10% gate. The integrated persistent-lanes smoke
uses `GOMAXPROCS=2`, BMax/batch 512, two combine workers, one warmup, and three
measured runs per committee. Its 90-second startup harness leaves the
12-second slot deadline unchanged. Control → candidate p50 values in µs are
`n4: total 3120167 → 2872468, decode 609733 → 327090`; `n7: 3320536 →
3037232, 651215 → 337431`; and `n10: 4339384 → 4189891, 680268 → 438417`.
Every total-slot regression gate therefore passed (at most 5% allowed), the
candidate has no failed gates, and `decision.json` marks it a deployment
candidate. This evidence remains local-only: it contains no AWS allocation,
p99, or thesis-latency result. Earlier rejected and interrupted control smoke
diagnostics are retained and checksummed rather than being treated as samples.
The pre-hardening `20260925` directory is rejected diagnostic evidence; the
nonzero sandbox EPERM control attempt is retained under `attempts/` and excluded.

### Isolated B=512 bounded-combine benchmark

`BenchmarkCombineSharesBoundedB512` has exactly 12 leaves: committees
`(n,t)=(4,3),(7,5),(10,7)` crossed with configured workers `1/2/4/8`.
Each prepared B=512 fixture uses 512 distinct puncture indices, yielding 46
Opt-2 sub-batches, and supplies exactly its threshold-valid share count
`3/5/7`. Each timed combine asserts plaintext consensus order and bytes, no
top-level or per-result error, one committed attempt per sub-batch, and exact
configured/effective worker statistics. Benchmark output also reports
`configured_workers`, `effective_workers`, and `sub_batches` metrics.

CRS generation, key generation, encryption, Opt-2 planning, and threshold-share
generation occur before the timer. Only `CombineSharesBounded` wall-clock time
and allocations are measured. Plaintext ordering, per-result errors, committed
attempts, and configured/effective worker statistics are checked after the
timer is stopped for every iteration.

Run the local worker-scaling matrix after first confirming the host has at least
eight logical CPUs:

```sh
mkdir -p results/local/combine-worker-scaling-b512
GOCACHE=/tmp/bte-go-cache-scaling GOMODCACHE=/tmp/bloc-go-mod-verify GOMAXPROCS=8 \
  go test ./be -run '^$' -bench '^BenchmarkCombineSharesBoundedB512$' \
  -benchtime=1x -count=30 -benchmem -timeout=90m \
  | tee results/local/combine-worker-scaling-b512/retained.txt
```

The retained local run on 2026-09-21 used Go `1.26.5`, macOS `26.6.2`,
Darwin/arm64, an Apple M5 Pro host with 15 logical CPUs, source
`53180f1e5ce3d39464715ef52eef38ed339eafd9`, branch
`codex/combine-worker-scaling`, and `GOMAXPROCS=8`; the benchmark working tree
exactly matches that commit. All 360 observations reported 46 sub-batches and
an effective worker count equal to the configured count. Type-7 summaries
follow; speedup is relative to that committee's worker-one p50 and efficiency
is speedup divided by effective workers. Conventional B/op and allocation
medians average observations 15 and 16 after sorting.

| Committee | Samples | Configured/effective | p50 / p95 ms/op | p50 speedup | p50 efficiency | Median B/op | Median allocs/op | Sub-batches |
| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| n4/t3, w1 | 30 | 1/1 | 4305.315 / 4407.881 | 1.000 | 1.000 | 316683344 | 1636656 | 46 |
| n4/t3, w2 | 30 | 2/2 | 2188.926 / 2194.455 | 1.967 | 0.983 | 316682844 | 1636671.5 | 46 |
| n4/t3, w4 | 30 | 4/4 | 1284.350 / 1295.844 | 3.352 | 0.838 | 316684320 | 1636692 | 46 |
| n4/t3, w8 | 30 | 8/8 | 649.266 / 711.755 | 6.631 | 0.829 | 316683248 | 1636680 | 46 |
| n7/t5, w1 | 30 | 1/1 | 4359.778 / 4373.757 | 1.000 | 1.000 | 317224924 | 1642889.5 | 46 |
| n7/t5, w2 | 30 | 2/2 | 2189.385 / 2193.302 | 1.991 | 0.996 | 317223712 | 1642898 | 46 |
| n7/t5, w4 | 30 | 4/4 | 1228.872 / 1240.825 | 3.548 | 0.887 | 317225708 | 1642920.5 | 46 |
| n7/t5, w8 | 30 | 8/8 | 634.111 / 668.206 | 6.875 | 0.859 | 317225072 | 1642913.5 | 46 |
| n10/t7, w1 | 30 | 1/1 | 4362.020 / 4371.066 | 1.000 | 1.000 | 317834904 | 1651817.5 | 46 |
| n10/t7, w2 | 30 | 2/2 | 2191.135 / 2210.964 | 1.991 | 0.995 | 317835480 | 1651836.5 | 46 |
| n10/t7, w4 | 30 | 4/4 | 1253.681 / 1259.359 | 3.479 | 0.870 | 317835524 | 1651855.5 | 46 |
| n10/t7, w8 | 30 | 8/8 | 673.094 / 713.491 | 6.481 | 0.810 | 317834568 | 1651838.5 | 46 |

The raw output, smoke shape check, race result, and environment metadata are
ignored under `results/local/combine-worker-scaling-b512/`. These local samples
support implementation comparison only; they are not AWS or deployment-latency
evidence. The historical Issue #33 `GOMAXPROCS=2` n4 means remain separate and
must not be pooled with this matrix.

## What Is Not Tested Yet

The current suite does not test:

- DKG-generated shares, because DKG is not implemented.
- Public share-verification proofs, because share proofs are not implemented.
- Malformed share attribution; invalid shares may fail reconstruction but are not individually proven bad.
- Verifiable aggregation or proofs that an external combiner returned the correct plaintexts.
- Ethereum transaction syntax, signature, nonce, gas, or execution validity.
- Network behavior, share gossip, timeouts, retries, or operator liveness under realistic delays.
- Cross-language serialization stability.
- Backward compatibility of serialized ciphertexts across future versions.
- Security against adaptive adversaries beyond the local mutation/rejection tests.
- Exhaustive malformed-group coverage beyond the retained canonical decoder fuzz corpora.

## Recommended Next Tests

Before integrating with a real cluster, add:

- Tests for duplicate operator shares in `CombineShares`.
- Tests for wrong `BatchID` and wrong `SubBatchID` shares.
- Tests for tampered AEAD ciphertext and nonce.
- Tests for capsule/payload substitution and AEAD authentication failure.
- A deterministic test vector for `Ciphertext.MarshalBinary`.
- A simulation where one or more operators withhold shares.
- A simulation where a malformed share is included, then future share-verifiability rejects it.
- Ethereum raw transaction parsing/validation tests once the materialization layer is added.
