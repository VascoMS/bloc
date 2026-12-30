# Architecture

## Retained local decode evidence

Issue #35's local B=512 decode campaign is outside the protocol path but binds
its performance artifact to a clean source contract. The contract fixes the
matrix, seed, persistent-lanes mode, worker schedule, platform, 90-second
evaluator harness, and unchanged 12-second slot deadline. Only exit-zero,
strictly complete benchmark and evaluator attempts are promoted to accepted
inputs; their hashes and final checksums are checked before report-only output
is rebuilt. This is evidence provenance, not an AWS authorization or a protocol
timing change.

## Purpose

BLOC is a thesis prototype for agreeing on encrypted transaction placeholders
before revealing their plaintexts. Operators construct slot-scoped proposals,
run an Asynchronous Common Subset (ACS) protocol, derive the same bounded and
ordered ciphertext batch, and release threshold-decryption shares only for that
agreed batch.

This document owns the system-level view: module boundaries, end-to-end
handoffs, trust assumptions, protocol identities, and cross-module invariants.
Implementation details live in the module deep dives:

- [`mempool-il`](../docs/modules/mempool-il.md)
- [`hbbft` and the BLOC slot adapter](../docs/modules/hbbft.md)
- [Batched threshold encryption](../docs/modules/bte.md)
- [`bloc-node` integration](../docs/modules/bloc-node.md)

Generic process and experiment naming live in
[WORKFLOWS.md](../docs/WORKFLOWS.md), evidence definitions remain in
[VALIDATION.md](../docs/VALIDATION.md), and environment-specific commands live
in the matching `deploy/*/README.md`.

## Implemented Boundary

The implemented path provides:

- deterministic construction of encrypted inclusion-list proposals;
- one slot-scoped ACS instance per operator;
- deterministic post-ACS canonicalization, merge, and BTE batch planning;
- one threshold-decryption share per planned sub-batch;
- reconstruction of raw signed Ethereum transaction bytes; and
- JSON results plus bounded Prometheus and evaluator measurements.

The prototype does not provide a production DVT or block-building system. It
does not implement DKG, isolated production key custody, a cryptographic common
coin, execution-client validation,
Builder API compatibility, proposer signing, slashing, or PBS enforcement.
The current security and protocol-completeness gaps are recorded in the
[implementation review](../docs/archive/PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md).

## Trust And Fault Model

The ACS code is configured for `N` operators and `F = floor((N-1)/3)`, with the
intended asynchronous Byzantine assumption `3F < N`. Each proposer owns one RBC
and one BBA instance. The BTE threshold defaults to `2F+1` when configuration is
generated, but it is an independently configured value.

The paper model assumes authenticated asynchronous channels, an unpredictable
common coin, correctly generated cryptographic public parameters, and operators
that hold only their own secret shares. The prototype only partially realizes
those assumptions. The active transport binds envelope and share sender claims
to the authenticated configured libp2p peer, and generated configuration gives
each operator only its own BTE share and libp2p private key. BBA still uses an
epoch-parity placeholder coin, setup is trusted-dealer rather than DKG/MPC, and
the public CRS deliberately retains inherited insecure diagonal elements.
These differences prevent a production-security claim.

## System Components

```mermaid
flowchart LR
    source["External submitter or evaluator"]
    mempool["mempool-il\nsource normalization and list building"]
    nodes["bloc-node operators\nslot lifecycle and integration"]
    acs["sbc/hbbft\nRBC + BBA + ACS"]
    bte["bte/btd-impl-main\nencrypt, plan, share, combine"]
    result["Materialized slot result"]

    source -->|"encrypted placeholder txs (intended)"| mempool
    source -.->|"raw corpus (replay adapter only)"| mempool
    source -.->|"raw direct submissions (test only)"| nodes
    mempool -->|"encrypted placeholder candidates"| nodes
    nodes -->|"proposal bytes and ACS messages"| acs
    nodes -->|"ciphertexts and decryption shares"| bte
    acs -->|"accepted proposer batches"| nodes
    bte -->|"ordered raw transaction bytes"| nodes
    nodes --> result
```

