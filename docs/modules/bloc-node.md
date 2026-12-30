# `bloc-node` Implementation Architecture

## Responsibility And Non-Goals

`bloc-node` is the integration boundary for the implemented BLOC protocol. A
process represents one operator. It owns long-lived cluster/key material,
libp2p identity and connections, HTTP control state, observability collectors,
and exactly one active slot. For that slot it constructs a proposal, drives
ACS, validates and merges accepted lists, plans BTE decryption, exchanges
shares, combines plaintexts, and publishes the result.

The process is not a beacon node, execution client, Builder API server, DVT
signer, or production key-management service. Its HTTP API and evaluators are a
prototype control and evidence surface.

## Source Map

| Area | Principal source and symbols |
| --- | --- |
| CLI and trusted setup | [`internal/app/app.go`](../../bloc-node/internal/app/app.go), [`commands.go`](../../bloc-node/internal/app/commands.go): `genConfig`, `runNode` |
| Configuration | [`internal/app/config.go`](../../bloc-node/internal/app/config.go), [`types.go`](../../bloc-node/internal/app/types.go): `ConfigFile`, `Node`, `slotState` |
| Node state machine | [`internal/app/node.go`](../../bloc-node/internal/app/node.go): slot lifecycle, ACS, share, combine, result paths |
| Proposal providers | [`internal/app/provider.go`](../../bloc-node/internal/app/provider.go): direct and `mempool-http` proposals |
| Inclusion-list schema | [`internal/app/inclusion/types.go`](../../bloc-node/internal/app/inclusion/types.go), [`proto.go`](../../bloc-node/internal/app/inclusion/proto.go) |
| Canonical merge | [`internal/app/inclusion/merge.go`](../../bloc-node/internal/app/inclusion/merge.go): list/agreed/merged hashes and bounds |
| Network schema | [`proto/bloc/v1/messages.proto`](../../bloc-node/proto/bloc/v1/messages.proto), [`internal/app/codec.go`](../../bloc-node/internal/app/codec.go) |
| Operator transport | [`internal/app/transport.go`](../../bloc-node/internal/app/transport.go), [`transport_libp2p.go`](../../bloc-node/internal/app/transport_libp2p.go) |
| BTE encoding helpers | [`internal/app/crypto.go`](../../bloc-node/internal/app/crypto.go) |
| Ethereum parsing | [`internal/app/ethdemo/tx.go`](../../bloc-node/internal/app/ethdemo/tx.go): deterministic test generation and signed-byte parsing |
| HTTP/metrics | [`internal/app/node.go`](../../bloc-node/internal/app/node.go), [`metrics.go`](../../bloc-node/internal/app/metrics.go) |
| Evaluation support | `eval*.go`, `report.go`, and `tx_source.go`; operational rather than protocol-defining |

## Configuration, State, And Trust Material

### Cluster configuration

`ConfigFile` contains:

- cluster ID, slot, `N`, BTE threshold, and `BMax`;
- public CRS path and SHA-256 plus the BTE public key;
- every node's HTTP/libp2p listen and advertise addresses and peer ID;
- blockspace limits; and
- provider/network modes, including the mempool request bound.

`gen-config` requires at least four nodes, derives `F = floor((N-1)/3)`, and
defaults BTE threshold to `2F+1`. It creates a versioned `cluster.crs`, public
`cluster.json`, one trusted-dealer threshold key, static Ed25519 libp2p
identities, and `secrets/operator-<id>.json` files. Each secret file contains
only that operator's share and private identity. `run` requires `--secrets` and
rejects legacy combined config, cluster/operator mismatches, and a private key
that does not derive the configured peer ID.

`normalizeConfig` supplies compatibility defaults for old address fields,
direct provider mode, the 2,000 ms mempool request bound, libp2p, and default
transaction gas. Negative or duration-overflowing mempool bounds are rejected.
It does not fully validate `BMax`, threshold, membership uniqueness, peer-ID
correspondence, or all cross-field relationships before constructing
cryptographic state.

### Long-lived versus slot-scoped state

`Node` owns configuration, membership, the node-local `ClusterBTE`, BTE secret
share, curve suite, transport, the bounded mempool HTTP client, fault controls,
lifecycle counters, and Prometheus collectors.

`slotState` owns everything that must be fresh for one protocol execution:

- slot ID and `prepared/running/completed/failed` phase;
- one `SlotACS` and its serialization lock;
- pending encrypted candidates and deduplication set;
- immutable-use batch plan and materialization prefix;
- accepted shares and deduplication/version state;
- share-generation and combine single-flight flags;
- mutually exclusive success result or bounded terminal `SlotFailure`;
- stage timestamps and per-slot metrics.

## HTTP And Process Lifecycle

The active process exposes:

- `/healthz`: ready only after libp2p is connected to every configured peer;
- `/tx`: accept and encrypt direct candidates while the slot is prepared;
- `/slot/prepare`: replace a completed or failed slot with a strictly greater ID;
- `/slot/status`: phase, pending/plan/share state, and diagnostic ACS progress;
- `/start`: build and input the local proposal once; a synchronous terminal
  failure returns a bounded HTTP 200 failure notice so controllers proceed to
  the authoritative `/result` response;
- `/result`: HTTP 202 while pending, 200 with the stable success `Result`, or
  422 with the stable terminal failure; and
- `/metrics`: Prometheus collectors.

Requests may include `?slot=`. When present it must equal the active slot;
omitting it preserves compatibility with older evaluator clients.

`prepareSlot` holds the lifecycle write lock, requires the current phase to be
`completed` or `failed`, closes the old ACS tree, installs a fresh `slotState`,
and retains the process, HTTP server, BTE object, and libp2p mesh. The lifecycle
lock also waits for in-flight sends/handlers before replacement. A pending slot
cannot be replaced through this API.

## Proposal Construction

### Direct submissions

`handleSubmitTx` serializes submission/encryption with `inputMu` and accepts
requests only in `prepared` phase. JSON requests provide raw hex plus optional
gas and maximum fee. A non-JSON body is treated directly as raw bytes. Fee must
be a nonnegative decimal; zero gas uses the gas limit of the raw transaction, or
the configured default when the bytes are not an Ethereum transaction.

The node then stands in for the user's wallet. It derives a demo account from the
raw bytes, encrypts with puncture index `len(pending) % BMax`, and signs a
placeholder for the active slot:

```text
EncryptTxFor(raw, index, account address)
```

