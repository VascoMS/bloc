# Batched Threshold Encryption Implementation Architecture

## Responsibility And Non-Goals

`bte/btd-impl-main` is the repository's BEAT-MEV-derived batched threshold
encryption implementation plus a cluster-facing Go API for raw transaction
bytes. It owns BTE setup, hybrid encryption, canonical ciphertext encoding,
structural validation, deterministic batch planning, decryption-share
generation and proofs, threshold reconstruction, and authenticated AEAD opening.

The library does not run consensus, select transactions, transport shares,
validate Ethereum semantics, construct execution payloads, or manage operator
identity. `bloc-node` supplies the consensus-fixed ciphertext order.

The code is a research prototype, not production cryptography. The concrete
setup and key-distribution shortcuts described below do not realize the
paper's setup and key-custody assumptions.

## Source Map

| Layer | Principal source and symbols |
| --- | --- |
| Pairing suite adapter | [`curves/curves.go`](../../bte/btd-impl-main/curves/curves.go): `Suite`, `GTBase`, `PickGT` |
| Puncturable PRF | [`prf/prf.go`](../../bte/btd-impl-main/prf/prf.go): setup, puncture, direct/punctured/exponential evaluation |
| Threshold ElGamal | [`elgamal/elgamal.go`](../../bte/btd-impl-main/elgamal/elgamal.go): key generation, additive ciphertexts, partial decryption, interpolation |
| BTD construction | [`be/btd.go`](../../bte/btd-impl-main/be/btd.go): `BTD`, `CT`, `Proof`, `Enc`, `VerifyCT`, batch decryption/combine |
| Cluster-facing API | [`be/cluster.go`](../../bte/btd-impl-main/be/cluster.go): `ClusterBTE`, `Ciphertext`, `DecodedBatch`, `BatchPlan`, `DecryptionShare` |
| Integrated tests/benchmarks | [`be/cluster_test.go`](../../bte/btd-impl-main/be/cluster_test.go) |
| Inherited benchmark harness | [`main_test.go`](../../bte/btd-impl-main/main_test.go), [`bench.sh`](../../bte/btd-impl-main/bench.sh) |

## Public Types And Boundaries

### Core types

- `BTD` owns the pairing suite, PRF setup, threshold ElGamal object, maximum
  batch/index domain `B`, and committee threshold parameters.
- `CT` is the group-valued BTE capsule: puncture index, padded `GT` message,
  punctured key, ElGamal ciphertext, and proof.
- `Ciphertext` contains only the capsule and `nonce || AES-GCM payload || tag`.
- `DecodedBatch` privately owns parsed ciphertexts, the `BatchID` computed from
  accepted canonical bytes.
- `BatchPlan` exposes `BatchID`, `Alpha`, and ordered `BatchItem` sub-batches.
- `DecryptionShare` exposes operator ID, `BatchID`, sub-batch ID, a Kyber
  public share, and its `ShareProof`.

### Construction APIs

`NewClusterBTE` is the trusted-dealer/test convenience constructor and retains
all supplied secret shares. `NewNode` creates a node-local object with one
secret-share wrapper and explicitly sets the ElGamal committee size and
threshold.

Both constructors currently set `PublicParams.N` to `BMax`; validation uses it
as the ciphertext index-domain size rather than the operator count. The actual
operator count used by interpolation is stored in the lower-level BTD/ElGamal
state. The naming is misleading and tracked as a review finding.

### Batch APIs

Generic callers may use:

- `PlanBatch`
- `DecodeBatch`
- `DecodeAndPlanBatch`

`bloc-node` uses `AdmitBatchBounded`, which drops bad ciphertexts instead of
failing the batch, followed by `PlanDecodedBatch`. Slot and cluster labels
are protocol-envelope and routing metadata, not ciphertext fields.

## Cryptographic Data Flow

### 1. Pairing groups and setup

The suite wraps Kyber's Kilic BLS12-381 implementation. The repository swaps
the paper's source-group roles because operations in `G1` are faster in this
backend. Threshold ElGamal and proof commitments use `G1`; puncturable PRF
support uses `G1`, `G2`, and the pairing target `GT`.

