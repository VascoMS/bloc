# Decisions

Use this file for major architecture, protocol, and workflow decisions.

## Entry Format

```md
## 000X. Decision title

- Date: YYYY-MM-DD
- Status: Proposed | Accepted | Superseded
- Context:
- Options considered:
- Decision:
- Rationale:
- Consequences:
- Related files:
```

## 0001. Use a slot-scoped ACS adapter instead of the old HoneyBadger driver

- Date: 2026-06-21
- Status: Accepted
- Context: The original `hbbft` top-level driver owns a local transaction buffer and recursively advances epochs, which does not match the BLOC need for one slot, one candidate batch per participant, and one common-subset result.
- Options considered: Reuse the old HoneyBadger driver directly; patch HoneyBadger in place; add a separate slot-scoped adapter over ACS.
- Decision: Add a dedicated slot-scoped adapter that wraps one ACS instance per slot and leaves post-agreement processing outside the ACS core.
- Rationale: This preserves the consensus core while giving `bloc-node` a clean boundary for externally supplied candidate batches and deterministic post-agreement processing.
- Consequences: The repo now has two conceptual top-level paths in `hbbft`: the original driver and the BLOC slot path. Documentation must make that distinction explicit.
- Related files: `sbc/hbbft/bloc_slot.go`, `docs/modules/hbbft.md`

## 0002. Use deterministic batch planning and proposer ordering after consensus

- Date: 2026-06-21
- Status: Accepted
- Context: ACS outputs accepted proposer payloads, but block materialization and decryption require every honest operator to compute the same ordered encrypted set and the same sub-batch layout.
- Options considered: Preserve raw map iteration; rely on input order from runtime behavior; sort deterministically and compute a shared `BatchPlan`.
- Decision: Deterministically order accepted proposer batches and compute a deterministic `BatchPlan` from the consensus-fixed ciphertext list.
- Rationale: Ordering and sub-batching must not depend on runtime map iteration or transport timing.
- Consequences: Any change to ordering or planning rules must be treated as protocol-significant and validated for reproducibility.
- Related files: `bloc-node/internal/app/inclusion/merge.go`, `bte/btd-impl-main/be/cluster.go`

## 0003. Use hybrid BTE payload encryption for raw transaction bytes

- Date: 2026-06-21
- Status: Accepted
- Context: The BEAT-MEV primitive encrypts messages in `GT`, while the BLOC prototype needs to carry raw Ethereum transaction bytes.
- Options considered: Restrict payloads to group-encoded data; design a separate placeholder-only abstraction; use hybrid encryption with a BTE-encrypted capsule secret and AEAD payload.
- Decision: Use a hybrid design where BTE encrypts a capsule secret and AES-GCM protects the raw transaction bytes.
- Rationale: This keeps timing-of-release in the threshold cryptography while allowing realistic byte payloads for the prototype.
- Consequences: Payload integrity depends on both successful threshold reconstruction and the committed plaintext hash check.
- Related files: `bte/btd-impl-main/be/cluster.go`, `docs/modules/bte.md`

## 0004. Combine any valid threshold share subset instead of depending on a fixed share order

- Date: 2026-06-21
- Status: Accepted
- Context: In practical separate-process runs, nodes can collect more than `t` candidate shares and some subsets may be invalid or target the wrong batch.
- Options considered: Always use the first `t` shares; sort into one fixed subset; filter by batch and try valid threshold subsets until reconstruction succeeds.
- Decision: Filter by the local agreed batch and sub-batch, then combine any valid threshold subset rather than targeting a fixed operator set.
- Rationale: Threshold correctness should not depend on one hard-coded operator ordering, and wrong-batch shares must never count toward reconstruction.
- Consequences: Share combination logic is more defensive, and public share-verifiability remains a future hardening step.
- Related files: `bloc-node/internal/app/node.go`, `bte/btd-impl-main/be/cluster.go`, `docs/modules/bloc-node.md`, `docs/modules/bte.md`

## 0005. Standardize operator messaging on libp2p streams

- Date: 2026-06-24
- Status: Accepted
- Context: The legacy TCP backend opened one operating-system connection per envelope and produced socket exhaustion during the repeated M1 campaign. Maintaining raw TCP and libp2p also doubled the transport matrix without representing two target deployment architectures.
- Options considered: Add persistent framing to the raw TCP backend; retain TCP only for compatibility; remove raw TCP and rely on direct libp2p streams.
- Decision: Remove the raw TCP/gob transport and carry all addressed ACS and decryption-share messages as protobuf envelopes over libp2p streams.
- Rationale: libp2p already provides persistent authenticated peer connections and multiplexed streams over the configured TCP multiaddresses, avoiding custom connection management while preserving explicit message accounting.
- Consequences: `tcp` configurations and transport-selection CLI flags are intentionally unsupported; M1 contains nine libp2p scenarios and 315 runs; historical TCP result files remain chart-readable.
- Related files: `bloc-node/internal/app/transport_libp2p.go`, `bloc-node/internal/app/eval_suite.go`, `docs/VALIDATION.md`

## 0006. Measure repeated slots on persistent local clusters

- Date: 2026-06-24
- Status: Accepted
- Context: Per-run process isolation spent roughly 12–15 seconds rebuilding configuration, BTE state, processes, and the libp2p mesh around a protocol path normally completing in under three seconds.
- Options considered: Keep every sample process-isolated; keep all operator-count clusters concurrently; run one persistent cluster at a time and replace only slot-scoped state.
- Decision: M1 runs one persistent cluster per operator count, executes one active slot at a time, and creates and closes a fresh ACS state machine for every sample. Isolated execution remains available explicitly.
- Rationale: This removes unrelated setup from campaign wall time without mixing consensus, share, transaction, result, or metric state between observations, and avoids contention from 21 simultaneously active node processes.
- Consequences: M1 ordering is seeded within each operator-count group; cluster startup, preparation, and submission are reported separately; a failed slot is retained and its cluster is restarted before further measurements.
- Related files: `bloc-node/internal/app/node.go`, `bloc-node/internal/app/eval_persistent.go`, `sbc/hbbft/bloc_slot.go`

## 0007. Prioritize distributed sidecar deployment before Builder API compatibility

- Date: 2026-06-28
- Status: Accepted
- Context: The next thesis milestone needs cloud/distributed latency and performance evidence for the BLOC sidecar. The proposed SSV-BLOC architecture eventually reaches a Builder API boundary, but production block-building would require execution-payload construction, beacon-client compatibility, and signing-boundary work that should not be implied by deployment evidence.
- Options considered: implement Builder API compatibility first; implement a Builder-shaped mock before deployment; defer Builder API work and first make the sidecar containerized, observable, and remotely evaluable.
- Decision: Defer Builder API compatibility and focus the active milestone on a containerized `bloc-node` sidecar, listen-vs-advertise config, Prometheus/Grafana visibility, Docker Compose/EC2 deployment artifacts, and a remote evaluator for already-running clusters.
- Rationale: Distributed deployment and observability are prerequisites for thesis-grade sidecar latency/performance evidence, while Builder API compatibility is a separate integration boundary that can be added once the runtime is measurable.
- Consequences: `bloc-node` now exposes deployment-oriented config fields and `/metrics`; deployment artifacts live under `deploy/`; `eval-remote` is the canonical path for measuring non-local sidecar clusters; Builder/PBS/SSV signing claims remain deferred.
- Update: Decision 0010 refines the main evaluation substrate: VM/EC2-per-sidecar is the primary distributed metric-gathering path; earlier orchestrated-container artifacts are retained only as out-of-scope historical deployment material.
- Related files: `bloc-node/internal/app/commands.go`, `bloc-node/internal/app/metrics.go`, `bloc-node/internal/app/eval_remote.go`, `deploy/`, `docs/STATUS.md`, `docs/VALIDATION.md`, `docs/ROADMAP.md`

## 0008. Use Prometheus-native metrics for live sidecar visibility

- Date: 2026-06-28
- Status: Accepted
- Context: The deployment milestone needs Grafana/Prometheus visibility that behaves like operational monitoring, not just local evaluator fields rendered as scrape text.
- Options considered: keep hand-rendered latest-slot gauges; mirror every evaluator CSV field as a Prometheus metric; use official Prometheus collectors with counters, gauges, histograms, base units, and bounded labels.
- Decision: Use the official Go Prometheus client for `/metrics`. Slot and HTTP latencies are seconds-based histograms; events and byte/message totals are counters; current state is exposed as gauges. Evaluator CSV/JSON remains the offline artifact format.
- Rationale: Prometheus/Grafana dashboards need stable metric names, low-cardinality labels, and histogram-safe p50/p95 queries, while thesis charts still benefit from existing per-run CSV outputs.
- Consequences: Grafana panels must use `histogram_quantile()` over `_bucket` series for live p50/p95 latency. Prometheus labels must not include slot IDs, batch IDs, transaction hashes, URLs, peer IDs, or free-form errors.
- Related files: `bloc-node/internal/app/metrics.go`, `deploy/docker-compose/grafana/dashboards/bloc-sidecar.json`, `docs/VALIDATION.md`

## 0009. Use mock placeholders for realistic transaction-source tests

- Date: 2026-06-28
- Status: Accepted
- Context: Real public mempool transactions are ordinary Ethereum transactions, not BLOC placeholder transactions whose calldata already carries encrypted target payloads. Treating fetched public transactions as placeholders would misrepresent the architecture.
- Options considered: submit public transactions directly to sidecars; have every sidecar independently encrypt the same fetched transaction; introduce a mock external placeholder producer.
- Decision: Use `mempool-il` replay-placeholder mode as a mock external submitter/searcher. It validates real signed target transactions from a corpus, encrypts each target once with BLOC public cluster material, signs mock placeholder transactions, parses their calldata, and exposes normalized candidates whose `encrypted_payload_hex` is derived from that calldata.
- Rationale: The model preserves the separation between target transaction, placeholder transaction, and BTE encrypted payload, while keeping thesis runs deterministic.
- Consequences: Sidecars consume encrypted payloads parsed from placeholder transactions and do not independently re-encrypt the same public transaction. Live public mempool ingestion and Builder/execution validation remain later work.
- Related files: `mempool-il/internal/mempool/replay_placeholder.go`, `bloc-node/internal/app/provider.go`, `deploy/docker-compose/compose.mock-placeholder.yaml`, `docs/ARCHITECTURE.md`, `docs/VALIDATION.md`