`mempool-il` is an external candidate-data service, not a consensus
participant. `hbbft` treats application proposals as opaque bytes. The BTE
library does not decide transaction inclusion or order. `bloc-node` owns the
cross-module protocol and is the only component that turns an ACS result into a
materialized slot result.

## End-To-End Protocol

```mermaid
sequenceDiagram
    participant S as Submitter or evaluator
    participant M as mempool-il
    participant N as bloc-node operator
    participant A as SlotACS
    participant B as Operator-local ClusterBTE library
    participant P as Peer operators

    alt intended confidentiality boundary
        S->>S: EncryptTx using public cluster material
        S->>M: encrypted placeholder transaction
        M-->>N: encrypted placeholder candidates
    else measured immutable-corpus adapter
        S->>S: encrypt and self-check corpus before startup
        S->>M: cluster-specific encrypted-corpus artifact
        M-->>N: requested immutable ciphertext prefix
    else prototype direct evaluator adapter
        S->>N: raw transaction bytes and metadata
        N->>N: call EncryptTx for synthetic testing
    end
    N->>A: protobuf inclusion-list proposal
    A->>P: slot-scoped RBC and BBA messages
    P-->>A: slot-scoped RBC and BBA messages
    A-->>N: ordered accepted proposer batches
    N->>N: validate, canonicalize, merge, and bound
    N->>B: DecodeBatch and PlanDecodedBatch
    N->>B: MakeShare for each sub-batch
    N->>P: BatchID-scoped decryption shares
    P-->>N: BatchID-scoped decryption shares
    N->>B: CombineSharesBounded at threshold
    B-->>N: plaintexts in consensus order
    N->>N: parse Ethereum transactions and publish result
```

`ClusterBTE` is an in-process Go library object, not a remote cluster service.
The first branch is the intended confidentiality boundary: a submitter can
encrypt with public cluster material before any mempool service or operator sees
the target plaintext. The other two branches are prototype scaffolding.
For measured runs, `mempool-il` loads a cluster-specific artifact that was
encrypted and fully decrypted as an offline self-check before startup. It
serves immutable nested prefixes and never sees plaintext or encrypts during a
timed slot. The direct evaluator `/tx` path remains development scaffolding.

### Stage Handoffs

| Stage | Owner | Input | Output and identity | Network activity | Failure behavior |
| --- | --- | --- | --- | --- | --- |
| Source ingestion | `mempool-il` or `bloc-node` | RPC candidates, corpus entries, or direct raw bytes | Normalized candidate metadata | RPC/HTTP outside consensus | Source errors prevent proposal construction or polling refresh |
| Hybrid encryption | Submitter-side BTE or offline corpus generator | Raw bytes, coordinated prototype index, public BTE setup | `bte-tx-v2` capsule plus AEAD payload | None inside BTE | Encryption, proof, self-check, or serialization error rejects the artifact |
| Proposal construction | `bloc-node` | Local encrypted candidates | Protobuf `InclusionList(slot, operator, items)`; local canonical JSON hash is diagnostic before ACS | Proposal becomes RBC input | Provider/encoding failure publishes a bounded terminal slot failure |
| Reliable broadcast | `hbbft` RBC | One opaque proposal per proposer | Available proposal bytes associated with proposer ID | PROOF, ECHO, and READY messages | Invalid/duplicate messages are rejected; no timeout exists in the asynchronous core |
| Binary agreement and ACS | `hbbft` BBA/ACS | RBC completion signals and BBA messages | Common subset of proposer IDs and proposal bytes | BVAL and AUX messages | ACS waits for all BBA decisions and every truthy RBC result |
| Accepted-list decoding | `bloc-node` | Proposer-tagged ACS output | Lists whose slot equals the active slot and operator equals proposer | None | A malformed, mismatched, or oversized (more than `BMax` items) list is dropped and counted; the slot continues |
| Agreed-set construction | `bloc-node` inclusion package | Accepted lists | Canonically sorted lists and `AgreedSetHash` | None | Pure deterministic transformation |
| Merge and bounds | `bloc-node` inclusion package | Accepted lists, slot, and limits | Ordered unique ciphertext prefix, `MergedSetHash`, gas and count totals | None | Invalid candidates and those beyond every containing list's quota are skipped; malformed selected BTE data is dropped by the next stage |
| Ciphertext decode and plan | BTE | Ordered canonical ciphertext bytes | Immutable decoded batch, `BatchID`, `alpha`, and deterministic sub-batches | None | A ciphertext that does not parse or whose validity proof fails is dropped before planning and not refilled; an empty remainder completes successfully |
| Share generation | BTE plus `bloc-node` | Secret share and one planned sub-batch | `DecryptionShare(operator, BatchID, subBatchID, point, proof)` | Direct share envelopes | Share generation error fails the slot; configured withholding sends nothing |
| Threshold combine | BTE | Plan and candidate shares | Raw plaintext bytes restored to original positions | None | Requires threshold proven shares per sub-batch and combines each sub-batch once; a transaction that still does not open is discarded as a per-item error |
| Materialization | `bloc-node` | Ordered raw bytes | `MaterializedTransactionSet` and `Result` | HTTP result/metrics only | A transaction that does not open or match its placeholder is reported per item, the placeholder is recorded as kept, and the slot still completes |