Resubmitting the same raw bytes maps to the same account and is ignored. The
placeholder format and its checks are described in
[Signed placeholders](#signed-placeholders).

### Mempool HTTP provider

`fetchMempoolInclusionList` requests:

```text
<mempool_url>/inclusion-list?slot=<activeSlot>
```

The response body is capped at 8 MiB. Records explicitly marked non-placeholder
are ignored. The node reads only `signed_placeholder_hex` and does not trust the
service's other fields as protocol input.

Each node uses its own `http.Client` with `Timeout` derived from
`provider.mempool_timeout_ms`. Generated and old compatible configs default to
2,000 ms. The request carries caller cancellation, covers connection and body
reading within the same bound, and is attempted once without retries. Timeout,
cancellation, and other fetch errors fail proposal preparation and are
published through the bounded terminal slot-failure boundary.

### Inclusion-list proposal

Both providers produce:

```text
InclusionList {
  slot = active slot
  operator_id = local operator
  items = signed placeholders (raw Ethereum transaction bytes)
}
```

Before proposing, the node drops entries that fail the placeholder checks and
logs `placeholder_rejected`, because other nodes would charge its list for them.
With `require_exact_count` set, an invalid entry fails the proposal instead.

### Signed placeholders

`internal/app/placeholder` parses and signs the only accepted format: an EIP-1559
transaction on chain 1337 to the stand-in penalty address `0x…b10c0001`, without
an access list, whose calldata is:

```text
"phld" | target slot (32) | target tx hash (32) | target gas (32) | ciphertext
```

`Parse` requires the active slot, a nonempty ciphertext, a gas limit that covers
the calldata floor (`21,000 + 10` per token), a tip no higher than the fee, and a
value of at least `reserved gas * max fee` and at least
`blockspace.min_penalty_gwei` (0.001 ETH by default). The minimum keeps garbage
from being almost free when fees are low. Every operator must use the same value,
or their batches differ. **Reserved gas** is the larger of the
target gas and the placeholder's own gas limit, because either transaction may end
up in the block. A placeholder for a small transaction therefore reserves more
than that transaction needs (about 73,000 gas for a 256-byte one).

A changed signed field usually does not make the signature invalid. It makes the
copy look signed by some other, random account. Such copies are rejected by the
ciphertext binding below, not by the signature.

The local diagnostic hash is canonical JSON over slot, operator, and items with
the hash field excluded. `EncodeList` transmits only the structured protobuf
fields; it does not transmit this hash. After ACS, every node recomputes hashes
from accepted content.

`startConsensus` is guarded by `startOnce`. It sets phase to `running`, builds
the proposal, optionally replaces its items with an empty list for the
`omit-proposal` test fault, protobuf-encodes it, records the proposal boundary,
and calls `SlotACS.InputBatch` through `stepACS`.

## Operator Messaging

### Protobuf envelope

Every network message is protobuf `Envelope` version 1 with application `from`,
`to`, `direct`, `kind`, `slot`, and exactly one ACS or share payload. ACS payloads
preserve slot, proposer ID, RBC message type and proof fields, or BBA epoch and
Boolean value. Share payloads carry application operator ID, hex `BatchID`,
sub-batch ID, and a serialized `G1` point.

`ProtoEnvelopeCodec` rejects unsupported versions and unknown concrete payload
types. The transport separately requires the string `kind` and protobuf oneof
to identify the same non-nil ACS or share payload before routing.

### libp2p transport

The transport creates a host from the configured static Ed25519 private key.
The compatibility and routing matrix is:

| Stream mode | Protocols | Writers per remote peer | Routing |
| --- | --- | ---: | --- |
| `fresh` | `/bloc/envelope/1.0.0` | 0 persistent | one stream per envelope |
| `persistent` | `/bloc/envelope/2.0.0` | 1 | all envelope types share one FIFO |
| `persistent-lanes` | `/bloc/envelope/3.0.0/control`, `/bloc/envelope/3.0.0/data` | 2 | READY/BVAL/AUX on control; PROOF/ECHO/share on data |

`fresh` and omitted legacy values open a logical stream over the multiplexed
persistent peer connection for each envelope; `writeAll` handles short writes,
and `CloseWrite` plus `Close` terminates the one-message stream. Both persistent
modes carry repeated `uvarint(length) || protobuf` frames. A frame length must
be nonzero and no greater than `limits.max_envelope_bytes` before allocation.

Each persistent worker, rather than a caller mutex, is the sole writer for its
stream. Its queue capacity is one, and `Send` waits synchronously for that
request's write result. Every request has an effective ten-second deadline. A
failed or uncertain write resets only its owned stream, does not replay the
envelope, and causes the next request on that stream to open a replacement.
The v2 mode has one such FIFO; lane mode has independent control and data FIFOs,
so an unwritten data frame does not occupy the control queue. This preserves
within-stream ordering and explicit backpressure; it is not a general-purpose
transport queue or delivery acknowledgement.

Each authenticated inbound v2 or v3 stream has one FIFO dispatcher behind a
bounded 32-frame handoff. The stream reader can therefore continue draining a
normal n4 ACS burst while the node's serialized ACS state machine handles an
earlier frame. The bound prevents an unbounded application queue; if it fills,
normal stream flow control reaches the sender and the existing write deadline
exposes the pressure. A v3 handler accepts only payloads assigned to its lane;
a wrong-lane frame fails closed and resets that stream without resetting or
reopening the sibling lane. Shutdown closes each handoff, drains admitted
frames in order, and waits for every dispatcher before returning.

Lower-ID peers repeatedly connect to higher-ID peers in every mode. Fresh-mode
health becomes ready once every configured peer is connected. Persistent-mode
health additionally requires peerstore support for protocol v2 and one cached
prewarmed stream per peer. Lane-mode health requires peerstore support for both
v3 protocols and both cached prewarmed writers per peer. Because libp2p
negotiates a known protocol lazily, prewarm forces each handshake and waits for
its response before marking the writer ready; it never initiates a new peer
dial. Shutdown stops admission, cancels prewarming, closes the host,
drains/fails every worker, and waits for active inbound streams plus their
dispatchers. Protocol v1 remains fresh-only, v2 remains single-persistent-only,
and v3 remains lane-only, so mixed configurations fail readiness instead of
silently changing framing.

Before reading an inbound stream, the handler maps
`stream.Conn().RemotePeer()` through the unique configured peer-ID membership
map and rejects unknown peers. After decoding, it requires `Envelope.From` to
match that authenticated operator, requires a direct envelope addressed to the
local operator, and requires a share's operator ID to match the same identity.
Outbound routing overwrites `From`, `To`, and `Direct` from local transport
state rather than trusting caller-populated fields. Both directions enforce the
shared `limits.max_envelope_bytes`; inbound reads stop at one byte beyond the
limit and reset oversized streams before protobuf decoding. Rejections use the
bounded reasons `oversize`, `decode`, `authentication`, `payload`, and `lane`.

Lane classification occurs only after payload validation and authenticated
sender binding. Unclassifiable payloads are rejected as `payload` rather than
defaulting to a lane. `persistent-lanes` is selected for issue #30's complete
three-region M5 development evaluation, but is not yet an accepted thesis
performance claim or a bandwidth optimization: payload volume, recipient
counts, protocol rounds, libp2p connection congestion, and TCP loss
head-of-line blocking remain unchanged. Headline trace-off runs still bind the
exact stream mode across the cluster, remote evaluator, phase, run, and node
artifacts.

Encoded inclusion-list proposals are independently bounded by
`limits.max_proposal_bytes` and `BMax`. The defaults are 8 MiB and 128 items;
the envelope default is 16 MiB. The separate proposal bound prevents a local
operator from creating RBC messages that configured peers cannot accept.

### Node-level routing and serialization

`handleEnvelope` drops wrong-recipient direct messages and any envelope whose
outer slot differs from the active slot before recording active-slot metrics.
ACS messages are processed under `acsMu` by `stepACS`, which performs one state
transition, atomically drains emitted messages, and consumes output before
unlocking. Network sends happen after the ACS lock is released.

Sends run in goroutines so consensus mutation is not blocked by network I/O.
Each send holds the lifecycle read lock, rechecks the active slot, applies an
optional fault delay, fills local routing fields, and records bytes only after
successful transport delivery.

## Post-ACS Processing

### 1. Accepted-list boundary

`handleACSOutput` first requires `SlotOutput.Slot == activeSlot`.
`decodeAcceptedLists` protobuf-decodes each proposer-tagged batch and requires:

- nonzero encoded list slot;
- list slot equal to the active slot; and
- `list.OperatorID == AcceptedBatch.ProposerID`.

Any failure records the existing `decode` slot-failure reason. No malformed
proposal is filtered and no replacement proposal is selected.

### 2. Agreed-set canonicalization

`NewAgreedSet` recomputes each inclusion-list hash once, sorts lists by hash
ascending and operator ID ascending, counts all proposed items, and hashes
canonical JSON over the active slot and sorted full lists. `Merge` does not
depend on this ordering or on the order in which ACS returns the lists.

### 3. Deterministic merge

`Merge` parses each distinct entry of every accepted list with the checks in
[Signed placeholders](#signed-placeholders) and ignores entries that fail. Gas,
fee, nonce, and ciphertext all come from the signed bytes. Within one list, the
first copy of an entry counts.

Candidates sort by maximum fee descending, then by signed bytes. Senders are
recovered in that order, in parallel batches of 64 using
`limits.max_decode_workers`.

**List quota.** With `m` accepted lists, each list may use at most
`ceil(maxTxs / m)` places, where `maxTxs = min(configured cap, BMax)`, and, when
a gas limit is set, `ceil(maxGas / m)` gas. The scan visits candidates in order
and, for each one:

1. skips it if its account already has a selected placeholder or it exceeds the
   remaining total gas;
2. among the lists that contain it and can still fit it, charges the list with
   the fewest used places; ties go to the first list in operator-ID order,
   rotated to start at position `slot mod m`;
3. skips it if no such list exists;
4. if its signature does not yield a sender, leaves it out but still charges that
   list, so the entry wastes only its own list's quota.

The scan stops at `maxTxs`. Unused quota is not lent to other lists, so batch
size follows demand and a corrupt list cannot inflate a quiet batch beyond its
quota. `m` counts usable lists only, including empty ones. The selected order,
gas, skipped count, and canonical `MergedSetHash` are protocol outputs.

### 4. Canonical decode and deterministic plan

The node passes selected canonical ciphertext bytes to:

```text
AdmitBatchBounded(encoded, senders, DecodeOptions{MaxWorkers: limits.max_decode_workers})
```

Any selected structural, version, index, AEAD-shape, curve, or trailing
byte error, or a capsule proof that is wrong or was made for another sender,
drops that ciphertext and records its placeholder as kept with reason
`invalid_encryption`. The merged
set is rebuilt without the dropped items, so hashes, gas, and results stay
aligned, and skipped candidates are not pulled in to refill it. Omission defaults
to one worker; an explicit count must be `1..64`. Parallel parsing still commits
in canonical order, so it does not change `BatchID` or what is dropped. A
zero-length remaining batch completes
successfully through the explicit empty-result path without a `BatchPlan` or
decryption shares.

Nonempty decoded batches call `PlanDecodedBatch`, which returns the immutable
`BatchID` plus deterministic Opt-2 sub-batches.
Planning failure records reason `planning`.

## Share Exchange And Threshold Combine

### Local shares

After committing the plan and measurement boundaries, the node calls
`MakeSharesBounded` unless the `withhold-share` fault is active. Up to
`limits.max_share_workers` goroutines generate shares, while the ACS-output
handler adds each one locally and then sends it to every other operator in
sub-batch order. Any generation, retention, or encoding error fails the slot
with reason `share`. `corrupt-share` sends a well-formed point with the wrong
value, so receivers reject it by its proof; the local copy stays correct.

`shareGenerationDone` is set only after the sub-batch loop completes. Combine
cannot start earlier even if remote threshold shares arrive during local
share generation.

`limits.max_share_workers` is optional. Omission means one worker and is not
written to generated documents, so frozen campaign inputs are unchanged. An
explicit value must be in `[1,64]`. `gen-config` and `eval-local` accept
`--max-share-workers`. The campaign identity, bundle, remote-evaluator, and
artifact-validation contracts do not carry this limit yet, so campaign bundles
use one share worker.

### Inbound shares

Before decoding a curve point, `addWireShare` requires a configured operator,
canonical 32-byte batch-ID hex, the exact encoded `G1` length, a 64-byte proof,
and a sub-batch ID in `[0,BMax)`. Authenticated envelope validation independently binds the
share operator to `Envelope.From` and the configured libp2p peer. `addShare`
then requires the Kyber public-share index to equal that operator ID.

Before planning, each configured operator may retain one batch identity and
one immutable candidate per sub-batch, bounding storage by `N*BMax`. After the
local plan exists, other batch identities and sub-batches outside the exact
plan range are pruned, reducing the bound to `N*alpha`. Byte-identical repeats
are idempotent; conflicting replacements are rejected and the first candidate
is retained.

Once the plan is known, each retained share's proof is checked outside the slot
lock, until its sub-batch has threshold proven shares. Shares that arrived before
the plan are checked right after the node sends its own shares, by at most
`limits.max_share_workers` goroutines. A share with a wrong proof is counted as
rejected with reason `proof` and stays retained as invalid, so the operator
cannot send another for the same sub-batch. Accepted and fixed-category rejected counters never include
attacker-controlled metric labels.

### Combine single-flight

`claimCombine` starts at most one reconstruction when:

- a plan exists;
- local share generation is finished;
- no result, failure, or combine attempt exists; and
- distinct configured operators have proven shares reaching threshold in every
  sub-batch.

It snapshots the plan, materialization prefix, and proven shares. The BTE library
combines each sub-batch once from the first threshold shares by operator ID,
while a bounded worker pool may process independent sub-batches concurrently.
Worker completion order does not change original-position output or the lowest
reported failing sub-batch.

A ciphertext whose proof is valid but whose payload does not open is discarded:
its position holds an `ERROR:` entry, `undecryptable_ciphertexts` counts it, and
its placeholder is kept with reason `undecryptable`.
This is safe because the shares are proven, so the key is right and every correct
node discards the same item. An error from the combine itself is terminal with
reason `combine`.

Every operator's public verification key is in `cluster.json` as
`nodes[].bte_verification_key_hex`. A node refuses to start if a key is missing,
if the keys are not one sharing of the cluster public key, or if its own secret
does not match its key. `gen-config` and `gen-ec2-config` write the keys;
`materialize-campaign-config` derives them from the verified bundle secrets.
Older configs must be regenerated, and all nodes must be upgraded together
because shares without a proof are rejected. `max_combine_attempts_per_sub_batch`
is still accepted but has no effect, and `share_subset_attempts` is one per
sub-batch.

`limits.max_combine_workers` is omitted-to-one compatible. New configuration
must reject an explicit zero, negative value, or value above the repository
bound. For a nonempty plan, runtime effective workers are capped by configured
workers, planned sub-batches, and `GOMAXPROCS`. Slot metrics and evaluator
artifacts retain both configured and effective values.

## Materialization And Results

Successful BTE combine returns raw bytes in selected consensus order. For each
item the node records raw hex and SHA-256, then parses a signed Ethereum
transaction with go-ethereum, requires a nonzero chain ID, and recovers the
sender.

The transaction must have the hash and gas limit its placeholder promised. If it
does not parse or match, its entry holds an `ERROR:` string and its placeholder is
kept with reason `transaction_mismatch`. The slot still completes, and the batch
is not refilled.

`kept_placeholders` lists every placeholder that no transaction replaced, with its
account, penalty in wei, and reason. This only records the outcome: there is no
penalty contract, block, or execution client. The decrypted transaction's sender
and nonce are not compared with the placeholder's, because the prototype's test
transactions and mock placeholders are signed by different accounts.

The final `MaterializedTransactionSet` records slot, agreed/merged identities,
selected gas, placeholder hashes, kept placeholders, plaintext hashes/hex, and
parsed Ethereum summaries. `Result` adds node ID, `BatchID`, ciphertext count, total latency,
and the finalized metrics snapshot.

## Opt-In ACS Diagnostic Evidence

`diagnostics.acs_trace=true` enables the bounded hbbft trace for each new slot;
omitting it preserves the legacy result shape and execution path. Local config
generation accepts `--acs-trace`, and `eval-suite --acs-trace` propagates the
flag to both isolated and generated persistent clusters. Final VM campaigns
enable the same setting through topology materialization.

Every newly traced node result carries `bloc-acs-trace/v3`; the artifact reader
continues to accept historical v1/v2 results. Evaluator output retains aggregate
columns in `node_measurements.csv` and one deterministic JSONL record per
`(measurement_block, run_id, node_id, slot)` in `acs_trace.jsonl`. Version 3
admits each outbound ACS send synchronously when the state machine emits it,
seals admission at local ACS output, and finalizes after every admitted send has
terminated. Per-subtype `pending_at_decision` is the immutable count captured at
the seal; it is not reduced as sends finish. A final record requires
`scheduled_count = terminal_count = send_count + send_failure_count`.

Successful-send totals and maxima cover encode, queue wait, stream open, write,
and finalization, plus open/reuse counts for each ACS message subtype. A failed
send increments only the bounded failure counter so partial phase timings
cannot be mistaken for delivered work. Fresh-mode finalization is local
`CloseWrite`/`Close`; persistent modes have no per-message finalization. These
phases describe sender-side completion, not remote receipt or an ACS-progress
acknowledgement. Each RBC trace also records `echo_quorum` or `ready_relay` as
the first READY trigger, with its matching ECHO/READY counts before local
self-admission.

Trace-enabled result publication waits until both the materialized result and
the sealed trace are final. This publication gate does not change `ACSUS`,
protocol progress, merge/plan, share generation, or materialization boundaries;
trace-disabled result behavior is unchanged. A completed trace-enabled slot
cannot be replaced while its admitted send accounting remains unfinished.

The validator rejects missing or duplicate node records, unsupported schemas,
negative or impossible offsets, proposer membership errors, incomplete message
subtypes, aggregate/detail mismatches, failed-send contamination of successful
phase aggregates, open/reuse count mismatches, and failure to reconcile node
receipt with the existing `acs_us` interval. Failed attempts remain in raw
artifacts but never enter successful latency distributions.

Trace offsets are local to one process. They support within-node milestone and
wait attribution; they do not support cross-host timestamp subtraction.
Concurrent RBC/BBA instance offsets must not be presented as an additive stage
stack.

## Fail-Closed And Empty-Slot Behavior

Failures during proposal construction, ACS input, planning, share generation,
or combine call `markSlotFailed`. Bad data from another operator does not: bad
lists and ciphertexts are dropped (`rejected_lists`, `rejected_ciphertexts`), and
payloads that do not open are discarded (`undecryptable_ciphertexts`). The first call atomically fixes phase `failed` and stores
`SlotFailure{slot, reason, failed_at_unix_nano}`; later calls and late success
paths cannot replace that outcome. Reasons are normalized to the bounded
`proposal`, `acs`, `decode`, `planning`, `share`, `combine`, or `unknown`
labels. `/result` returns the same HTTP 422 failure on repeated reads, while
`/slot/status` includes it for diagnostics. Local, persistent, and remote
evaluators stop polling on 422, retain the bounded reason in JSON/JSONL and both
CSV formats, emit a run-level row even when no node succeeded, and exclude the
failed observation from latency summaries.

Some inbound ACS/share errors are only logged and do not call
`markSlotFailed`, because another valid message may still allow progress.

An empty selected merge is a successful slot. It preserves agreed/merged hashes
and gas, records zero ciphertext/share/combine work, publishes empty plaintext
arrays and an empty `BatchID`, marks metrics finalized, and transitions to
`completed`.

## Determinism And Cross-Module Invariants

- One active slot owns all mutable protocol state.
- Accepted list slot/operator metadata must agree with the ACS wrapper.
- Canonical list hashing and sorting precede merge.
- Merge order, list quotas, and bounds determine the only ciphertext order passed to BTE.
- The provider verifies public/corpus/prefix provenance before proposal
  decoding. Slot remains bound by lists, ACS, envelopes, and node state.
- `BatchID`, sub-batch memberships, and original positions must match at every
  correct operator.
- Only matching-batch, in-range sub-batch shares reach BTE combine.
- Share candidates are keyed by authenticated operator. Before planning, each
  operator may establish one batch identity and one candidate for each of at
  most `BMax` sub-batches; after planning, mismatched candidates are pruned and
  the bound becomes one candidate per operator for each of `alpha` sub-batches.
- Identical share retransmissions are idempotent. A conflicting second point
  for the same operator/sub-batch is rejected without replacing the first.
- Only proven shares count toward the threshold, so each sub-batch is combined
  once per slot.
- Combine worker concurrency is bounded; parallel completion preserves the lowest
  reported failure.
- Results preserve selected order even though cryptography executes by
  sub-batch.
- Old-slot envelopes are discarded before metrics and state mutation.

## Concurrency And Ownership

- `lifecycleMu` prevents slot replacement while handlers and sends use the
  current embedded `slotState`.
- `inputMu` serializes direct submissions and proposal freeze.
- `acsMu` serializes the non-thread-safe, consumptive ACS transition boundary.
- `slotState.mu` protects phase, pending data, plan, shares, result, and metrics.
- `startOnce` prevents duplicate proposal input.
- `combineInFlight` plus `shareVersion` provides single-flight combine with
  useful retry semantics.
- The node treats a returned BTE plan as immutable after publication to slot
  state.

## Observability Boundary

The protocol stage timestamps are monotonic `time.Time` values; Unix timestamps
are evidence fields. Exported microsecond intervals are proposal preparation,
ACS, ACS-output decode, agreed-set construction, merge, ciphertext decode,
batch planning, share generation, threshold wait, combine, materialization,
commit-to-plaintext, and total slot.

Share generation and threshold wait can overlap, so all stage values are event
intervals rather than a universally additive decomposition. Exact measurement
and experiment acceptance semantics are in
[VALIDATION.md](../../docs/VALIDATION.md). Generic evaluator workflow is in
[WORKFLOWS.md](../../docs/WORKFLOWS.md); environment-specific deployment is in
the matching `deploy/*/README.md`.

`combine_us` remains wall-clock time from threshold availability through the
bounded combine return. It is neither divided by effective workers nor
reported as aggregate CPU time.

`ciphertext_decode_us` is likewise wall-clock elapsed time; evaluator manifests
and run/node rows record both configured and effective decode-worker counts.
The retained immutable issue #35 local smoke uses a 90-second startup harness
but keeps the 12-second slot deadline, so startup tolerance is not a deadline
change. Accepted worker-one/two artifacts also require an exit-zero receipt,
complete evaluator raw files, and matching configured/effective worker
provenance; interrupted attempts remain diagnostic-only.

## Paper Correspondence And Deviations

The repository's [BLOC paper](../../papers/BLOC_Final.pdf) supplies the
top-level encrypted-proposal/agreement/decryption concept. The node implements
that concept as an external sidecar and local materialization surface rather
than integrating with a beacon/execution client or DVT signing protocol.

Consensus details and deviations from HoneyBadger are in
[hbbft.md](../../docs/modules/hbbft.md). BEAT-MEV mapping, setup shortcuts, and
cryptographic limitations are in [bte.md](../../docs/modules/bte.md). The
sidecar-specific additions are the slot lifecycle, application wire envelopes,
canonical merge identities, scoped BTE boundary, share gossip, and evaluator
metrics.

## Test Evidence

Current `bloc-node` tests cover:

- v2 public/secret config separation, legacy rejection, CRS loading, operator
  binding, peer-key derivation, and libp2p-only enforcement;
- protobuf round trips for every ACS/share payload and inclusion lists;
- placeholder format, checks, and a signed vector shared with `mempool-il`;
- deterministic merge, bounds, invalid candidates, duplicates, one placeholder per
  account, and empty selection;
- list quotas (`inclusion/merge_quota_test.go`): fee flooding with the maximum
  number of corrupt operators at n=4/7/10, gas hogging, unsigned entries, quiet
  batches, charging and slot ties, and independence from list order;
- accepted-list slot/proposer checks and wrong `SlotOutput` slot rejection;
- mempool signed-placeholder adaptation and rejection of invalid ones;
- strictly increasing completed-slot replacement, stale-envelope metrics,
  in-flight-send drain, and serialized ACS stepping;
- slot-status ACS diagnostics;
- share filtering, combine threshold admission, single-flight, per-operator
  retention bounds, conflicting-duplicate rejection, and successful-result
  finality;
- one corrupt operator (`byzantine_test.go`): withheld, wrong, and early shares,
  unusable lists, malformed or copied ciphertexts, payloads that do not open or
  hide another transaction, and a list
  that floods the batch with high-fee garbage;
- deterministic signed Ethereum test transactions;
- authenticated envelope/share sender validation, complete transport writes,
  fresh/v1, persistent/v2, and lane/v3 protocol separation, hostile frame
  lengths, subtype routing, independent bounded lane queues, wrong-lane
  rejection, mixed-mode failure, no-replay lane-local stream replacement,
  readiness, shutdown, and HTTP connection reuse;
- trace-v3 synchronous admission, sealing/finalization, immutable
  pending-at-decision counts, exactly-once terminal accounting, slot isolation,
  result-publication gating, and READY trigger context; and
- evaluator scheduling, consistency, metrics boundaries, and artifact policy.

The suite tests sender binding, exact/oversized envelope reads, outbound size
rejection, proposal bounds, and share retention/pruning.
It also covers pending/success/failure/wrong-slot result reads, repeated failure
reads, failed-slot replacement, late-success rejection, evaluator 422 handling,
failure/success-before-start ordering, synchronous start failure routing,
legacy `eval-local` failure rows, and failure exclusion from latency summaries.
Provider coverage includes success, ordinary HTTP errors, caller cancellation,
blocking-server timeout, invalid bounds, and old-config defaulting.
It does not yet exercise an oversized malicious remote stream end-to-end.

Run `go test ./...` from `bloc-node`.

## Known Limitations

- Setup and operator secrets still originate at one trusted generator; this is
  isolation for the prototype deployment, not DKG or hardened key custody.
- The public CRS still includes inherited insecure diagonal elements.
- Placeholders are not checked against Ethereum state. An account may be empty, or
  its maximum fee may be below the base fee, and then its placeholder could not be
  charged. Until such a check exists, garbage from empty accounts is free, and
  only the list quota limits a corrupt operator. Decision 0043 describes the
  missing check. Dropped items are not refilled.
- The penalty contract is designed but not built, the decrypted transaction's
  sender and nonce are not compared with its placeholder, and unused reserved gas
  is not charged.
- The minimum penalty is one fixed amount. It does not deter an attacker who gains
  more from a spoiled block than the garbage costs (decision 0044).
- An entry that claims more gas than one list quota is never selected, and an
  operator that alone holds many entries can place only its quota per slot.
- There is no slot deadline. A slot still waits if ACS does not decide or fewer
  than `2f+1` operators send correct shares.
- Ethereum validation is syntactic only and invalid raw bytes still produce a
  completed result with per-item errors.
- There is no execution payload, Builder API, DVT signing, slashing,
  execution-state validation, DKG, or secure key store.
- The `omit-proposal` fault proposes a valid empty list; it does not simulate a
  network-silent proposer.
- Confirmed review findings and priorities are in
  [PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md](../../docs/archive/PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md).