PRF setup samples per-index scalars `xi[i]` and `zi[i]`, builds the group
elements needed by puncture and evaluation, serializes only public curve points
with `MarshalPublicBinary`, and discards the generating scalars. The versioned
artifact records suite identity, `BMax`, `G1xi`, `g2zi`, and the row-major
`BMax * BMax` cross-index table. `PRFSetupFromPublic` rejects the wrong version,
suite, domain, malformed points, truncation, and trailing bytes.

Production `bloc-node` and replay-placeholder callers load this artifact via
`NewBTDFromPublicCRS`; seeded constructors remain for generic compatibility.
Removing the shared seed prevents nodes from recovering the setup scalars, but
this is only a partial remediation: the artifact intentionally retains `j == i`
elements that the inherited source says must not be published in a real setup.
It is still prototype trusted setup, not a secure BEAT-MEV CRS.

Threshold ElGamal `KeyGen(n,t)` samples one master scalar, creates a degree
`t-1` Shamir polynomial, returns `n` private shares, and commits the polynomial
to obtain the public key. The trusted generator writes the public key to
`cluster.json` and one share to each `secrets/operator-<id>.json`; a node rejects
a secret whose cluster or operator identity does not match.

### 2. BTE capsule encryption

`BTD.Enc(pk, i, m)`:

1. samples PRF key `k`;
2. computes punctured key `Kp` for index `i`;
3. computes `K = g1^k` and threshold-ElGamal encrypts `K`;
4. evaluates the PRF at `i` and adds that pad to message `m` in `GT`;
5. constructs a Schnorr-like proof tying the punctured key and ElGamal
   ciphertext to the same `k` and encryption randomness; and
6. Fiat-Shamir hashes the v2 capsule domain, BTE domain/`BMax`, selected CRS
   point, public key, proof commitments, index, padded message, punctured key,
   ElGamal points, and an optional caller context.

`EncryptTxFor` sets that context, for example to the submitting address. A copy
presented with another context fails the proof. `EncryptTx` uses none and gives the
same hash input as before.

`VerifyCT` checks index bounds and the three proof equations. `AdmitBatchBounded`
checks proofs while decoding and marks the batch, so share generation and combine
do not repeat the check. Batches decoded any other way are checked in both.

### 3. Hybrid transaction encryption

`ClusterBTE.EncryptTx(rawTx, index)` bridges raw byte strings
to the group-valued construction:

1. sample a random `GT` capsule secret;
2. BTE-encrypt that secret in a capsule at the selected index;
3. hash the canonical capsule;
4. derive a 32-byte key with HKDF-SHA256 over the serialized `GT` secret and
   capsule digest;
5. encrypt raw bytes with AES-256-GCM and a random 12-byte nonce, authenticating
   the capsule digest as AAD.

The AEAD associated data is:

```text
bloc-hybrid-aad-v2 || canonicalCapsuleDigest
```

Swapping a payload or capsule invalidates GCM authentication. The same complete
ciphertext remains valid in later slots under the same public setup.

## Canonical Wire Encoding

### Outer ciphertext

`Ciphertext.MarshalBinary` emits, in order:

1. `bte-tx-v2` wire magic;
2. `uint64` length plus encoded BTE capsule; and
3. `uint64` length plus `nonce || AES-GCM ciphertext || tag`.

The suite ID is not encoded. The v2 magic, nonce/tag shape, index domain, and
absence of trailing bytes are validated during decoding. `bte-tx-v1` rejects.

### Capsule

`CT.MarshalBinary` emits:

1. big-endian `int64` puncture index;
2. seven length-prefixed points: `Gamma`, `Kp`, ElGamal `A/B`, and proof
   `Ap/Bp/Yp`; and
3. two length-prefixed proof scalars: `KHat/UHat`.

`UnmarshalCT` reconstructs each element using the initialized suite and rejects
invalid point/scalar encodings and trailing bytes. It does not independently
validate the index; outer decoding and planning do.

This Go encoding is deterministic for the current suite but is still labeled a
prototype format. It has no formal cross-language schema or independent suite
negotiation.

## Decoding, Identity, And Ownership