## 0010. Use VM-per-operator deployment for primary distributed evidence

- Date: 2026-07-04
- Status: Accepted
- Context: The thesis needs distributed ACS/BTE latency and overhead evidence that maps cleanly to DVT-style operator independence. A single orchestrated container cluster introduces one administrative/control-plane/failure domain and measurement confounders such as scheduling, service routing, probes, restarts, throttling, and cluster control-plane effects.
- Options considered: use a managed container cluster as the main distributed evaluation substrate; use Docker Compose only; run one BLOC sidecar on each independent VM/EC2 instance and drive the cluster from a separate controller.
- Decision: Keep local `eval-local`/`eval-suite` runs as the clean protocol baseline, keep Docker Compose as a local deployment-mechanics rehearsal, and use one VM/EC2 instance per BLOC operator as the primary distributed thesis evaluation environment. A separate controller machine runs `eval-remote`, artifact collection, and optional Prometheus/Grafana or OpenTelemetry collection. Earlier orchestrated-container manifests remain in the repo only as out-of-scope historical deployment artifacts.
- Rationale: VM-per-operator deployment maps directly to the protocol model: one operator, one machine, one network identity. It reduces orchestration-specific confounders and is easier to explain when reporting ACS/BTE latency under distributed network conditions.
- Consequences: M3 distributed campaigns should target VM/EC2-per-sidecar clusters and clearly separate those results from local M1 baselines and local deployment rehearsals. Orchestrated-container deployment is out of scope for the current roadmap and should not appear in metric collection plans unless explicitly revived later.
- Related files: `docs/STATUS.md`, `docs/VALIDATION.md`, `docs/ROADMAP.md`, `docs/WORKFLOWS.md`, `docs/ARCHITECTURE.md`

## 0011. Complete ACS only from validated BBA decisions

- Date: 2026-07-15
- Status: Accepted
- Context: An optimized cross-AZ n4 campaign produced three-list and four-list ACS outputs at different correct operators. A project-added shortcut completed ACS from all RBC outputs before every BBA result existed, while the imported BBA implementation counted AUX messages whose values had not entered the local BV-broadcast set. Reordered delivery could therefore produce different apparent singleton decisions.
- Options considered: retain the all-RBC shortcut for liveness; repair only ACS completion; restore ACS completion and also enforce BBA AUX validity.
- Decision: RBC output alone never selects common-subset membership. ACS waits for all BBA results and every true result's RBC payload, and returns exactly the true proposers. BBA counts only AUX messages carrying values already admitted to `binValues` and re-evaluates pending AUX messages when a new value is admitted.
- Rationale: RBC proves proposal availability and consistency, while BBA decides inclusion. Mixing those responsibilities weakens common-subset agreement under reordered asynchronous delivery.
- Consequences: Safety is tested over 1,000 fixed delivery schedules plus a 100-slot batch-128 gate and a complete n4/n7 matrix. Any future liveness repair must preserve these completion and validity rules; the all-RBC shortcut cannot return as a workaround.
- Related files: `sbc/hbbft/acs.go`, `sbc/hbbft/bba.go`, `bloc-node/scripts/run-acs-safety-campaign.sh`, `docs/VALIDATION.md`

## 0012. Bind post-ACS BTE decoding to slot context and repair collision planning

- Date: 2026-07-15
- Status: Accepted
- Context: Post-ACS processing accepted internally consistent ciphertexts without requiring the active cluster and slot, retained mutable canonical-byte aliases until planning, and could reject a valid repeated-index batch when frequency ties made the default round-robin layout collide.
- Options considered: validate only after decoding in `bloc-node`; break every generic BTE API by requiring runtime context; add scope-bound APIs while preserving generic callers, freeze batch identity during decode, and use a fallback only when the existing layout collides.
- Decision: Production `bloc-node` uses additive scope-bound BTE APIs and fails the slot on any selected metadata or structural mismatch. `DecodedBatch` owns its `BatchID` and returns independently owned ciphertext copies. Planning preserves every existing collision-free layout and otherwise assigns each item to the least-loaded eligible sub-batch, breaking ties by sub-batch ID.
- Rationale: The application must prevent cross-slot or cross-cluster replay without removing useful generic library operations. Preserving the current fast path keeps existing protocol identities stable, while a deterministic fallback accepts layouts that satisfy the BTE distinct-index invariant but were previously rejected accidentally.
- Consequences: No wire, hash, `BatchID`, or `alpha` definition changes. Formerly successful plans remain identical; formerly rejected collision layouts now require all operators to run the corrected implementation. Operators must be upgraded as one image before processing new slots.
- Related files: `bte/btd-impl-main/be/cluster.go`, `bloc-node/internal/app/node.go`, `docs/modules/bte.md`, `docs/modules/bloc-node.md`

## 0013. Separate the system architecture from canonical module deep dives

- Date: 2026-07-15
- Status: Accepted
- Context: `docs/ARCHITECTURE.md` mixed system boundaries with detailed merge/planner internals, deployment topology, evaluator metrics, and module-specific limitations. `hbbft` and `bloc-node` had no canonical implementation deep dives, while the BTE note duplicated and eventually contradicted the root document.
- Options considered: continue expanding the root architecture; put internals in module READMEs; keep one top-down root architecture and centralized canonical module documents under `docs/modules/`.
- Decision: `docs/ARCHITECTURE.md` owns the trust model, module boundaries, end-to-end handoffs, identities, and cross-module invariants. `docs/modules/{bloc-node,mempool-il,hbbft,bte}.md` own stage algorithms, state, wire formats, concurrency, failure semantics, paper mapping, tests, and limitations. Module READMEs remain operational entry points.
- Rationale: A layered structure lets thesis reviewers understand the complete protocol before drilling into source-backed implementation detail, while giving future changes one unambiguous documentation owner.
- Consequences: Architecture work must update the affected module deep dive as well as the root document when a cross-module boundary changes. `CLUSTER_BTE.md` remains only as a compatibility pointer. Historical review findings live under `docs/archive/` and are not competing current architecture.
- Related files: `docs/ARCHITECTURE.md`, `docs/modules/`,
  `docs/archive/PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md`, `AGENTS.md`

## 0014. Separate public setup material from operator-local secrets and bind transport identity

- Date: 2026-07-15
- Status: Accepted
- Context: Active configuration distributed the deterministic PRF seed, every
  BTE share, and every libp2p private key to every operator. The libp2p stream
  authenticated a peer but did not bind it to the application sender used in
  ACS thresholds and share admission.
- Options considered: retain the combined file as a prototype shortcut; add an
  unsafe compatibility mode; make a clean versioned break to public cluster/CRS
  artifacts and one secret file per operator while binding sender claims to the
  authenticated peer.
- Decision: `bloc-cluster-v2` references a hash-checked, versioned public CRS
  containing curve points but no setup seed/scalars. `bloc-node-secret-v1`
  contains exactly one BTE share and libp2p private key and must match the
  cluster, requested operator, and configured peer ID. Inbound and outbound
  envelope identities are derived or checked against transport state. Legacy
  combined configs are rejected.
- Rationale: The prototype can enforce operator isolation and authenticated
  membership without waiting for DKG. A clean break prevents silent fallback
  to the insecure deployment shape.
- Consequences: Local, Compose, and EC2 workflows are migrated; secret files
  are excluded from experiment artifacts. Kubernetes remains deferred and is
  not compatible with v2 until separately migrated. PIR-002 and PIR-004 are
  addressed, but PIR-001 remains partially open because the public artifact
  intentionally retains inherited diagonal elements. Setup is still a trusted
  ceremony, not DKG/MPC or a production-secure BEAT-MEV CRS.
- Related files: `bte/btd-impl-main/prf/prf.go`,
  `bte/btd-impl-main/be/btd.go`, `bloc-node/internal/app/config.go`,
  `bloc-node/internal/app/transport_libp2p.go`, `deploy/docker-compose/`,
  `deploy/ec2/`

## 0015. Bound protocol ingress, share retention, and recovery work

- Date: 2026-07-17
- Status: Accepted
- Context: Authenticated libp2p streams were read without an application byte
  limit, share state admitted every new batch/sub-batch tuple, and invalid-share
  recovery could enumerate threshold subsets without a protocol work budget.
- Options considered: fixed process constants; operator-local CLI overrides;
  shared cluster limits with compatible defaults; remove invalid-share fallback;
  or enumerate every configured-member subset.
- Decision: Keep `bloc-cluster-v2` and add optional shared resource limits with
  defaults of 8 MiB per encoded proposal, 16 MiB per envelope, and 256
  cumulative subset attempts per sub-batch. Enforce limits inbound and outbound.
  Retain one batch identity and one candidate per authenticated
  operator/sub-batch, validate the public-share index, and contract retention
  from `N*BMax` before planning to `N*alpha` afterward. Keep deterministic
  recovery but fail closed when its budget is exhausted.
- Rationale: Shared limits make every operator apply the same auditable policy,
  preserve current n4/n7/n10 experiments, and convert peer-controlled memory
  and cryptographic work into finite bounds without requiring public share
  proofs in this milestone.
- Consequences: Old v2 configs receive defaults and generated configs emit them
  explicitly. Oversized proposals/envelopes and conflicting or out-of-scope
  shares are rejected with bounded-label metrics. A low recovery cap can reject
  a batch for which a later valid subset exists. Public share verification
  remains separate work; terminal failure publication and the mempool request
  bound were completed later in M4 without changing this resource-limit
  decision.