## Canonical Identities And Ordering

Several different hashes exist and are not interchangeable:

| Identity | Definition | Owner |
| --- | --- | --- |
| Placeholder hash | Ethereum transaction hash of the signed placeholder | `bloc-node/internal/app/placeholder` |
| Inclusion-list hash | SHA-256 of canonical JSON containing slot, operator, and items; the hash field itself is excluded | `bloc-node/internal/app/inclusion` |
| Agreed-set hash | SHA-256 of canonical JSON over lists sorted by list hash then operator ID | `bloc-node/internal/app/inclusion` |
| Merged-set hash | SHA-256 over slot, selected ordered placeholders, and selected gas | `bloc-node/internal/app/inclusion` |
| `BatchID` | SHA-256 over library version and length-prefixed canonical ciphertext encodings in selected order | BTE |
| Corpus identities | SHA-256 identities for the plaintext master/prefixes and encrypted corpus/prefixes | Offline corpus manifest and evaluator evidence |

ACS output is first ordered by proposer ID by the slot adapter. `bloc-node` then
recomputes list identities and sorts accepted lists by list hash and operator ID
before hashing the agreed set. Merge orders valid candidates by effective fee
descending, then signed bytes, keeps one placeholder per account, and
then applies the configured transaction, gas, and `BMax` bounds and an equal
quota of places and gas per accepted list. The resulting order is the
only input order used to compute `BatchID` and original positions.

## Cross-Module Invariants

- **Slot and proposer binding:** network envelopes, `SlotMessage`, `SlotOutput`,
  accepted inclusion lists, and shares match the active slot; each accepted
  list's operator must equal its ACS proposer. Ciphertext validity is epochless.
- **Cluster routing:** nodes derive `PublicConfigID` from their loaded BMax, CRS
  digest, suite, and public key and reject a corpus with different provenance.
  The canonical capsule digest binds HKDF and AEAD AAD.
- **Opaque consensus payload:** ACS decides bytes and proposer membership. It
  does not parse inclusion lists, merge candidates, plan BTE batches, or release
  shares.
- **Deterministic selected set:** every correct operator must derive identical
  agreed-list order, merge order, blockspace prefix, canonical ciphertext bytes,
  and `BatchID` before releasing shares.
- **Distinct puncture indices:** no BTE sub-batch may contain the same index
  twice. `alpha` is at least `ceil(2*sqrt(B))` and at least the maximum index
  frequency; the deterministic fallback repairs round-robin collisions.
- **Share scope:** only shares matching the local `BatchID` and a valid
  sub-batch count toward threshold reconstruction. The authenticated operator
  must match the public-share index, and only one candidate per
  operator/sub-batch is retained.