`DecodeBatch` is the serial-compatible wrapper around
`DecodeBatchBounded(encoded, DecodeOptions{MaxWorkers: 1})`. The bounded API
rejects `len(encoded) > BMax` before parsing any item, caps concurrent parsing,
commits successful values in canonical input order, and reports the lowest
malformed index independent of worker completion order. Empty input decodes
successfully, allowing `bloc-node` to take its explicit empty-set completion
path; planning an empty decoded batch remains an error.

Validation covers:

- supported v2 wire magic;
- capsule index in `[0,BMax)`;
- standard GCM nonce and minimum payload shape; and
- canonical end-of-input for both encodings.

`AdmitBatchBounded(encoded, contexts, options)` applies the same parsing plus the
capsule-proof check, for each item's expected context, keeps the valid ones in input order, and returns one error or nil
per input. `BatchID` then covers only the admitted items.

After every item succeeds, `DecodedBatch` calculates `BatchID` directly from
the accepted encoded slices and does not retain those slices. `Ciphertexts()`
deep-copies byte slices and every Kyber point/scalar. Later source or caller
mutation cannot alter the batch identity or subsequent planning.

`BatchID` is:

```text
SHA256(
  LibraryVersion ||
  for each ciphertext in selected order:
    uint64(len(canonicalEncoding)) || canonicalEncoding
)
```

The batch size itself is represented by the number of length-prefixed entries;
there is no separate count field in the hash preimage.

## Deterministic Batch Planning

Planning first validates every in-memory ciphertext, which protects direct
`PlanBatch` callers that bypass deserialization. It counts each puncture index
and chooses:

```text
alpha = ceil(2 * sqrt(B))
alpha = max(alpha, maximum index frequency)
alpha = min(alpha, B)
```

This is the integrated BEAT-MEV Opt-2 starting point. Items are stably sorted by
index frequency descending and original consensus position ascending. The
first layout assigns sorted items round-robin to sub-batches.

If every sub-batch has distinct indices, that layout is returned unchanged. If
a collision exists, the fallback processes the same sorted sequence and assigns
each item to the least-loaded sub-batch that has not seen its index. Equal-load
ties select the lowest sub-batch ID. Because `alpha` is at least the maximum
frequency, an eligible sub-batch should always exist. The fallback result is
validated before return.

Every `BatchItem` retains its original selected position. Sub-batch processing
may reorder work, but combine writes results back to these positions.

## Share Generation And Combination

### Share generation

`MakeShare(secret, plan, subBatchID)` extracts the sub-batch capsules and calls
`BatchDecWithShare`. The lower layer:

1. rejects more than `BMax` capsules and duplicate puncture indices;
2. verifies every BTE proof, unless admission already did;
3. homomorphically adds the threshold-ElGamal ciphertexts; and
4. multiplies the aggregate ElGamal `A` point by the operator's Shamir share.

The returned share is tagged with application operator ID, `BatchID`, and
sub-batch ID, and carries a proof that it is correct.

### Share proofs

Operator `j` holds secret `s` and has public verification key `P = s*G`. Its
share for a sub-batch is `D = s*A`, where `A` is the sub-batch's aggregate
ElGamal point. The proof shows that `P` and `D` use the same `s`
(Chaum-Pedersen, made non-interactive with Fiat-Shamir):

```text
r random;  R1 = r*G;  R2 = r*A
c = H("bloc-share-proof-v1", suite, BatchID, subBatchID, operatorID,
      clusterPublicKey, A, P, D, R1, R2)
z = r + c*s
proof = c || z                                          (64 bytes)
verify: c == H(..., z*G - c*P, z*A - c*D)
```

`VerifyShare(plan, share)` recomputes `A` from the plan, so a proof for another
batch, sub-batch, or operator fails. `SetVerificationKeys` accepts a key set only
if it has `n` keys that are one degree `t-1` sharing of the cluster public key
and match any locally held secret. `NewClusterBTE` derives the keys from its
shares; `NewNode` callers must install them.

This is the public share proof that BEAT-MEV proposes against selective
decryption attacks (section 6). Discarding a garbage AEAD payload is this
repository's addition, because the hybrid envelope is too.

### Candidate-share validation