- Related files: `bloc-node/internal/app/config.go`,
  `bloc-node/internal/app/transport_libp2p.go`, `bloc-node/internal/app/node.go`,
  `bte/btd-impl-main/be/cluster.go`

## 0016. Use Bash as the single campaign-runner interface

- Date: 2026-07-17
- Status: Accepted
- Context: Local and EC2 campaign automation had accumulated eight Windows
  PowerShell entrypoints. The macOS/Linux development host could not execute
  the canonical safety gate, and an older Bash pilot had drifted behind the
  supported PowerShell implementation.
- Options considered: keep both implementations supported; retain deprecated
  PowerShell copies; or replace them with one Bash 3.2-compatible interface
  backed by shared shell and Python-standard-library artifact helpers.
- Decision: Bash is the only maintained campaign interface. Runners use
  kebab-case flags, preserve evidence schemas and cleanup rules, expose a
  side-effect-free `--validate-only` mode, and build EC2 images explicitly for
  `linux/amd64`. Structured JSON and CSV transformations live in the shared
  Python helper rather than ad hoc shell parsing.
- Rationale: One portable implementation removes cross-platform blocking and
  dual-runner drift while keeping lifecycle safety and evidence compatibility
  testable on both the system macOS Bash and Linux.
- Consequences: Native PowerShell support is retired. Windows users must use
  WSL or another Bash environment. Historical references remain unchanged,
  while active documentation and validation commands use Bash.
- Related files: `scripts/lib/`, `scripts/test-campaign-runners.sh`,
  `bloc-node/scripts/`, `deploy/ec2/`

## 0017. Use three directly peered regions for the cross-region campaign

- Date: 2026-07-18
- Status: Accepted
- Context: The two-region `t3.medium` layout required 6 EU vCPUs for `n=7`,
  above the verified `eu-west-1` limit of 5. It also measured only one
  transatlantic path and could not distinguish EU–EU latency.
- Options considered: request an EU quota increase; reduce the operator count;
  keep two regions with uneven manual placement; or use `t3.small` across one
  US and two EU regions with deterministic modulo-three placement.
- Decision: Use `us-east-1`, `eu-west-1`, and `eu-central-1`, with the controller
  in the US and operators assigned by `node_id % 3`. Create one VPC per region
  and direct peerings for US–Ireland, US–Frankfurt, and Ireland–Frankfurt, with
  both directional routes for every pair. Use `t3.small` throughout.
- Rationale: `n=7` requires 8/4/4 vCPUs, which fits the verified 16/5/5 limits,
  and the full mesh exposes intra-region, both transatlantic, and EU–EU paths.
  A direct mesh is mandatory because VPC peering is non-transitive.
- Consequences: A quota increase is not currently required. Campaign
  authorization accepts that inter-region transfer or T3 Unlimited surplus
  credits may be billed. Campaign evidence must retain one image digest,
  placement/AZ attribution, complete five-attempt pairwise health matrices, and
  authenticated empty three-region teardown. Teardown is mandatory on success
  and failure; the runner provides no preserve-resources mode.
  Historical two-region artifacts remain readable but are not the active
  evidence target.
- Related files: `deploy/ec2/terraform-three-region/`,
  `deploy/ec2/run-m3-three-region.sh`, `latency-charts/`, `docs/VALIDATION.md`

## 0018. Use a compact live status and module-local operational runbooks

- Date: 2026-07-19
- Status: Accepted
- Context: Agent guidance had three conflicting read orders, `STATUS.md` mixed
  live state with historical campaign narratives, and EC2 commands were
  duplicated across long workflow and validation documents. This made stale
  statements difficult to identify and forced narrow tasks to load excessive
  context.
- Options considered: Keep the existing documents and correct individual stale
  lines; add automated documentation enforcement; or consolidate the agent
  router, define a strict editorial status contract, and move operational detail
  to environment-local runbooks.
- Decision: `AGENTS.md` is the sole mandatory agent router. `STATUS.md` contains
  only current prototype state, the latest completed and explicitly selected
  active milestones, unresolved blockers, immediate actions, and the accepted
  baseline. Deployment commands live in `deploy/*/README.md`; root workflows and
  validation retain generic process and evidence semantics. Status coherence is
  maintained through task ownership and review rather than new checker code.
- Rationale: One entry point and clear ownership reduce agent context, while a
  concise status surface makes contradictions visible without inventing a new
  validation subsystem.
- Consequences: Tasks that change milestone, blocker, evidence, baseline, or
  next-action state must update status in the same change. Resolved blockers are
  removed instead of retained as current risks. Agents cannot select a new
  milestone without explicit authorization, and handoffs report status-review
  outcome.
- Related files: `AGENTS.md`, `docs/STATUS.md`, `docs/DEVELOPMENT.md`,
  `docs/WORKFLOWS.md`, `docs/VALIDATION.md`, `deploy/`

## 0019. Evaluate BLOC as an independent distributed sidecar

- Date: 2026-07-23
- Status: Accepted
- Context: The proposal paper framed BLOC as a multi-proposer component directly
  integrated into an SSV/DVT stack and included block signing/publication in its
  evaluation. The implemented thesis prototype and current contribution instead
  focus on mempool inclusion-list collection, ACS, deterministic merge/planning,
  BTE decryption, and common transaction-set materialization.
- Options considered: resume direct SSV integration before evaluation; imply the
  sidecar timings cover block production; or make the sidecar output the measured
  boundary and retain Builder API/DVT work as a future integration strategy.
- Decision: The thesis evaluates BLOC as an independently operating cluster run
  alongside operator infrastructure. The measured path starts at mempool/slot
  input and ends at the identical ordered plaintext transaction set. Builder API
  adaptation, execution payload construction, DVT signing, and publication are
  explicitly outside the current timing and correctness claims.
- Rationale: This boundary matches the implemented contribution, can be
  evaluated rigorously within the thesis schedule, and avoids presenting an
  unimplemented integration as experimental evidence.
- Consequences: RQ1 is necessary-but-not-sufficient sidecar timing feasibility;
  RQ2 measures sidecar coordination/BTE rather than DVT signing; RQ3 uses a
  sidecar operator fault model; RQ4 covers submission and operating cost rather
  than proposer economics. Builder API and SSV/DVT remain future targets.
- Related files: `docs/ROADMAP.md`, `docs/VALIDATION.md`, `docs/STATUS.md`,
  `docs/ARCHITECTURE.md`

## 0020. Use canonical roadmap/status docs with GitHub issues for execution

- Date: 2026-07-23
- Status: Accepted
- Context: The thesis evidence programme needs enough granularity to coordinate
  hardening, instrumentation, local/cloud campaigns, fault experiments, and
  analysis without turning `STATUS.md` into a task diary or creating one local
  progress document per task.
- Options considered: track everything only in Markdown; make GitHub the sole
  source of project truth; or split ownership between canonical top-down docs
  and issue-level operational state.
- Decision: `ROADMAP.md` owns milestone objectives and done criteria,
  `STATUS.md` owns live milestone/blocker/evidence state, and `VALIDATION.md`
  owns the RQ evidence contract. The BLOC GitHub Project tracks workflow fields
  and repository issues own granular task scope, dependencies, progress,
  acceptance, and validation. Durable implementation conclusions update the
  canonical local owner in the same change.
- Rationale: The split preserves an agent-readable repository state while using
  GitHub for assignment, prioritization, dependencies, and work-in-progress
  communication.
- Consequences: Non-trivial roadmap work requires a project issue. Issue closure
  requires evidence and canonical-document updates. Project state never replaces
  the `STATUS.md` maintenance contract, and issue diaries are not copied into
  local Markdown.
- Related files: `AGENTS.md`, `docs/DEVELOPMENT.md`, `docs/ROADMAP.md`,
  `docs/STATUS.md`, `docs/VALIDATION.md`

## 0021. Publish bounded terminal slot failures through the result boundary

- Date: 2026-07-23
- Status: Accepted
- Context: Fail-closed proposal, ACS, decode, planning, and share errors
  incremented metrics but remained externally indistinguishable from pending
  work. Controllers timed out, and fault campaigns could not classify an
  expected protocol failure separately from infrastructure unavailability.
- Options considered: keep timeout-only inference; return transient errors from
  `/start`; add a new failure endpoint; or make the existing slot/result
  lifecycle publish one stable terminal failure.
- Decision: Add a mutually exclusive `failed` slot phase and bounded
  `SlotFailure{slot, reason, failed_at_unix_nano}`. `/result` keeps HTTP 202 for
  pending and 200 for success, returns HTTP 422 for terminal failure, and keeps
  HTTP 409 for a wrong slot. A synchronous `/start` failure returns a bounded
  2xx notice so evaluators continue to the authoritative 422 result instead of
  aborting on a dynamic internal error. The first terminal outcome is immutable
  until a strictly greater slot replaces it. Evaluators stop polling on 422,
  retain the reason, and exclude that run from successful latency samples.
- Rationale: One idempotent result boundary gives local and remote controllers
  a deterministic classification without adding protocol messages or allowing
  failed observations into latency claims. Normalized reasons keep API payloads
  and Prometheus label cardinality bounded.
- Consequences: Failed slots can prepare forward without restarting the
  cluster. Late success cannot overwrite failure. Results remain active-slot
  scoped, and transport unavailability is still distinct from an HTTP terminal
  response.
- Related files: `bloc-node/internal/app/types.go`,
  `bloc-node/internal/app/node.go`, `bloc-node/internal/app/eval.go`,
  `bloc-node/internal/app/eval_persistent.go`, `docs/VALIDATION.md`

## 0022. Use local evaluation only as final-campaign preflight

- Date: 2026-07-27
- Status: Accepted
- Context: The frozen release candidate can exercise every final campaign
  configuration locally, but local process and host placement do not provide
  independent operator-machine, network, resource, or failure domains. A large
  local p99 campaign would make precise measurements of an environment that the
  thesis does not intend to use for final sidecar performance claims.