- **Bounded resources:** shared cluster limits cap encoded proposals and every
  inbound/outbound libp2p envelope. Pre-plan share state is bounded by
  `N*BMax`, post-plan state by `N*alpha`, and each operator gets one share
  check per sub-batch. Combine concurrency is bounded by
  `min(configured workers, planned sub-batches, GOMAXPROCS)`; omission preserves
  the historical one-worker path.
- **Bounded decode:** selected ciphertext decoding uses a separate bounded
  worker count. One worker is serial-compatible; concurrent decode preserves
  canonical input order and reports each malformed input by index, so it cannot
  change `BatchID` or which ciphertexts are dropped.
- **Deterministic parallel combine:** workers may complete sub-batches in any
  order, but plaintexts are committed by sub-batch/original position. The
  lowest failing sub-batch wins and no higher sub-batch starts after a failure.
- **Bounded share generation:** a separate worker count bounds concurrent local
  share generation; shares are still retained and sent in sub-batch order.
- **Proven shares:** every share carries a proof that it was made with the
  sender's key, checked against the public verification keys in the cluster
  config. Only proven shares count toward the threshold, so any `2f+1` of them
  give the right key and every correct node opens the same transactions.
- **Ownership:** successful decoding fixes `BatchID` from accepted wire bytes;
  later caller mutation cannot change decoded ciphertexts or planning identity.
- **Garbage is dropped, not fatal:** ACS agrees on bytes, not on their
  validity. A bad list, an unparsable ciphertext, or a ciphertext with a wrong
  validity proof is dropped before planning; a payload that does not open under
  the proven key is discarded after combining. Each rule depends only on agreed
  bytes and shared config, so correct nodes drop the same items. Dropped items
  are not replaced from skipped candidates.
- **Signed placeholders:** a list entry is only the signed Ethereum transaction
  that carries the ciphertext. Every node reads sender, gas, and fee from it, so
  an operator cannot change them for another user's transaction. The placeholder
  sends ETH worth at least its reserved gas times its maximum fee, and never less
  than a minimum all operators share, to a penalty contract. It only counts in
  its target slot.
- **Ciphertext bound to its sender:** the capsule proof covers the address that
  signed the placeholder. A ciphertext copied into another account's placeholder
  is dropped before decryption, so it is never revealed that way.
- **A placeholder stays unless its transaction replaces it:** after decryption
  the transaction must match the hash and gas limit its placeholder promised.
  Otherwise the result records the placeholder and its penalty. No contract
  exists yet and nothing is charged; account balance, base fee, and the sender
  and nonce of the decrypted transaction are not checked.
- **Equal quota per accepted list:** high fees and gas cannot let one
  operator fill the batch. Each accepted list can use at most its equal part of
  the places and gas, and unused quota is not lent. At most `F` of at least
  `2F+1` accepted lists are corrupt, so garbage they list stays a minority of a
  full batch when the ceiling is much larger than `N`. Quotas round up, so the
  bound is looser for a ceiling close to `N`.
- **One active slot:** a process replaces slot state only after the previous
  slot completes and the new slot identifier is strictly greater. Old envelopes
  are discarded before active-slot metrics are updated.

## Supporting Systems

The HTTP control API, persistent evaluator, remote evaluator, Prometheus
collectors, Docker/VM deployment files, and latency charts measure or operate
the protocol but do not define its identities or decisions. Metric intervals
and experiment acceptance rules are specified in
[VALIDATION.md](../docs/VALIDATION.md). Local module commands remain in module
READMEs; container and VM procedures live under `deploy/*/README.md`.

## Canonical References

- Module implementation details: [`docs/modules/`](../docs/modules/)
- Current milestone and evidence posture: [STATUS.md](../docs/STATUS.md)
- Major design rationale: [DECISIONS.md](../docs/DECISIONS.md)
- Shared terminology: [GLOSSARY.md](../docs/GLOSSARY.md)
- Source research: [`papers/`](../papers/)