`CombineSharesBounded` rejects a candidate whose `BatchID` differs, whose
sub-batch or operator ID is out of range, whose application operator ID is
duplicated within a sub-batch, or whose Kyber share index does not equal that
operator ID. It verifies share proofs unless the caller sets
`CombineOptions.SharesVerified`, ignores shares whose proof fails, and requires
at least `t` proven shares for every sub-batch.

### Threshold reconstruction

Proven shares interpolate to the right key, so `combineSubBatch` uses the first
`t` of them and runs once. It works as follows:

1. interpolate the aggregate threshold-ElGamal secret;
2. for each capsule, evaluate the aggregate PRF and all other punctured keys;
3. remove the BTE pad to recover the `GT` capsule secret;
4. revalidate nonce/payload shape immediately before `AEAD.Open`;
5. derive and authenticate-decrypt the raw bytes; and
6. check the committed SHA-256 plaintext hash.

Results are returned in original consensus order. If steps 4 to 6 fail for one
item, only that item gets an error: the key is certain, so its sender encrypted
garbage, and every correct node reaches the same conclusion.

`CombineSharesBounded` completes metadata preflight before starting work,
then submits one immutable job per planned sub-batch to a bounded worker pool.
Outcomes are committed in sub-batch order, so parallel completion cannot change plaintext order or the
lowest reported failure, which is returned as `SubBatchError`. Once a sub-batch
fails, no higher sub-batch starts; lower ones and work already in flight
finish.

`CombineOptions.MaxWorkers` normalizes zero to one for programmatic
compatibility. The node configuration loader separately distinguishes omission,
which becomes one, from an explicit zero or negative value, which is invalid.
The effective count for a nonempty plan is
`min(configured, sub-batches, GOMAXPROCS)`. `CombineStats` reports configured
and effective counts.

`MakeSharesBounded` generates one operator's shares for all planned sub-batches
with the same kind of worker bound. It hands shares to its caller one at a time
in sub-batch order as soon as each ordered share is ready, stops at the lowest
failing sub-batch or first caller error, and joins its workers before
returning. Zero workers means one.

## Determinism And Invariants

- Ciphertexts are probabilistic, but their accepted binary encoding is
  canonical and fixes `BatchID`.
- Cluster, slot, and index are bound in AEAD and proof context.
- Production planning revalidates the scope stored by scoped decoding.
- No sub-batch may contain a repeated puncture index.
- Existing collision-free round-robin memberships remain unchanged; only
  formerly rejected collisions use the fallback.
- Every share is scoped to one `BatchID` and sub-batch.
- Plaintext results always return to the consensus-selected order.
- Caller mutation of source bytes, decoded copies, or AEAD fields cannot change
  immutable decoded identity; mutated public plans must still fail without an
  AEAD panic.

## Validation And Failure Semantics

- Structural, version, scope, context, point/scalar, length, AEAD-shape, and
  trailing-byte errors are returned, not filtered.
- `DecodeBatch` fails on the first malformed item. `AdmitBatchBounded` instead
  drops each malformed or unproven item and reports why.
- Wrong-batch and malformed shares are errors at the library boundary. The node
  prefilters wrong-batch shares and combines only proven ones.
- A payload that does not open under proven shares is a per-item error in
  `PlaintextResult.Err`; the other plaintexts are returned.
- An empty decoded batch is valid as an ownership object but cannot produce a
  `BatchPlan`.

## Concurrency And Ownership

The cluster-facing library internally parallelizes independent planned
sub-batches within `CombineSharesBounded` and `MakeSharesBounded`; it does not
make the whole
`ClusterBTE` object generally concurrent. A node still serializes encryption
through its input lock, starts local share generation from one ACS-output
handler, and admits at most one combine through its node-level single-flight
claim. Independent BTE objects may be used by independent nodes.

Kyber objects are mutable interfaces. Pairing operands used by parallel
reconstruction are cloned at the call boundary, while public setup data remains
shared and read-only. `DecodedBatch` explicitly clones them
when returning public ciphertexts, but `BatchPlan`, `SecretShare`, and
`DecryptionShare` remain public mutable structures. Callers must not mutate a
plan being used concurrently.

## Paper Correspondence And Deviations