- Options considered: retain a local p99/scaling and resource phase alongside
  VM campaigns; omit local evaluation entirely; or use a bounded local matrix
  to validate configuration and artifact contracts before VM allocation.
- Decision: Use local `eval-suite` only as the validation-only
  distributed-campaign preflight. Issue #8 verifies the frozen source, image,
  corpus, configuration, seed, schema, outcome retention, consistency, timing
  additivity, and chart compatibility without collecting local resource
  evidence or reporting local performance statistics. Final RQ1/RQ2 sidecar
  performance and per-operator resource evidence comes from VM-per-operator
  campaigns. Issue #15 begins that thesis-performance evidence only after
  successful issue #8 preflight; issue #16 follows accepted issue #15 manifests.
- Rationale: The bounded preflight detects configuration, orchestration, and
  artifact-contract failures before AWS resources are allocated while keeping
  performance, topology, and resource conclusions aligned with the independent
  VM-per-operator deployment model.
- Consequences: Local outputs are marked `classification=validation-only` and
  `performance_claims_allowed=false`; they cannot support local quantile,
  throughput, scaling, topology, resource, or local-versus-VM claims. A frozen
  contract change stops the preflight for an explicit invalidation decision.
- Related files: `docs/STATUS.md`, `docs/ROADMAP.md`,
  `docs/VALIDATION.md`, `docs/superpowers/plans/2026-07-23-thesis-evaluation.md`,
  GitHub issues #8, #15, and #16

## 0023. Use epochless capsule-authenticated ciphertexts and immutable campaign corpora

- Date: 2026-07-29
- Status: Accepted
- Context: Slot-bound ciphertext context made a valid encrypted transaction
  unusable in later slots and forced measured replay to encrypt at request
  time. The issue #15 campaign also needed a fixed, comparable workload for
  each requested occupancy.
- Decision: `bte-tx-v2` contains only the BTE capsule and AES-GCM payload. The
  canonical capsule digest is bound into HKDF and AEAD AAD; GCM authentication
  is the decryption-correctness check. Ciphertexts are reusable across slots
  under the same BTE public configuration. Per-cluster corpora are encrypted
  and fully self-checked offline, assigned coordinated prototype indexes, and
  served as immutable nested prefixes. `bloc-cluster-v3` binds the node to the
  expected public configuration, plaintext master corpus, encrypted corpus,
  and encrypted prefix identities.
- Rationale: This matches the paper's cluster-key lifetime more closely, keeps
  operational slot state outside ciphertext validity, removes redundant
  plaintext hashes, and makes campaign occupancy deterministic without runtime
  encryption or endpoint state.
- Consequences: Decision 0012's ciphertext-slot binding is superseded; slot
  binding remains mandatory for inclusion lists, ACS messages, decryption-share
  envelopes, and node lifecycle state. `bte-tx-v1`, `bloc-cluster-v2`, the old
  frozen source/image, and synthetic final-campaign fallback are rejected.
  Coordinated index assignment remains a documented prototype limitation
  tracked by issue #22.
- Related files: `bte/btd-impl-main/be`, `mempool-il/internal/mempool`,
  `bloc-node/internal/app`, `docs/ARCHITECTURE.md`, `docs/VALIDATION.md`

## 0024. Use one frozen-bundle lifecycle for both final VM topologies

- Date: 2026-08-02
- Status: Accepted
- Context: The replacement same-AZ and three-region campaigns needed identical
  cryptographic/workload provenance and phase semantics without restoring the
  historical runners' runtime key generation, synthetic transactions, or image
  build/push behavior.
- Decision: Both topologies use one fixed final-campaign runner and lifecycle.
  Topology adapters own only Terraform inputs, regional SSH keys, inventory
  validation, destroy, and authenticated absence checks. Bundles bind one clean
  source, two private-ECR digests, one n4 or n7 identity, and its immutable
  encrypted corpus. Latency and resource phases are separate. Validation-only
  execution cannot load lifecycle tools.
- Rationale: This makes same-AZ and three-region evidence comparable while
  keeping distribution and cleanup differences explicit and testable.
- Consequences: Images must already exist by digest in the shared us-east-1
  repositories; instances have pull-only access. Every live phase destroys its
  infrastructure after recovery, and incomplete cleanup invalidates evidence.
  AWS execution and image publication remain separately authorized.
- Related files: `deploy/ec2/run-final-campaign.sh`,
  `deploy/ec2/final-topology-*.sh`, `scripts/lib/final-campaign-lifecycle.sh`,
  `docs/VALIDATION.md`

## 0025. Scope final campaign attempt identity to its measurement block

- Date: 2026-08-05
- Status: Accepted
- Context: Final latency and resource phases invoke the remote evaluator once
  per batch in each of ten balanced blocks. Each invocation intentionally starts
  its human-readable `run_id` sequence at `measured-r001`, while the artifact
  validator incorrectly required 1,000 globally unique bare IDs per batch. The
  completed n4 latency phase retained all observations but failed that gate.
- Options considered: rebuild the runtime so IDs are globally unique and rerun
  every affected phase; discard uniqueness validation; or treat block metadata
  and the evaluator ID as one attempt identity.
- Decision: In final multi-block artifacts, one retained attempt is identified
  by `(measurement_block, run_id)`. Every pair must be unique; repeating a bare
  `run_id` in a different block is valid, while repeating it in the same block
  invalidates the phase.
- Rationale: The composite identity matches the frozen schedule and retained
  schema, preserves duplicate detection, and corrects a validator-only mismatch
  without changing runtime execution, protocol behavior, images, corpus, or any
  collected observation.
- Consequences: The validator and its 10-block regression are approved tooling
  overlays on frozen source `cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`.
  Existing artifacts may be promoted only after both corrected final-phase and
  authenticated cleanup validation pass; measurements are never rewritten or
  merged across candidates.
- Related files: `scripts/lib/campaign_artifacts.py`,
  `scripts/tests/test_campaign_artifacts.py`, `docs/VALIDATION.md`,
  `docs/STATUS.md`

## 0026. Isolate logical-stream reuse before migrating consensus messaging

- Date: 2026-08-30
- Status: Accepted
- Context: Issue #23 attributed the n4 cross-region ACS increase to transport
  and quorum waits, while the current direct-message path opens one logical
  libp2p stream per envelope over already persistent peer connections. The
  mechanism still needed an isolated experiment before the separately scoped
  GossipSub migration.
- Options considered: migrate ACS messaging directly to GossipSub; add an
  unbounded shared transport queue; serialize stream writes with caller
  mutexes; or compare the current path with one bounded persistent stream owner
  per peer.
- Decision: Keep `/bloc/envelope/1.0.0` as the fresh compatibility arm and add
  `/bloc/envelope/2.0.0` as an opt-in persistent arm. Each peer has one worker,
  a capacity-one request queue, one prewarmed length-delimited stream, and
  synchronous send completion. Prewarm must complete and confirm libp2p's lazy
  protocol negotiation before the writer may report ready. Each authenticated
  inbound v2 stream drains
  frames into one ordered dispatcher through a bounded 32-frame handoff. On an
  uncertain write the stream is reset and replaced for the next request without
  replay. Mixed modes fail readiness.
- Rationale: A sole writer provides ordered framing without a stream mutex,
  while the one-entry queue exposes rather than hides backpressure. Separate
  protocol IDs prevent an accidental framing mismatch. The design uses
  libp2p's persistent authenticated connections and streams directly; it does
  not need an additional `go-msgio` dependency for a uvarint-bounded frame. The
  bounded inbound handoff preserves per-peer FIFO while preventing ACS handler
  contention from immediately stopping the stream read loop; saturation still
  propagates to the existing bounded write deadline instead of hiding pressure
  in an unbounded queue.
- Consequences: ACS trace v2 separates encode, queue wait, stream open, write,
  and fresh-stream finalization and retains open/reuse counts. Phase-one results
  test whether logical-stream churn explains latency; they do not prove remote
  receipt or replace the high-priority GossipSub phase. The first AWS persistent
  arm exposed the missing read/dispatch separation by timing out slot 1 and is
  rejected evidence. A later three-region persistent arm exposed that opening a
  known-protocol libp2p stream does not itself complete its lazy multistream
  handshake: deployment staging outlasted the receiver's negotiation timeout,
  and every unconfirmed prewarmed stream reset on first use. That arm is also
  rejected. Readiness now waits for negotiation confirmation. The replacement
  c4 campaign completed all four matched arms with 90/90 successful,
  consistent measured runs per arm, zero send failures, and empty cleanup.
  Persistent streams produced a stable `acs-signal` in same-AZ cells, reducing
  p50 by 19.8--52.7%, but all three three-region cells classified
  `sender-finalization-only` with overlapping p50 intervals and changes of
  -0.3%, +9.3%, and +1.5%. Batch-128 persistent queue wait reached
  545.796 ms p50 per node trace. Logical-stream churn is therefore not the
  cross-region root cause, and further direct-stream queue tuning is not the
  primary phase-two direction; the accepted baseline motivates testing
  GossipSub dissemination while retaining phase one's failure and
  backpressure lessons.
- Related files: `bloc-node/internal/app/transport_libp2p.go`,
  `bloc-node/internal/app/transport_libp2p_persistent.go`,
  `sbc/hbbft/trace.go`, `latency-charts/src/bloc_latency_charts/transport_attribution.py`,
  `docs/VALIDATION.md`

## 0027. Isolate control and data on two persistent application streams

- Date: 2026-09-06
- Status: Accepted
- Context: Issue #23's accepted three-region persistent arm exposed
  batch-128 sender queue wait on the single application stream. READY, BVAL,
  and AUX control messages could therefore wait behind an already-started
  PROOF, ECHO, or decryption-share frame even though the underlying libp2p peer
  connection remained open.
- Options considered: retain the single persistent FIFO; add a priority queue
  in front of one writer; migrate consensus dissemination; or add independent
  persistent control and data streams while preserving the direct-message
  protocol.
- Decision: Use two persistent application streams per peer for the lane
  experiment rather than a priority queue on one stream. A priority queue
  cannot preempt a large frame already being written. The existing single
  persistent stream remains the control, wrong-lane inbound frames fail closed,
  and adoption requires matched same-AZ/three-region evidence under the
  finalized v3 trace contract. Protocol
  `/bloc/envelope/3.0.0/control` carries READY/BVAL/AUX and
  `/bloc/envelope/3.0.0/data` carries PROOF/ECHO/share. Each lane owns one
  capacity-one writer, readiness/prewarm state, reset/no-replay lifecycle, and
  inbound FIFO.
- Rationale: Separate writers let admitted control work bypass application
  backpressure on the data stream. A priority queue would only reorder frames
  that have not started and cannot interrupt a large in-progress stream write.
  Exact protocol IDs and authenticated fail-closed lane checks prevent peers
  from silently disagreeing about framing or routing.
- Consequences: The mode isolates only application-stream head-of-line
  blocking. Payload volume, recipient counts, protocol rounds, libp2p connection
  congestion, and TCP loss head-of-line blocking are unchanged. The 2026-09-06
  local mechanism gate passed all correctness, race, trace, and ACS safety
  checks; READY queue-wait p50 decreased in all three local batches, while ACS
  p50 changed by only `+0.016/+0.033/+0.043 ms`. This supports local mechanism
  validation, not a WAN improvement or mode adoption. The later authorized n4
  three-region campaign retained 90/90 successful, consistent, deadline-met
  measurements and 420 finalized traces per arm with zero send failures. At
  batch 128 the lane mode reduced READY queue-wait p50 from `126.493 ms` to
  `0.044 ms` and first-RBC-output p50 from `422.542 ms` to `307.503 ms`, but
  RBC-output-quorum p50 remained `435.707/433.699 ms` and ACS p50 changed from
  `518.620 ms` to `525.464 ms`. The result is mechanism-only: do not adopt the
  lane mode, keep `persistent` as the default, and do not spend further focused
  effort on direct-stream queue tuning. Same-AZ lane evidence was not collected
  and would still be required before any future adoption reconsideration.
- Related files: `bloc-node/internal/app/transport_libp2p.go`,
  `bloc-node/internal/app/transport_libp2p_lanes.go`,
  `bloc-node/internal/app/transport_libp2p_lanes_test.go`,
  `docs/VALIDATION.md`

## 0028. Evaluate persistent control/data lanes as the M5 development candidate

- Date: 2026-09-13
- Status: Accepted
- Context: Decision 0027 correctly withheld thesis-facing adoption because the
  narrow n4 three-region diagnostic improved READY queue wait and first RBC
  output without improving RBC quorum or ACS completion, and no matched same-AZ
  lane arm existed. The active objective is now development evaluation of the
  strongest logically sound BLOC architecture across the complete M5 scaling
  matrix, rather than selecting a conservative frozen thesis baseline from that
  diagnostic alone.
- Options considered: retain the single persistent FIFO; evaluate
  `persistent-lanes`; combine lanes with selective/hash-only ECHO; or defer the
  scaling campaign pending a different dissemination protocol.
- Decision: Use evaluator execution mode `persistent` with network stream mode
  `persistent-lanes` for the new matched M5 candidate. Keep RBC ECHO in
  broadcast mode, disable ACS tracing for headline measurements, disable the
  selective/hash-only ECHO optimization, and run the complete same-AZ and
  three-region matrix for `n=4/7/10` and batches `8/32/128/512`. Use BMax 128
  for batches through 128 and BMax 512 for batch 512. Produce all primary rows
  from one new clean source/image freeze; earlier results remain historical and
  must not be merged into the new distributions.
- Rationale: Separate control and data writers remove a known application-level
  head-of-line dependency and are a clearer architectural boundary than one
  shared FIFO. Persistent streams already improved same-AZ latency, while the
  lane diagnostic proved its routing and lifecycle mechanism. A complete
  matched matrix is the appropriate way to determine whether that stronger
  structure improves, preserves, or worsens end-to-end behavior at larger
  committees and transaction batches.
- Consequences: `persistent-lanes` is selected for development evaluation, not
  declared thesis-ready or universally faster. Trace-off operation must retain
  exact stream-mode provenance in cluster, evaluator, phase, run, and node
  artifacts. Extension cells use a 30-observation pilot and may advance to
  1,000 observations or a documented 100-observation boundary; p99 remains
  restricted to qualifying 1,000-sample cells. Live AWS work still requires
  separate phase-specific authorization with frozen provenance, quota, cost,
  and cleanup details. Issue #30 owns granular execution and evidence history.
- Related files: `deploy/ec2/plan-final-scaling-matrix.sh`,
  `scripts/lib/final-campaign-contract.sh`,
  `scripts/lib/final-campaign-lifecycle.sh`,
  `scripts/lib/campaign_artifacts.py`, `deploy/ec2/README.md`,
  `docs/VALIDATION.md`, `docs/STATUS.md`

## 0029. Narrow the M5 scaling campaign to three-region deployment

- Date: 2026-09-13
- Status: Accepted
- Context: Decision 0028 selected a matched same-AZ and three-region matrix.
  The current account supports the complete three-region n10 footprint within
  its existing regional quotas, while same-AZ n10 exceeds the `us-east-1`
  quota. The user prioritized completing the strongest-architecture evaluation
  promptly over collecting a new matched topology comparison.
- Options considered: retain both topologies and wait for a quota increase;
  execute only the smaller same-AZ committees; reduce committee or batch
  coverage; or preserve all committee and batch dimensions while limiting the
  new campaign to three-region deployment.
- Decision: Issue #30 executes exactly 12 three-region cells for `n=4/7/10`
  and batches `8/32/128/512`. Keep the primary and extension sampling rules,
  trace-off `persistent-lanes`, broadcast ECHO, seed, deadline, instance type,
  BMax selection, provenance, and cleanup contracts unchanged. Retain generic
  same-AZ runner support, but do not execute it for this campaign.
- Rationale: The selected topology exercises the WAN deployment of interest
  and fits the verified 16-vCPU quotas at the complete n10 footprint of
  `10/6/6` vCPUs. Removing one topology shortens execution without weakening
  committee-size or transaction-batch coverage.
- Consequences: The campaign can characterize three-region scaling and latency
  but cannot produce a new same-AZ versus three-region comparison. Existing
  same-AZ results remain historical context and cannot be merged with issue
  #30. The earlier 24-cell planner and source freeze are superseded; image
  publication must use a newly validated clean source commit. AWS publication
  and live execution still require their own explicit authorizations.
- Related files: `deploy/ec2/plan-final-scaling-matrix.sh`,
  `scripts/tests/test-final-campaign-contract.sh`, `deploy/ec2/README.md`,
  `docs/ROADMAP.md`, `docs/VALIDATION.md`, `docs/STATUS.md`

## 0030. Use a deployment-only source transition for the remaining preliminary pilots

- Date: 2026-09-15
- Status: Accepted
- Context: The first n4/batch-512 preliminary phase proved that the frozen EC2
  Compose file capped mempool-il at 128 items even when the validated bundle and
  evaluator required 512. The already accepted n10 batch-8/32/128 pilots do not
  exercise that cap, and the user prioritized completing the 30-observation
  preliminary sweep without repeating successful cells.
- Options considered: refreeze one corrected source and rerun every preliminary
  cell; retain the accepted BMax-128 pilots and use one corrected deployment
  source only for the three BMax-512 pilots; or stop the preliminary campaign.
- Decision: Keep the accepted n10 batch-8/32/128 pilots as explicitly
  preliminary evidence from their original source. Retain the failed
  n4/batch-512 phase only as rejected deployment evidence. Parameterize
  mempool-il capacity from the bundle's validated BMax, require an exact-BMax
  readiness response, and run new n4/n7/n10 batch-512 pilots from one corrected
  deployment source while keeping the immutable runtime image pair and corpus
  contents unchanged.
- Rationale: The defect is confined to deployment configuration and cannot
  affect the successful BMax-128 cells. Preserving those pilots saves time and
  cost while explicit source labels prevent a false single-freeze claim.
- Consequences: Preliminary rows from the original and corrected sources may be
  reviewed together as a campaign progress table but must not be pooled into one
  latency distribution or presented as final thesis evidence. P99 remains
  prohibited. Any later full campaign must run every included configuration
  from one corrected frozen source. The lifecycle and Compose contracts now
  fail closed when BMax is absent and verify the full corpus count before any
  measured attempt.
- Related files: `deploy/ec2/operator-compose.yaml`,
  `scripts/lib/final-campaign-contract.sh`,
  `scripts/lib/final-campaign-lifecycle.sh`, `deploy/ec2/README.md`,
  `docs/VALIDATION.md`, `docs/STATUS.md`

## 0031. Bound parallel BTE combine by independent sub-batches

- Date: 2026-09-19
- Status: Accepted
- Context: The corrected serial n4/B=512 pilot retained complete negative
  performance evidence: successful observations spent roughly 7.45 seconds at
  combine p50 while ACS stayed below one second. Its 46 Opt-2 sub-batches were
  independent and normally needed one valid subset attempt each, and the
  existing `t3.small` operator shape provides two vCPUs.
- Options considered: retain serial combine and change instance class;
  parallelize threshold-subset enumeration; launch one goroutine per sub-batch;
  or use a fixed worker pool across sub-batches while preserving serial subset
  search inside each job.
- Decision: Add deterministic bounded sub-batch parallelism to
  `CombineSharesBounded`. Configuration omission retains one worker; new issue
  #33 BMax-512 bundles explicitly use two. Effective concurrency is capped by
  configured workers, planned sub-batches, and `GOMAXPROCS`. Preflight remains
  serial, results commit by sub-batch/original position, the lowest failure
  wins, and caller-visible attempts match the serial prefix. Keep trace-off
  `persistent-lanes`, broadcast ECHO, and disabled selective/hash-only ECHO.