The lower-level construction follows
[BEAT-MEV: Epochless Approach to Batched Threshold Encryption for MEV Prevention](../../papers/BEAT-MEV.pdf):

- `PRFSetup`/`KeyGen` correspond to setup and threshold-key generation;
- `Enc` corresponds to indexed BTE encryption plus proof;
- `VerifyCT` checks the ciphertext proof;
- `BatchDecWithShare` verifies/aggregates a batch and emits one partial share;
- `BatchCombineMessages` reconstructs the batch messages; and
- `alpha = 2*sqrt(B)` corresponds to the paper's Opt-2 sub-batching experiment.

The paper's collision distribution motivates raising `alpha` to maximum index
frequency and deterministically separating repeated indices. The repository's
least-loaded fallback is an implementation repair that preserves the original
round-robin layout whenever it is already valid.

Implementation-specific adaptations and deviations are:

- source groups are swapped for BLS12-381 performance;
- raw bytes use a new AES-GCM hybrid envelope around the `GT` message;
- the canonical capsule digest is added to HKDF and AEAD AAD;
- deterministic binary encodings and `BatchID` are repository interfaces;
- the integrated API fixes Opt-2 instead of exposing normal/Opt-1/parallel
  choices;
- setup uses a serialized public artifact but still includes insecure diagonal
  elements; and
- key generation/configuration is a trusted-dealer prototype without DKG.

## Test Evidence

`be/cluster_test.go` covers:

- lower-level message recovery and proof mutation rejection;
- hybrid round trips and arbitrary threshold sets of proven shares;
- wrong/invalid extra shares and per-item payload failures;
- canonical serialization and decode/plan equivalence;
- capsule/payload substitution rejection;
- oversized, unsupported-version, trailing, malformed point/scalar, nonce, and
  payload errors;
- immutable `DecodedBatch` identity and deep copies;
- deterministic planning, repeated-index separation, collision fallback,
  preserved golden memberships, and varied frequency properties;
- threshold and metadata enforcement; and
- operator/share-index binding, and the n10/t7 case with three wrong shares; and
- canonical/malformed decoder fuzz seeds.

`be/share_proof_test.go` covers proof round trips, wrong points, proofs reused
across batch/sub-batch/operator, verification-key checks, admission, and
ciphertexts copied from another sender.

`elgamal/elgamal_test.go` covers threshold ElGamal. The inherited root benchmark
file covers normal and optimization comparison surfaces; cluster benchmarks
cover the hybrid full path and planning attribution.

Run `go test ./...` from `bte/btd-impl-main`. Benchmark and fuzz commands remain
in [TESTING.md](../../bte/btd-impl-main/TESTING.md).

The immutable issue #35 B=512 decode-worker campaign
`b512-workers-1-2-4-8-20260927` has 30 observations at each
of the 12 `(n,t)=(4,3)/(7,5)/(10,7)` × workers `1/2/4/8` leaves. Its worker-two
candidate passed every decode-p50, ≤10% bytes/allocation, and ≤5% integrated
total-slot-p50 gate against worker one. Its contract binds clean source
`b8d37043fd961f02771032da03457cfe823a5dcf`, matrix, seed, platform, 90-second
smoke harness, and 12-second deadline; accepted inputs and stage receipts are
hashed. The pre-hardening `20260925` run and nonzero sandbox EPERM control
attempt are diagnostics, not evidence. This is local-only evidence, not AWS or p99
evidence; exact summaries are owned by [TESTING.md](../../bte/btd-impl-main/TESTING.md).

## Known Limitations

- The public CRS no longer exposes setup scalars, but still includes elements
  explicitly marked insecure for real setup.
- Setup and threshold shares still come from one trusted generator rather than
  an auditable MPC ceremony and DKG.
- Public mutable plans and shares receive only partial defensive validation;
  generic callers must respect constructor invariants.
- There is no DKG, proactive resharing, committee rotation, secure deletion,
  stable cross-language wire commitment, or independent cryptographic audit.
- `SuiteID` is metadata only and is not negotiated in ciphertext encodings.
- Detailed confirmed findings and follow-up priorities are in the
  [implementation review](../../docs/archive/PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md).