- Rationale: This targets the measured post-ACS bottleneck without changing
  Opt-2 planning, cryptographic identities, subset order, ACS/RBC behavior, or
  the deployment instance class. A bounded pool matches the available CPU
  shape and avoids unbounded fan-out over 46 jobs.
- Consequences: Configured/effective worker provenance is mandatory throughout
  new B=512 artifacts. Historical one-worker evidence remains labeled and is
  never pooled with worker-two rows. After complete local review and before
  image publication, the preliminary AWS design is three independent 30-run
  n4/n7/n10 B=512 cells; accepted BMax-128 pilots are not rerun and no cell
  authorizes p99 or a full continuation.
- Related files: `bte/btd-impl-main/be/cluster.go`,
  `bte/btd-impl-main/be/combine_parallel.go`, `bloc-node/internal/app`,
  `scripts/lib/final-campaign-contract.sh`, `docs/VALIDATION.md`,
  `deploy/ec2/README.md`

## 0032. Bound ciphertext decoding while preserving the serial contract

- Date: 2026-09-25
- Status: Accepted
- Context: Issue #35 isolates ciphertext decoding after issue #33 identified a
  decode-dominant B=512 phase. The serial API's canonical order and lowest-error
  behavior are protocol-visible and cannot vary with scheduling.
- Options considered: retain serial decode; parallelize without an explicit
  limit; or use a bounded decode worker pool while retaining a worker-one path.
- Decision: `DecodeBatch` remains the worker-one compatibility wrapper and
  `DecodeBatchBounded` uses an explicit bounded count. `bloc-node` defaults an
  omitted `max_decode_workers` to one, validates `1..64`, records configured
  and effective counts, and fails a slot at the lowest malformed input index.
- Rationale: Independent ciphertext parsing can use bounded local concurrency
  without changing canonical `BatchID`, input ordering, or failure semantics.
- Consequences: The retained local worker-two result is a deployment candidate
  only after every decode, allocation, and integrated-smoke gate passes. It
  does not authorize source freeze, image publication, or AWS execution; those
  remain separately approved deployment actions.
- Evidence hardening (2026-09-27): a campaign contract now freezes clean source,
  platform, exact matrix, seed, modes, 90-second harness, and 12-second
  deadline before execution. Only complete exit-zero attempts are promoted;
  accepted raw inputs are hashed, and report-only validates both those hashes
  and earlier final checksums. This rejects the pre-hardening 20260925 artifact.
- Related files: `bte/btd-impl-main/be/cluster.go`,
  `bte/btd-impl-main/be/decode_parallel.go`, `bloc-node/internal/app/node.go`,
  `docs/modules/bte.md`, `docs/modules/bloc-node.md`, `docs/VALIDATION.md`

## 0033. Use a matched n4 C8i pilot for joint worker scaling

- Date: 2026-09-27
- Status: Accepted
- Context: Local issue #34 and #35 scaling results used more runnable CPUs than the accepted `t3.small` AWS deployment provides. The current 16-vCPU quota in each region admits n4 with 4-vCPU operators and a 2-vCPU US controller.
- Options considered: compare new workers against historical T3 rows; run a full n4/n7/n10 matrix immediately; or begin with two matched n4 arms on one larger operator class.
- Decision: Issue #36 first compares B=512 combine/decode worker pairs `2/2` and `4/4` on `c8i.xlarge` operators in the same three-region n4 topology. Keep the `t3.small` controller, 30-observation extension-pilot schedule, 12-second deadline, and all lifecycle and cleanup gates. Reuse the same generated CRS, shares, and encrypted corpus across the two independently verified bundles.
- Rationale: Equal operator hardware and cryptographic workload isolate the joint worker-setting effect while fitting the current quotas. The smaller pilot bounds cost and tests the new EC2 shape before any larger committee.
- Consequences: Historical T3 evidence remains separate. The pilot cannot support p99, a thesis-latency claim, or n7/n10/full continuation. New source, image, bundle, cost, and cleanup checks are mandatory before and after live execution.
- Related files: `deploy/ec2/terraform-three-region/`, `scripts/lib/final-campaign-contract.sh`, `scripts/lib/campaign_artifacts.py`, `docs/VALIDATION.md`, `deploy/ec2/README.md`

## 0034. Extend the matched C8i pilot to n7 before a larger campaign

- Date: 2026-09-27
- Status: Accepted
- Context: Issue #36's n4/B=512 matched `2/2` and `4/4` C8i arms both passed 30/30 deadline-met observations and cleanup. The user separately authorized the next n7 committee pilot. Seven C8i operators plus one T3 controller fit the live 16-vCPU regional quotas at 14/8/8 vCPUs.
- Options considered: stop at n4; run n7 with the same two matched worker settings; or expand directly to n10 or 1,000 observations.
- Decision: Issue #37 runs only n7/t5 B=512 three-region `2/2` and `4/4` extension-pilot arms, preserving the same private CRS, shares, encrypted corpus, source/image pair, 5-warmup/30-measurement/3-block schedule, and 12-second deadline. Each arm has its own verified bundle manifest, experiment ID, retained evidence, and authenticated cleanup gate.
- Rationale: The narrow continuation tests whether the n4 direction persists at a larger committee while keeping cost, quota use, and attribution bounded.
- Consequences: The accepted n7 arms remain preliminary and separate from n4/T3 evidence. They do not authorize n10, p99, a thesis-latency claim, or a full-size campaign.
- Related files: `scripts/lib/final-campaign-contract.sh`, `bloc-node/internal/app/campaign_materialize.go`, `scripts/lib/campaign_artifacts.py`, `docs/VALIDATION.md`, `deploy/ec2/README.md`

## 0035. Catalog retained result roots before physical consolidation

- Date: 2026-09-28
- Status: Accepted
- Context: M5 evidence is spread across the main checkout, task worktrees,
  and module-local ignored `results/` roots. Several directories are checksummed
  and cited by exact path; some adjacent bundle directories contain operator
  secrets. The existing generic naming rule was not enough to make historical
  campaigns discoverable or distinguish raw evidence from analysis.
- Options considered: move every historical directory into one shared store
  immediately; add a read-only location catalog and prospective storage
  convention; or store all raw results in a new remote service.
- Decision: Keep cited historical bytes and paths intact. Add a deterministic
  local catalog over all known roots, and use canonical raw, private, analysis,
  and chart locations for new campaigns. A runner's `complete` status and a
  catalog row never imply evidence acceptance. Physical migration, if needed,
  is a separate verified operation.
- Rationale: This provides discoverability before the lower-batch campaign
  without invalidating checksum manifests, losing failed attempts, copying
  secrets, or silently changing documentation references.
- Consequences: The generated catalog is local and ignored; it records safe
  metadata and potential duplicate manifest locations but does not verify
  every file. Accepted evidence still requires the task-specific validators,
  exact checksum verification, and issue/canonical-document decision. New
  multi-arm comparisons cite each immutable raw arm from a separate analysis
  root.
- Related files: `scripts/results_catalog.py`, `docs/WORKFLOWS.md`,
  `docs/VALIDATION.md`, `docs/DEVELOPMENT.md`, `deploy/ec2/README.md`

## 0036. Size the final parallelization matrix with a matched n10 C8i pilot

- Date: 2026-10-03
- Status: Accepted
- Context: Issues #36/#37 show preliminary B=512 gains from matched `4/4` workers on four-vCPU operators, but do not establish n10 feasibility, lower-batch behavior, or whether `8/8` helps on eight vCPUs. The user selected a single frozen, presentable C8i matrix covering all 12 n/B cells.
- Options considered: assume eight workers help from local benchmarks; run all cells on xlarge without a sizing check; or compare n10/B=512 xlarge `4/4`, 2xlarge `4/4`, and 2xlarge `8/8` first.
- Decision: Use the three-arm n10/B=512 pilot to select one instance size and matched worker setting. Extend the existing runner, materializer, Terraform, and retained-artifact contracts for all n4/n7/n10 × B8/32/128/512 C8i cells while preserving historical T3 and earlier C8i acceptance. Freeze one clean source/image pair before sizing and retain it with the selected setup for the final matrix, with 1,000 observations per qualifying cell.
- Rationale: The two `4/4` arms isolate instance size and the two 2xlarge arms isolate worker count. This establishes the hardware and worker choice on the hardest intended cell before spending on the full matrix. Eight vCPUs are four physical cores on 2xlarge, so any benefit is empirical rather than an eight-core assumption.
- Consequences: The new n10 shape requires regional quota increases before launch; 2026-10-03 limits remain 16/16/16 vCPUs and the quota-request action was denied. Each AWS arm needs a current cost/offerings/occupancy preflight and verified cleanup. Thirty-observation pilots cannot support p99; historical source revisions remain separate.
- Related files: `scripts/lib/final-campaign-contract.sh`, `scripts/lib/campaign_artifacts.py`, `bloc-node/internal/app/campaign_materialize.go`, `deploy/ec2/terraform-three-region/variables.tf`, `docs/VALIDATION.md`, `deploy/ec2/README.md`

## 0037. Use c8i.2xlarge with eight combine and decode workers for the final matrix

- Date: 2026-10-06
- Status: Accepted
- Context: Issue #39's three n10/B512 sizing arms completed with identical frozen source, image pair, corpus, CRS, secrets, seed, mode, and deadline. All 90 measured attempts passed and all three deployments were destroyed and independently audited.
- Options considered: `c8i.xlarge` at 4/4, `c8i.2xlarge` at 4/4, and `c8i.2xlarge` at 8/8.
- Decision: Use `c8i.2xlarge` operators with matched 8/8 combine/decode workers for all 12 final n4/n7/n10 × B8/32/128/512 cells. Keep the controller on `t3.small` and the frozen source/image pair at `b718bed`.
- Rationale: Measured n10/B512 total-slot p50 was 3296.57, 2565.45, and 2300.47 ms, respectively. Holding workers at 4/4, the larger instance lowered p50 by 22.18%; holding hardware at 2xlarge, 8/8 lowered p50 by another 10.33%. Mean combine and decode times also fell at 8/8.
- Consequences: The 30-observation pilots support only descriptive p50/p95 and do not establish p99 or lower-batch gains. Eight vCPUs are not eight physical cores. Generate exact BMax128 and BMax512 bundles for each committee at 8/8, then collect and validate every full cell separately from historical T3 and prior C8i arms.
- Related files: `docs/STATUS.md`, `docs/VALIDATION.md`, `deploy/ec2/README.md`, `results/analysis/i39-c8i-matrix-20261006/PILOT.md`

## 0038. Gate all twelve C8i cells with thirty observations before full runs

- Date: 2026-10-06
- Status: Accepted
- Context: The n10/B512 sizing pilot chose 2xlarge 8/8, but it did not establish feasibility at each smaller committee and batch. The user explicitly required 30-run tests across the matrix before collecting 1,000 observations.
- Options considered: Go directly to 1,000 observations; gate only one low-batch cell; or gate every n4/n7/n10 × B8/32/128/512 cell.
- Decision: Run a distinct `extension-pilot` deployment with 30 measured attempts for each of the 12 cells. Validate all 12 cells, retained evidence, and authenticated cleanup before starting any 1,000-observation phase.
- Rationale: This exposes correctness, worker-bound, deadline, and deployment failures on every selected setting before committing to longer, more expensive runs. The existing frozen runner and images support each exact pilot cell without a source change.
- Consequences: The prematurely launched n4 lower-batch full phase is an invalid diagnostic with zero measured observations and verified cleanup. Gate attempts remain separate from eventual 1,000-observation distributions and cannot support p99. Each gate cell needs its own unique arm ID, checksum manifest, and evidence decision.
- Related files: `docs/STATUS.md`, `docs/VALIDATION.md`, `deploy/ec2/README.md`, `scripts/lib/final-campaign-contract.sh`

## 0039. Stop failed combines early, fail undecryptable slots, and bound share generation separately

- Date: 2026-12-28
- Status: Accepted
- Context: A review of the parallel implementation found that a failed combine always ran every sub-batch, although the serial loop stopped at the first failure, and that attempts above the failing sub-batch were reported as zero. It also found that a ciphertext with a valid proof but an altered AEAD payload left a slot with neither a result nor a failure. Local share generation was still serial and takes about 300 ms at B=512 on `c8i.2xlarge`.
- Options considered: keep reporting only the serial attempt prefix; reuse `max_combine_workers` for share generation; drop only the undecryptable ciphertext.
- Decision: Start no higher sub-batch after a failure, and charge every attempt that ran. This replaces the attempt-reporting rule in decision 0031 for failed multi-worker calls; lowest-failure selection is unchanged. Record a terminal `combine` failure when a budget is spent or every operator's share for the failing sub-batch has been tried. Add an optional `limits.max_share_workers`, defaulting to one.
- Rationale: Charging real work keeps the recovery budget a bound on CPU use. A separate limit keeps phase attribution clear, for the reason that decode has its own limit. Dropping a ciphertext would change which transactions a slot commits to, so it is left as an open protocol question.
- Consequences: Attempt counts of failed multi-worker combines can vary with scheduling. A slot with an undecryptable payload and a missing operator share still ends only at the evaluator deadline. Campaign identity, bundle, remote-evaluator, and validator contracts must carry the share limit before any campaign uses more than one share worker. Runtime changes need a newly frozen source; existing evidence stays bound to its own source and must not be pooled with later runs.
- Related files: `bte/btd-impl-main/be/combine_parallel.go`, `bte/btd-impl-main/be/share_parallel.go`, `bloc-node/internal/app/node.go`, `docs/modules/bte.md`, `docs/modules/bloc-node.md`

## 0040. Prove decryption shares and drop garbage instead of failing the slot

- Date: 2026-12-28
- Status: Accepted
- Context: One corrupt operator could stop every slot. An unreadable list or a malformed ciphertext failed the slot at decoding, and a ciphertext with a garbage payload plus one withheld share left it pending. The node judged shares only by whether payloads opened, so it could not tell a bad share from a bad payload and could not safely discard either.
- Options considered: keep searching share subsets and fail the slot; lower the threshold to `f+1`; discard a payload once enough subsets fail; or attach a public proof to every share, as BEAT-MEV section 6 proposes.
- Decision: Attach a 64-byte Chaum-Pedersen proof to every share, bound to batch, sub-batch, operator, and aggregate ciphertext. Publish each operator's verification key in the cluster config. Count only proven shares toward the unchanged `2f+1` threshold and combine each sub-batch once. Before planning, drop unusable lists, unparsable ciphertexts, and ciphertexts with a wrong validity proof. After combining, discard only the payloads that do not open.
- Rationale: With `2f+1` proven shares the key is certain, so a payload that does not open is garbage for every correct node, and all of them discard the same one. Dropping before planning depends only on agreed bytes and shared config, so `BatchID` still matches. The subset search is no longer needed. Lowering the threshold would weaken secrecy margins without separating bad shares from bad payloads.
- Consequences: Replaces the subset recovery of decisions 0004 and 0031 and the whole-slot `combine` failure for undecryptable payloads in 0039. Capsule proofs are now checked once, during decoding, so decode, share-generation, and combine times are not comparable with earlier sources. Cluster configs must be regenerated and all nodes upgraded together; frozen campaign bundles still load, because keys are derived from their verified secrets. `max_combine_attempts_per_sub_batch` is still accepted but has no effect. Dropped items are not refilled, and fees are self-declared, so garbage can still take block space. ACS liveness gaps and the missing slot deadline are unchanged. New performance evidence needs a new frozen source.
- Related files: `bte/btd-impl-main/be/share_proof.go`, `bte/btd-impl-main/be/cluster.go`, `bloc-node/internal/app/node.go`, `bloc-node/internal/app/byzantine_test.go`, `docs/ARCHITECTURE.md`, `docs/modules/bte.md`, `docs/modules/bloc-node.md`

## 0041. Give every accepted list an equal quota of the merged batch

- Date: 2026-12-28
- Status: Accepted
- Context: Merge ranked the pooled entries of all accepted lists by self-declared fee. One corrupt operator could therefore fill the whole batch with high-fee garbage, or take all configured gas with one entry. Batch size follows demand, so garbage could also turn a quiet batch into a full, slower one.
- Options considered: keep fee ranking; cap each operator at `1/N` of the batch; let lists take turns choosing entries, with or without lending unused gas; or cap each list at an equal part of the accepted lists' total.
- Decision: Keep fee ranking, but let each accepted list use at most `ceil(maxTxs / m)` places and `ceil(maxGas / m)` gas, where `m` is the number of usable accepted lists. Charge a shared entry to the containing list with the fewest used places, with slot-rotated ties. Do not lend unused quota. Treat conflicting copies of one ciphertext as separate versions tied to the lists that sent them.
- Rationale: Dividing by `m` keeps a busy batch full when some lists are missing; dividing by `N` left about 30% of it empty in simulation with 7 of 10 lists. Lending unused gas let one corrupt list take up to 74% of it in a simulated quiet slot. Taking turns gave almost the same batches as fee order once the quota was hard, with more complexity.
- Consequences: At most `F` of at least `2F+1` accepted lists are corrupt, so they hold a minority of a full batch when the ceiling is much larger than `N` (at most 222 of 512 places at n10); rounding up loosens this for very small ceilings. Entries that need more gas than one quota are never selected, small gas remainders can stay unused in each list, and an operator that alone holds many entries places only its quota per slot. Users who flood honest lists, and unverified fee and gas claims, need a separate mechanism. The selected batch can differ from earlier sources, so all nodes must upgrade together, and new performance evidence needs its own frozen source.
- Related files: `bloc-node/internal/app/inclusion/merge.go`, `bloc-node/internal/app/inclusion/merge_quota_test.go`, `bloc-node/internal/app/byzantine_test.go`, `docs/ARCHITECTURE.md`, `docs/modules/bloc-node.md`

## 0042. Carry signed placeholders with a built-in penalty in the lists

- Date: 2026-12-29
- Status: Accepted
- Context: List entries were ciphertexts with fee, gas, and sender claimed by the operator. Nobody could check the claims, users could flood honest operators with garbage at no cost, and an encrypted transaction could be copied and decrypted under another name. Encrypted transactions reach operators through the public mempool, inside an ordinary signed Ethereum transaction (the placeholder).
- Options considered: a signed ticket backed by a deposit contract; or a penalty paid by the placeholder itself, charged only when the placeholder stays in the block.
- Decision: Lists carry only the raw signed placeholder. It names the target slot, the hash and gas limit of the encrypted transaction, and sends ETH worth at least the reserved gas times the maximum fee to a penalty contract. The ciphertext proof is bound to the placeholder's sender. After decryption the transaction must match the promised hash and gas; otherwise the placeholder stays and is recorded with its penalty. Select at most one placeholder per account. An entry without a recoverable signature uses up its list's quota.
- Rationale: The user's own signature fixes every value the merge ranks and charges by. A penalty inside the placeholder needs no locked funds, extra messages, or charging step by operators, and honest users never pay it, because their transaction replaces the placeholder at the same nonce. Users are assumed to target a slot this cluster proposes and to submit just in time.
- Consequences: The prototype checks and records outcomes only; the contract is designed, not built. A signature does not show that the account has ETH, and an altered copy looks signed by a random account, so garbage from empty accounts stays free until balances and the base fee are checked against Ethereum state. The decrypted transaction's sender and nonce are not compared, because test transactions and mock placeholders use different accounts. Small transactions reserve the placeholder's own gas (about 73,000 for 256 bytes), and unused reserved gas is not charged. Merge now recovers senders (about 9 ms for four identical 512-entry lists on a laptop). The list wire format, `encrypted_hashes` (now `placeholder_hashes`), and the corpus schema (`bloc-encrypted-corpus-v2`) changed: all nodes upgrade together, corpora are regenerated, and new performance evidence needs its own frozen source.
- Related files: `bloc-node/internal/app/placeholder/placeholder.go`, `bloc-node/internal/app/inclusion/merge.go`, `bloc-node/internal/app/node.go`, `bte/btd-impl-main/be/cluster.go`, `mempool-il/internal/mempool/encrypted_corpus.go`, `docs/ARCHITECTURE.md`, `docs/modules/bloc-node.md`, `docs/modules/mempool-il.md`

## 0043. Check placeholder balances against the parent block the lists agree on

- Date: 2026-12-29
- Status: Proposed (not built)
- Context: A signed placeholder can only be charged if its account can pay. Ethereum nodes already refuse transactions that the sender cannot cover, so honest operators rarely receive such placeholders, but a corrupt operator can put them straight into its own list. Different nodes may see different chain heads, and different balances would give different batches and `BatchID`s.
- Options considered: let every node use its own head; add a separate agreement on the head; or let the accepted lists choose the parent block.
- Decision: Each list names the hash of the parent block its operator sees. After ACS, use the hash named by the most accepted lists, if at least `F+1` name it; ties go to the smaller hash. If no hash qualifies, end the slot before any share is released. During merge, skip an entry unless the account's balance covers the penalty plus the placeholder's gas limit times its maximum fee, its nonce is the account's next one, and the maximum fee covers the new block's base fee, all in the state after that parent block.
- Rationale: The choice depends only on agreed bytes and adds no message. `F+1` lists include at least one correct operator, so the block exists and can be fetched. The block being built needs one agreed parent anyway.
- Consequences: Every operator needs an Ethereum client, and a node that has not seen the parent block must fetch it before merging. Lookup time is not measured. The prototype has no Ethereum client, so this remains a documented limitation; adding it later changes the list wire format and needs new performance evidence.
- Related files: `bloc-node/internal/app/inclusion/merge.go`, `docs/modules/bloc-node.md`

## 0044. Require a minimum penalty per placeholder

- Date: 2026-12-30
- Status: Accepted
- Context: The penalty is the reserved gas times the maximum fee, so it is almost nothing when fees are low: at a 0.2 gwei maximum fee, filling 512 places with garbage costs about 0.007 ETH.
- Options considered: keep the current rule; fix the amount in code; let each operator choose; or share one configurable amount.
- Decision: The penalty must be at least the larger of `reserved gas * maximum fee` and `blockspace.min_penalty_gwei`. All operators use the same value, because it decides which entries are valid and so changes the batch and `BatchID`. The default is 1,000,000 gwei (0.001 ETH), and an omitted or zero value means the default. Nodes check it when they build a list and again when they merge.
- Rationale: A penalty deters an attacker only if it costs more than spoiling the block gains. No source gives an amount for this design: published designs either state that principle or use a number without deriving it. The default was therefore checked against what blocks earned. In 6,009 blocks sold through five public relays over 24 hours on 2026-12-29, the median payment was 0.0077 ETH and the 99th percentile 0.125 ETH; 99.7% paid less than the 0.512 ETH that filling 512 places costs at the default. In the economics ledger (9,674 blocks, May 2025 to April 2026, only blocks with a transaction linked to Flashbots Protect), 99.4% earned less than that. Honest users pay it only if their transaction does not replace its placeholder, but their account must hold it.
- Consequences: Payments are a stand-in for the attacker's gain, which can also come from outside the block. One fixed amount does not deter attacks on the most valuable blocks (the largest payment in the sample was 11.83 ETH), and an attacker needs fewer than 512 entries when the batch is smaller or only one list quota is targeted. Review the amount when earnings or the ETH price change. Nothing is charged until the penalty contract and the balance check (0043) exist. Mock placeholders must pay at least the cluster's value, so `mempool-il` has a matching flag.
- Related files: `bloc-node/internal/app/placeholder/placeholder.go`, `bloc-node/internal/app/inclusion/`, `mempool-il/internal/mempool/replay_placeholder.go`

## 0045. Keep the placeholder's own payment as the only penalty

- Date: 2026-12-30
- Status: Accepted
- Context: An entry reserves at least its placeholder's own gas, about 73,000 for a small transaction, because the placeholder carries the ciphertext and may have to run to pay the penalty. A second, smaller signed transaction that only pays the penalty would reduce this to about 25,000. It was proposed on 2026-12-29 and never built.
- Options considered: keep the placeholder's payment as the penalty; or carry a separate penalty transaction in the placeholder's calldata.
- Decision: Keep only the placeholder's payment.
- Rationale: The batch is meant to be the block prefix, and builders fill the rest after decryption. They can see the gas the batch really uses, so reserved gas that stays unused is not lost to the block. It only limits how many encrypted transactions enter the batch. The separate transaction would add a wallet signature, about 150 bytes, and a signature check per entry, and would change the placeholder format.
- Consequences: Garbage that stays in the block uses the placeholder's full gas, which its sender pays for. If batches grow until reserved gas limits them, reconsider this: for half transfers and half 200,000-gas swaps, an estimated 462 of 512 entries fit under a 60 million gas limit. The builder step and prefix enforcement are future work (see the roadmap).
- Related files: `bloc-node/internal/app/placeholder/placeholder.go`, `docs/ROADMAP.md`

## 0046. Measure the final latency results as one set on one frozen build

- Date: 2026-12-30
- Status: Accepted
- Context: The accepted 12-cell gate has 30 attempts per cell on source `b718bed`, before share proofs, list quotas, signed placeholders, and the minimum penalty. Earlier plans asked for 1,000 attempts in every cell. The user chose a main matrix plus region and fault runs on current `main`, and required the latest protocol version in every run.
- Options considered: 1,000 attempts in every cell; one long launch per cell; or several shorter launches, with 1,000 attempts only where p99 is reported.
- Decision: `deploy/ec2/plan-final-thesis-matrix.sh` lists the 39 launches. Every main cell (n 4/7/10, batch 8/32/128/512, three regions) gets three launches of 100 attempts. Batches 32 and 128 get two more launches of 350, for 1,000 in total. Batches 32 and 128 also run in one availability zone and across US East, Frankfurt, and Tokyo. Batch 128 runs with the last `f` operators faulty: an empty list, withheld shares, or invalid shares. All launches use `c8i.2xlarge` operators with 8 combine, decode, and share workers. `assert-thesis-set` accepts the results only when every planned launch is complete and all share one source, one image pair, and one bundle per committee and batch domain.
- Rationale: Attempts within one launch share instances and network conditions, so several launches show variation that one long launch hides. Medians and p95 do not need 1,000 attempts. Share generation ran on one core in earlier AWS runs only because the campaign tools could not set its worker count.
- Consequences: No earlier AWS result may be pooled with this set. A protocol change after the first launch invalidates the set. With an omitted list, the equal list quotas leave part of the batch unused, so those runs select fewer than 128 transactions and must be reported with their selected count. An AWS launch still needs the user's explicit approval.
- Related files: `deploy/ec2/plan-final-thesis-matrix.sh`, `scripts/lib/final-campaign-contract.sh`, `scripts/lib/campaign_artifacts.py`, `docs/VALIDATION.md`

## 0047. Collect remote slot results in parallel

- Date: 2026-12-30
- Status: Accepted
- Context: `eval-remote` downloaded each operator's full result one after another, and downloaded all of them again until the last operator was ready. In the accepted AWS gate, an n10/B512 slot took about 8.7 s although the protocol took about 2.1 s.
- Options considered: keep the sequential collection; return smaller results; or ask all operators at the same time.
- Decision: Ask every operator that has not answered yet at the same time, and never download a finished result twice. Campaign scripts also prepare hosts in parallel and check for finished blocks every three seconds.
- Rationale: Operators record their own timestamps, and a result can be downloaded only after its operator has finalized the slot, so the measured latency does not include collection. Results keep their format and are still compared across all operators.
- Consequences: Slots follow each other with a shorter idle gap than in earlier AWS runs. This is one more reason not to pool earlier results with the final set. `harness_wall_us` is not comparable across this change. Compare the first launch with the earlier n4 gate before continuing.
- Related files: `bloc-node/internal/app/eval_persistent.go`, `scripts/lib/final-campaign-lifecycle.sh`

## 0048. Measure slots 12 seconds apart as a separate set

- Date: 2026-12-30
- Status: Accepted
- Context: In the final set, the first slot after a pause of a few seconds took longer than slots run back to back. In the first three-region launches, its median was about 90 to 110 ms higher at batch 8 and 250 to 270 ms higher at batch 128. The difference was about 1 to 2 ms when all operators were in one zone, so it depends on network round trips. The exact mechanism is not proven; a congestion window that shrinks while the connection is idle would explain it. Ethereum slots are 12 seconds apart.
- Options considered: report only the pauses that the existing runs contain; replace the back-to-back runs; or add runs with 12 seconds between slot starts.
- Decision: Keep the back-to-back set and add the `thesis-interval` phase. `eval-remote --slot-interval 12s` waits before every slot, including the first one of a block. The user chose this on 2026-12-30.
- Rationale: The spaced runs match how BLOC would be used. The back-to-back runs show what sustained load does, and each existing launch and batch has only nine measured slots after a pause.
- Consequences: The two sets use different sources, although the operator code is the same, and must not be pooled. Real deployments may carry other traffic between slots, which this does not model. Each launch still needs the user's approval.
- Related files: `bloc-node/internal/app/eval_remote.go`, `scripts/lib/final-campaign-contract.sh`, `deploy/ec2/plan-final-thesis-matrix.sh`, `docs/VALIDATION.md`
