# Status

- Last reviewed: `2026-12-29`
- Active milestone: `M5. Performance, Scaling, And Resource Evidence`
- Latest completed milestone: `M4. Evaluation Readiness And Prototype Hardening`
- Last known good source: `7d462dc58e6c6a2f763deeded120cd9891fecd63`

## Current Prototype State

The implemented prototype supports the complete local BLOC path: operators
construct encrypted inclusion-list proposals, reach slot-scoped ACS agreement,
deterministically merge and plan the accepted ciphertext set, exchange bounded
threshold-decryption shares, and materialize the same ordered plaintext
transactions.

The active integration uses libp2p-authenticated operator messaging, scoped BTE
decoding, deterministic BEAT-MEV `Opt-2` sub-batching, bounded proposal and
envelope sizes, root-bound RBC reconstruction with post-decode commitment
verification, bounded share retention/recovery, split public configuration and
operator-local secrets, durable bounded terminal slot failures, node-owned
bounded mempool HTTP requests, non-contaminating host resource sampling and
validation, p99-capable Type-7/order-statistic reporting, balanced seeded
long-campaign scheduling, explicit terminal-attempt accounting, a deterministic
500-transaction balanced client corpus with one plaintext/encrypted measurement
per target, a separate nested 512-target representative protocol corpus,
Prometheus metrics, local evaluators, VM/EC2 remote evaluation, opt-in finalized
`bloc-acs-trace/v3` diagnostics with fail-closed evaluator artifacts, and a
locally validated `persistent-lanes` mode that isolates control and data
application streams while retaining fresh and single-stream modes. Issue #30
now selects trace-off `persistent-lanes` with broadcast ECHO as the active M5
development candidate for the complete three-region n4/n7/n10 and
batch-8/32/128/512 matrix; this is an evaluation selection, not an accepted
thesis performance claim.
Issue #33 now implements bounded parallel Opt-2 sub-batch combine with two
workers for new BMax-512 evidence while preserving serial subset enumeration,
deterministic failure/attempt semantics, and the existing stream/RBC/ACS
candidate. Its local ten-sample isolated benchmark and n4/n7/n10 B=512 smokes
pass as validation-only evidence. The pre-publication review is complete with
full normal suites, the full BTE race suite, a 20-repetition focused parallel
combine race gate, campaign/Terraform contracts, and clean branch/design review.
The user explicitly waived the impractical full `bloc-node` race suite after
45- and 90-minute CPU-bound timeouts produced no race finding; it is not
represented as a pass. Real bundle generation then exposed and regression-fixed
one strict mempool campaign-identity decoding gap. Clean source
`7d462dc58e6c6a2f763deeded120cd9891fecd63` is published and frozen with BLOC
image `sha256:16c57d493ddf21c61841c791b5c0466902f3d1b6ef0bdd6a93ea0dd4078e3846`
and mempool image
`sha256:b695e66930244ce78106c1331251a8521fd3350356535a1097e52f21b329ffc3`.
All three fresh n4/n7/n10 BMax-512 worker=2 bundles independently reverify and
their exact three-region extension-pilot `--validate-only` commands pass.
The authorized independent three-region pilots then completed with all
lifecycle, controller-job, phase, cleanup, empty-state, and fresh authenticated
absence gates passing. Successful/attempted counts were `29/30`, `29/30`, and
`16/30` at n4/n7/n10; every attempt remained cross-node consistent. Type-7
total-slot p50/p95 were `9707.420/11539.625`, `9367.011/11274.385`, and
`9984.553/11288.223 ms`; combine p50/p95 were `6520.757/7404.462`,
`6471.354/6493.887`, and `6492.668/7712.309 ms`. The n10 cell's 14 deadline
misses are a negative scaling boundary and prohibit continuation; none of the
30-observation cells supports p99. Provider-cache-free retained artifacts have
231/337/420 verified checksum entries under their respective `results/ec2/`
roots. No issue #33 AWS resource remains.
Issue #34 adds accepted local-only B=512 combine-worker scaling evidence from
source `53180f1e5ce3d39464715ef52eef38ed339eafd9`: all 12 n4/t3, n7/t5, and
n10/t7 × workers 1/2/4/8 cells retained 30 observations at `GOMAXPROCS=8`,
with effective workers equal to configuration and 46 sub-batches. Type-7 p50
speedup ranges from `1.967x`--`1.991x` (two workers) to
`6.481x`--`6.875x` (eight); this remains local implementation evidence only,
does not alter the frozen worker-two AWS inputs, and supports no AWS, p99, or
thesis-latency claim.
New [issue #35](https://github.com/VascoMS/bloc/issues/35) is the active
parallel ciphertext-decode development campaign. It retains issue #33's
decode-dominant B=512 phase attribution and issue #34's local-only
combine-worker scaling as motivation while keeping all resulting evidence
separately labeled. Its bounded decode implementation now has accepted
local-only B=512 evidence at
`results/local/parallel-decode/b512-workers-1-2-4-8-20260927/`, bound to clean
source `b8d37043fd961f02771032da03457cfe823a5dcf`: 360 benchmark
observations (30 for every n4/t3, n7/t5, n10/t7 × workers 1/2/4/8 leaf), with
worker two improving decode p50 for all committees and staying inside each
≤10% bytes/allocation gate. Worker-one control and worker-two candidate
persistent-lanes smokes each retained three successful, consistent,
deadline-met BMax-512 observations per committee; every candidate total-slot
p50 met the ≤5% regression gate. `decision.json` records worker two as a local
deployment candidate with no failed gates. The harness startup timeout is 90
seconds while the slot deadline remains 12 seconds. Contract, accepted-input,
and final checksums were verified before report regeneration. The pre-hardening
20260925 campaign is rejected diagnostic-only evidence; the retained nonzero
sandbox EPERM control attempt is also excluded. This
is neither AWS, p99, nor thesis-latency evidence: it allocated no AWS resources
and does not authorize AWS activity.
Issue #36's separately authorized n4/B=512 three-region `c8i.xlarge` pilot
is complete at clean source `3886e44360a7ceb22d4f5318f82fa0ac5714414c`
with digest-pinned images and independently verified matched bundles. Retained
`2/2` and `4/4` arms are
`results/ec2/bloc-ec2-i36-tr-n4-b512-w2-p4/` and
`results/ec2/bloc-ec2-i36-tr-n4-b512-w4-p1/`. Each had 30/30 successful,
cross-node consistent, deadline-met measured slots in three blocks. Total-slot
p50 was `3588.507 ms` and `3128.565 ms` respectively, a `12.82%` lower p50
for `4/4` in this preliminary comparison. Both phase and authenticated cleanup
validators passed; each deployment destroyed 39 resources, fresh regional/IAM
absence checks passed, and both 231-entry checksum manifests verify. Earlier
`2/2` attempts p1/p2/p3 remain invalid diagnostics with no measured slots and
verified cleanup. The issue update is pending explicit publication approval
after automatic approval review rejected the AWS evidence comment. These 30
observations do not support p99, n7/n10, or thesis-latency claims.
Issue #37's separately authorized n7/B=512 three-region C8i pilot is complete
at clean source `4325517b4be312267f2fd3f66b24c70b4f68202e` with one
digest-pinned image pair and independently verified matched bundles. Retained
`2/2` and `4/4` arms are `results/ec2/bloc-ec2-i37-tr-n7-b512-w2-p1/` and
`results/ec2/bloc-ec2-i37-tr-n7-b512-w4-p1/`. Each had 30/30 successful,
cross-node consistent, deadline-met measured slots in three blocks. Total-slot
p50 was `3636.662 ms` and `3175.069 ms`, respectively, a `12.69%` lower p50
for `4/4` in this preliminary comparison. Both phase/cleanup validators and
fresh authenticated regional/IAM absence checks passed, with empty Terraform
state and 42 resources destroyed per arm; both 339-entry checksum manifests
verify. These n7 rows remain separate from n4 and T3 evidence and do not
support p99, n10, or a thesis-latency claim.
Issue #38 established the storage convention before a proposed lower-batch
parallelization campaign. The local catalog indexes historical locations and
possible duplicate checksum manifests without moving bytes or reclassifying
accepted, rejected, or diagnostic evidence. Future raw attempts, private
bundles, and derived analysis follow the storage procedure in
[WORKFLOWS.md](WORKFLOWS.md).
Issue #39 is the user-authorized C8i three-region development campaign for
n4/n7/n10 × B8/32/128/512. The runner, materializer, Terraform, and artifact
contracts admit its C8i shapes. Focused runner/artifact/materializer tests,
the normal `bloc-node` suite, campaign runner portability, Terraform
validation, and `git diff --check` passed at the source freeze; the complete
`bloc-node` race suite remains user-waived. Clean source
`b718bedf836d1c38e391c9dd870ba9eb8f4f1880` and digest-addressed
linux/amd64 BLOC and mempool images remain frozen. On 2026-10-06 the applied
Standard On-Demand quotas reached 40/32/32 vCPUs in US East, Ireland, and
Frankfurt, enabling the three-arm n10/B=512 sizing pilot.
All three separately retained pilot arms passed 30/30 measured attempts,
cross-node consistency, the 12-second deadline, effective worker checks,
phase validation, full teardown, authenticated regional/IAM absence, empty
Terraform state, and checksum verification. Total-slot p50 was `3296.57 ms`
for `c8i.xlarge` 4/4, `2565.45 ms` for `c8i.2xlarge` 4/4, and `2300.47 ms`
for `c8i.2xlarge` 8/8. The two matched comparisons favor
`c8i.2xlarge` 8/8 for the full matrix; the 30-observation pilot supports
descriptive p50/p95 only. Raw roots and hashes are in
`results/analysis/i39-c8i-matrix-20261006/PILOT.md`; historical n4/n7 and
T3 evidence remains separate. Exact BMax128 and BMax512 bundles for each
committee at the selected setting are now verified. The user clarified that
every one of the 12 cells must pass a separate 30-measured-attempt gate before any
1,000-observation phase. All 12 `extension-pilot` commands pass side-effect-free
validation. The prematurely launched n4 B8/32/128 full phase was stopped
before measurement, retained as an invalid diagnostic, and fully destroyed;
authenticated regional/IAM absence and empty Terraform state passed. It is
not latency evidence. On 2026-10-06–07, all 12 distinct 30-attempt gate cells
passed: 360/360 measured attempts were successful, consistent, and within the
12-second deadline. Each cell passed phase/checksum validation, full destroy,
independent authenticated AWS resource absence, and empty Terraform state.
Total-slot p50 for B8/32/128/512 was `247.31/291.63/683.25/2155.06 ms`
at n4, `299.60/480.86/838.76/2201.83 ms` at n7, and
`362.15/483.55/858.03/2301.66 ms` at n10. B8 used six effective combine
workers under its six Opt-2 sub-batches; all other cells used eight. The
ignored `results/analysis/i39-c8i-matrix-20261006/GATE.md` records the
individual roots, hashes, p95, and non-additive phase means. These 30-run
cells establish feasibility and descriptive latency, not p99. The first n4
B8/32/128 1,000-observation phase was then started, but the user deferred the
full campaign while it was measuring. It was stopped before completion;
no measurement files were retained or accepted. Manual Terraform destroy
removed 39 resources, three temporary key pairs were deleted, the cleanup
validator and independent authenticated regional/IAM/empty-state audit passed,
and 22 diagnostic files verified against checksum-manifest SHA-256
`73029b7cad720bdafc16906e5a39f309fddea3126702cf30a4af62f0315f791d`.
This attempted full phase is an invalid diagnostic, separate from the 12
accepted gate cells. The six 1,000-observation phases are now deferred at the
user's request.
The source-led protocol review and current module boundaries are documented in
[ARCHITECTURE.md](ARCHITECTURE.md), the module deep dives, and the [PIR evidence
register](archive/PROTOCOL_IMPLEMENTATION_REVIEW_2026-07.md).
The cumulative issue #23--#26 communication diagnosis is retained in
[ACS_COMMUNICATION_LATENCY_FINDINGS_2026-09.md](archive/ACS_COMMUNICATION_LATENCY_FINDINGS_2026-09.md).

This remains a research prototype. It does not provide production DKG or key
custody, a cryptographic common coin,
execution-client validation, Builder API compatibility, proposer signing,
slashing protection, or PBS prefix enforcement.

## Latest Completed Milestone

M4 is complete. Its now-superseded evaluation candidate was source
`2bc8efc9269798a7f7ab58021f8b9bda1012ae5d` and local immutable image
`bloc-node@sha256:ee99ceb095e241fb75af930e5b2c0674ba2fa32f63abba754882aa5611f7b754`.
That historical image contract was `linux/amd64`, user `10001:10001`, entrypoint
`["bloc-node"]`, and default command
`["run","--config","/config/cluster.json"]`.

Validation logs are retained under the ignored root
`results/release-candidate/2bc8efc9269798a7f7ab58021f8b9bda1012ae5d/validation/`.
All four Go module suites, chart tests, normal and targeted race suites, both
BTE decoder fuzz targets, Terraform validation, runner portability, local
evaluation, full-path BTE benchmarks, and standard/mock-placeholder Compose
rehearsals passed. The exact-source ACS campaign
`results/local/acs-common-subset-safety/rc-2bc8efc/` passed 1,000 delivery
schedules, the 100-slot sustained gate, the 180-slot compatibility matrix,
identity checks, and Merge/Plan attribution.

Issue #8's accepted validation-only distributed preflight is retained at
`results/local/distributed-preflight-2bc8efc/`. It exercised all primary and
extension configurations from the frozen source with complete, consistent
artifacts and chart-loader compatibility. It collected no resource evidence and
supports no local performance claim.

The accepted M3 three-region evidence remains at
`results/ec2/m3-three-region-synthetic-accepted-20260718-1/`. Issue #13's
balanced 500-target client-overhead artifact remains separate from the
`28/50/12/8/2` 100-target full-protocol workload. Their scoped claims and the
release-candidate configuration contract are defined in
[VALIDATION.md](VALIDATION.md).

## Open Blockers And Risks

- **Issue #30's n10 BMax-128 pilots are accepted; the corrected n4/batch-512
  pilot records a performance boundary and stops ordered continuation:** clean source
  `95a3d039ca3c3a6079baa33ce78a5de4fc31e72d`
  implements the user-approved deterministic 12-cell trace-off
  `persistent-lanes`/broadcast-ECHO matrix for `n=4/7/10` and batches
  `8/32/128/512`. The planner's red/green contract, complete lifecycle and
  remote-job suites, race-gate contract, 62 artifact tests, and both Terraform
  topology contracts pass without cloud access. New non-root `linux/amd64`
  BLOC and mempool images were built from that source and published to the
  existing immutable, scan-on-push, AES256 private-ECR repositories. Their
  exact references are
  `632783683536.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:c8583b8f9e10c78e74b1c1556fb63f576b84993d600073811a090d1fb91858b1`
  and
  `632783683536.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:3424f27384c8ffa594ac9a56cd1ee8c89b84605af5eeaea5bcbe5885cf757c66`.
  Both were pulled back by digest and inspected with their expected platform,
  non-root runtime identity, entrypoint, command, and exact repository digest.
  Checksummed public freeze evidence is under
  `results/release-candidate/95a3d039ca3c3a6079baa33ce78a5de4fc31e72d/issue-30-predeployment/`.
  The earlier 24-cell source `df7468cd8ae53b85637c614f345f98c3cccbd5b9`
  and its images are superseded for publication, while its unchanged runtime,
  bundle, module, chart, zero-AWS, local-smoke, and Linux/ARM64 race evidence
  remains relevant. Six topology-independent private bundles cover
  `(n,t)=(4,3),(7,5),(10,7)` at exact BMax 128 and 512. Their identity, CRS,
  corpus, prefix, self-decryption, secret-permission, and public-checksum gates
  pass under
  `results/release-candidate/df7468cd8ae53b85637c614f345f98c3cccbd5b9/issue-30-predeployment/`.
  All six write-once manifests are now bound to source `95a3d039` and the two
  immutable image digests, and all six passed an independent cryptographic
  re-verification. Exact frozen-source `--validate-only` invocations also pass
  for all 12 cells: the two primary n4/n7 latency profiles cover batches
  8/32/128, and six extension-pilot profiles cover n10 at 8/32/128 plus batch
  512 at n4/n7/n10.

  Authorized three-region readiness phase `bloc-ec2-i30-tr-n4-ready-p1`
  completed from those exact inputs with all lifecycle stages `ok`. Each batch
  retained 3/3 successful, consistent, deadline-met measurements. Total-slot
  p50 was `295.801/676.718/1972.466 ms` and ACS p50 was
  `232.458/353.482/519.595 ms` for batches `8/32/128`; these nine readiness
  observations are not p99-eligible. Both independent phase/cleanup validators
  pass. Terraform destroyed all 39 resources, a fresh authenticated audit found
  every scoped regional EC2/network/key and IAM category empty, and the state
  file has zero resources. The 115-file, provider-cache-free retained artifact
  and checksum manifest are under
  `results/ec2/bloc-ec2-i30-tr-n4-ready-p1/`.

  Pilot-first extension phase `bloc-ec2-i30-tr-n10-b8-p1` is also accepted
  from the frozen source/image/BMax-128 inputs. It retained `30/30` successful,
  cross-node-consistent, deadline-met observations across three blocks, with
  total-slot p50 `380.934 ms` and ACS p50 `290.982 ms`; it qualifies for a
  later full continuation but is not p99-eligible. All 11 lifecycle events and
  three controller jobs passed, Terraform destroyed all 45 resources, both
  independent validators and a fresh authenticated absence audit passed, and
  state is empty. Its provider-cache-free, 446-entry checksummed artifact is
  under `results/ec2/bloc-ec2-i30-tr-n10-b8-p1/`.

  The next pilot, `bloc-ec2-i30-tr-n10-b32-p1`, is accepted under the same
  contract with `30/30` successful, consistent, deadline-met observations.
  Total-slot p50 was `751.841 ms` and ACS p50 was `412.075 ms`; it qualifies
  for a later full continuation and is not p99-eligible. All lifecycle/jobs,
  phase/cleanup validators, the 45-resource destroy, fresh authenticated audit,
  empty state, and all 446 retained checksum entries pass. The preserved root
  is `results/ec2/bloc-ec2-i30-tr-n10-b32-p1/`.

  The third pilot-first cell, `bloc-ec2-i30-tr-n10-b128-p1`, is accepted
  under the same frozen BMax-128 contract with `30/30` successful,
  cross-node-consistent, deadline-met observations across three blocks.
  Total-slot p50 was `2283.689 ms` and ACS p50 was `640.273 ms`; it qualifies
  for a later full continuation and is not p99-eligible. All 11 lifecycle
  events and three controller jobs passed, Terraform destroyed all 45
  resources, both independent validators and a fresh authenticated absence
  audit passed, and state is empty. Its provider-cache-free retained root is
  `results/ec2/bloc-ec2-i30-tr-n10-b128-p1/`, with all 446 checksum entries
  verified.

  The original batch-512 pilot, `bloc-ec2-i30-tr-n4-b512-p1`, completed as
  complete but rejected negative evidence. All 5 warmups and all 30 measured
  attempts terminated consistently at node 0 with `reason=proposal`; no
  attempt completed, met the deadline, or contributes a latency quantile. The
  cause is a frozen deployment-contract defect: `deploy/ec2/operator-compose.yaml`
  still starts mempool-il with `-max-items 128`, while the evaluator requests
  512 candidates and requires the exact count. This defect is independent of
  `n`, so the n7/batch-512 and n10/batch-512 pilots are held rather than run
  with a known-invalid deployment. The negative artifact itself is complete:
  all 11 lifecycle events and three controller jobs passed, Terraform
  destroyed all 39 resources, the phase/cleanup completeness validators and a
  fresh authenticated absence audit passed, state is empty, and all 125
  provider-cache-free checksum entries verify under
  `results/ec2/bloc-ec2-i30-tr-n4-b512-p1/`. Correcting the deployment cap
  required an explicit frozen-source/provenance decision before more live
  batch-512 work. Decision 0030 now retains the accepted n10 batch-8/32/128
  pilots as preliminary source-`95a3d039` evidence and selects one corrected
  deployment source only for new n4/n7/n10 batch-512 pilots. The source groups
  remain labeled and cannot be pooled as final thesis evidence. The corrected
  lifecycle derives mempool `-max-items` from the validated bundle BMax and
  requires an exact-BMax readiness response before measurement. Its regressions,
  complete lifecycle/three-region adapter contracts, 62 artifact tests, runner
  portability, mempool module suite, and both Terraform topology contracts pass.
  Corrected deployment source `e632b04c07df89391c9b427ed32bf78bfdc6e2ac`
  and fresh n4/n7/n10 BMax-512 manifests passed those gates and exact-source
  validation while retaining the immutable runtime images and corpus contents.

  The corrected n4 pilot `bloc-ec2-i30-tr-n4-b512-p2` then passed exact-512
  readiness and retained all 30 measured attempts, but only `23/30` completed
  successfully, cross-node consistently, and within the 12-second deadline;
  seven timed out waiting for the Ireland operator result. Across the 23
  successful observations, Type-7 total-slot p50/p95 were
  `10132.754/11417.152 ms`, maximum was `11436.964 ms`, and ACS p50/p95 were
  `748.217/858.263 ms`. P99 is ineligible. The three blocks completed
  `4/10`, `10/10`, and `9/10`. All 11 lifecycle events and three controller
  jobs passed, both independent validators passed, Terraform destroyed all 39
  resources, a fresh authenticated absence audit and empty state passed, and
  all 230 provider-cache-free checksum entries verify under
  `results/ec2/bloc-ec2-i30-tr-n4-b512-p2/`. This is complete negative
  performance evidence, not a recurrence of the deployment-cap defect.

  Fixed-zone `t3.small` offerings pass and no running or pending instances were
  found in `us-east-1`, `eu-west-1`, or `eu-central-1`. Each region currently
  has a 16-vCPU Standard On-Demand quota, and the largest three-region n10 cell
  fits at `10/6/6` vCPUs. The previous 22-vCPU same-AZ shortfall is no longer an
  active blocker because that topology is outside issue #30. The conservative
  three-region n10 ceiling is `USD 15` for an extension pilot and `USD 20` for
  a full-or-boundary phase. Earlier n4/n7 and same-AZ evidence remains
  historical and cannot be merged into the replacement matrix. The narrowed
  campaign supports no new same-AZ versus three-region comparison. The user has
  authorized the complete AWS campaign after finalization and subsequently
  selected pilot-first ordering: run all six 30-observation extension cells
  before any 1,000-observation primary or extension continuation. The n10/batch
  8, 32, and 128 pilots are accepted. The corrected n4/batch-512 pilot crosses
  issue #30's at-least-three-timeout boundary, so the cell stops and does not
  qualify for a continuation. Because the recorded execution order required
  accepted n4 evidence before n7/batch-512 and accepted n7 evidence before
  n10/batch-512, neither larger batch-512 pilot was launched. Successful
  earlier preliminary cells were not rerun. Decision 0031 and issue #33 now
  explicitly supersede that ordered gate only for newly frozen two-worker
  BMax-512 evidence: n4, n7, and n10 are independent 30-observation cells after
  the pre-publication review, while every historical row keeps its source and
  worker label.

- **Issue #33's worker-two BMax-512 preliminary sweep is complete and n10 is a
  performance boundary:** n4 and n7 each retained `29/30` successful,
  consistent, deadline-met measurements; n10 retained `16/30`, with 14
  timeouts. Successful-run Type-7 total-slot p50/p95 were
  `9707.420/11539.625`, `9367.011/11274.385`, and `9984.553/11288.223 ms` for
  n4/n7/n10. Combine remained dominant at p50
  `6520.757/6471.354/6492.668 ms`. Against the separately labeled serial n4
  pilot, worker-two n4 reduced combine p50 by 12.5% and total-slot p50 by 4.2%,
  while increasing qualifying observations from 23 to 29; this is preliminary
  cross-source evidence, not a pooled or final thesis estimate. All three
  deployments passed 11 lifecycle events, three controller jobs, independent
  phase/cleanup validators, destroy of 39/42/45 resources, fresh regional/IAM
  absence audits, and empty Terraform state. The provider-cache-free retained
  roots are `results/ec2/bloc-ec2-i33-tr-n4-b512-p1/`,
  `results/ec2/bloc-ec2-i33-tr-n7-b512-p1/`, and
  `results/ec2/bloc-ec2-i33-tr-n10-b512-p1/`; all 231/337/420 checksum entries
  verify. The n10 boundary blocks any B=512 continuation pending an explicit
  architectural decision.

- **Persistent control/data lanes have accepted historical mechanism-only
  three-region evidence:** issue #25's finalized
  `bloc-acs-trace/v3` implementation now
  synchronously admits sends, seals at local ACS output, publishes only after
  terminal accounting completes, and records immutable pending-at-decision and
  READY trigger context. The combined lane smoke retained four sealed/finalized
  v3 records with balanced lifecycles and zero send failures, removing the
  accepted-v2 right-censoring blocker. The ten-sample observer result remains a
  warning: trace-on medians were `+7.673%` (`+0.120 ms`) at `n4/batch8` and
  `+2.015%` (`+1.419 ms`) at `n7/batch128`. Those absolute deltas are accepted
  as negligible for the matched multi-region objective, where both arms use the
  same tracing; the relative values remain visible.

  Issue #26's local gate passed complete normal/race suites, the lane smoke,
  and the ACS safety campaign. Matched persistent/lane diagnostics each
  retained 90/90 successful, consistent, deadline-met measured slots, 420
  finalized v3 traces including warmups, balanced lifecycles, and zero send
  failures. READY queue-wait p50 changed by
  `-24.3%/-36.1%/-16.7%` for batches `8/32/128`, while ACS p50 changed only
  `+0.016/+0.033/+0.043 ms`. This validates the local mechanism without
  demonstrating an ACS or WAN improvement and does not adopt the mode. Ignored
  artifacts are under `bloc-node/results/local/acs-persistent-lanes/` and
  `results/local/acs-common-subset-safety/acs-safety-20260906t09581788688726z/`.

  The authorized short matched n4 three-region control/treatment campaign is
  now accepted from frozen source `0caecb9298cb14923bfb07b63483ae90f864bba6`,
  one immutable BLOC image, one unchanged mempool image, and one verified
  identity/corpus bundle. Each arm retained 90/90 successful, consistent,
  deadline-met measured slots and 420 sealed/finalized v3 node traces including
  warmups, with exact measured schedules, balanced subtype lifecycles, and zero
  send failures. Both independent deployments destroyed all 39 Terraform
  resources and passed retained plus authenticated cleanup checks.

  At batch 128, per-node-trace READY queue-wait p50 fell from `126.493 ms` to
  `0.044 ms` (`-99.97%`); a 100,000-replicate paired run-cluster bootstrap puts
  the median difference at `[-315.570, -0.686] ms`. Critical-node first-RBC-
  output p50 fell from `422.542 ms` to `307.503 ms` (`-27.2%`), but RBC-output-
  quorum p50 was unchanged within uncertainty (`435.707 ms` to `433.699 ms`),
  and run-level ACS p50 moved from `518.620 ms` to `525.464 ms` (`+1.3%`,
  median-difference interval `[+0.758, +19.291] ms`). Batch-8 ACS was flat and
  batch-32's `-4.6%` p50 change was inconclusive. The mechanism therefore works,
  but it did not improve observed multi-region ACS latency and failed the
  specified `>=5%` batch-128 ACS gate. That result withheld thesis-facing
  adoption at the time; Decision 0028 now supersedes only the development-
  candidate selection by requiring a complete matched lane matrix. Same-AZ
  evidence was not collected, and no p99 or WAN tail claim is made from the
  earlier 30 observations.

  Full-slot latency also worsened in the later treatment deployment, reaching
  `+33.8%` at batch 128. Most of that shift occurred outside ACS in CPU-heavy
  merge/combine work (`+51.5%`/`+48.6%` p50), so the sequential, separately
  provisioned fleets do not support attributing that regression to stream
  lanes. It remains an explicit deployment-performance confound and reinforces
  the no-end-to-end-improvement conclusion. Accepted roots are
  `results/ec2/bloc-ec2-i26-tr-ps-v3-p1/` and
  `results/ec2/bloc-ec2-i26-tr-ln-v3-p1/`; reproducible ignored comparison
  output is under `results/local/acs-lane-campaign/issue-26-0caecb9/aws-analysis/`.

- **Issue #23 phase one is accepted; GossipSub phase two is deferred:** the final
  n4 four-arm campaign used source
  `7720b1f5bfce1997f611c1db95cead394b0349c4`, immutable BLOC image
  `sha256:87da6c9a447f73b8090e3b257dce94c357d64b97d644ea57e1150d4137426a34`,
  one identity/corpus bundle, batches `8/32/128`, five warmups, 30 measured
  repetitions, three balanced blocks, seed `20260621`, a 12-second deadline,
  and `bloc-acs-trace/v2`. Same-AZ fresh/persistent and three-region
  fresh/persistent each retained all 105 planned slots, 90/90 successful,
  consistent measured runs, and 420 node traces with zero ACS send failures.
  Fresh mode opened 21,174 same-AZ and 16,366 three-region measured logical
  streams; persistent mode recorded zero measured opens and 23,938/23,497
  same-AZ/three-region reuses. The matched analyzer accepted provenance and
  schedule identity in both topology pairs.

  Persistent streams reduced same-AZ ACS p50 from
  `17.534/27.715/63.439 ms` to `8.293/18.333/50.861 ms` for batches
  `8/32/128` (`-52.7%/-33.9%/-19.8%`). All three cells classify
  `acs-signal`; p50 intervals are non-overlapping, while the batch-128 p95
  intervals overlap. In three-region, p50 changed only from
  `233.209/237.621/515.948 ms` to `232.449/259.736/523.570 ms`
  (`-0.3%/+9.3%/+1.5%`), with overlapping p50 intervals in every cell. All
  three WAN cells and the cross-batch result classify
  `sender-finalization-only`: persistent mode removes fresh stream-finalize
  time, but does not produce an ACS latency signal. At batch 128 it also exposes
  head-of-line backpressure from the one-stream-per-peer writer: median
  per-node-trace queue wait rises to `545.796 ms`, versus
  `0.220/0.224 ms` at batches 8/32.

  Fresh logical-stream churn therefore contributes real same-AZ overhead but
  does not explain the cross-region increase. The WAN critical path remains
  RBC payload dissemination and successive RBC/BBA quorum dependencies:
  persistent first-RBC-output p50 is
  `72.434/144.454/428.540 ms`, and true-BBA-quorum p50 is
  `209.100/235.958/508.608 ms`. Direct persistent streams neither reduce the
  all-to-all message pattern nor remove those WAN-dependent rounds, and a
  single per-peer stream can serialize large concurrent messages. The later
  accepted issue #26 three-region lane diagnostic, summarized above, resolves
  the WAN question: isolating control traffic advances first RBC output but not
  RBC quorum or ACS completion. Same-AZ lane evidence was not collected, the
  mode was not adopted, and GossipSub is not an immediate action. No n7 or p99
  claim is made from either 30-observation diagnostic.

  All four runs completed recovery and teardown. Terraform destroyed 15
  resources per same-AZ arm and 39 per three-region arm; retained and
  independent authenticated EC2/EBS/VPC/key/IAM checks are empty, with peering
  records visible only as terminal `deleted` tombstones. Retained roots are
  `results/ec2/bloc-ec2-i23-p1-sa-fr-c4/`,
  `results/ec2/bloc-ec2-i23-p1-sa-ps-c4/`,
  `results/ec2/bloc-ec2-i23-p1-tr-fr-c4/`, and
  `results/ec2/bloc-ec2-i23-p1-tr-ps-c4/`; ignored flattened analysis views
  and outputs are under
  `results/local/acs-latency-attribution/issue-23-7720b1f/aws-analysis/`.
- **Replacement campaign execution:** the epochless hybrid-ciphertext wire,
  deterministic 512-target master corpus, immutable cluster-specific encrypted
  prefixes, and exact-count provider path are implemented. Network-independent
  n4/n7 identity generation, primary corpus binding, frozen-bundle verification,
  topology materialization, pull-only ECR access, immutable staging, health
  gates, separate latency/resource phases, failure recovery, and authenticated
  cleanup are implemented locally on issue #15's task branch. Real local n4/n7
  BMax-128 identities and 128-entry encrypted corpora are bound by final
  manifests to source `cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`, BLOC image
  `sha256:a58d8ef4ef5a674ce89341538798b47a422ffdc66d72637d8b3f4351282a2eec`,
  and mempool image
  `sha256:3c0c147a92d66c89293f9bda89967bded2ae22795bd37de09fa466ca4dbe38aa`.
  Both images were pulled back from immutable, scan-on-push private ECR
  repositories by digest and inspected as `linux/amd64` with their expected
  non-root users and entrypoints. Final bundle verification and every primary
  `--validate-only` permutation passed. The isolated chart environment passes
  37/37 tests, and the automated split race gate passes the complete normal
  application suite plus focused BTE, mempool,
  and concurrency-relevant application races. Earlier 10- and 30-minute
  package-wide race attempts exhausted their process time while actively parsing
  BMax-128 CRS material and reported no race. A clean detached execution
  worktree remains anchored at the frozen SHA while task documentation advances.
  Regional `t3.small` offerings and Standard On-Demand quotas satisfy the
  documented 16/4/4 vCPU requirement. The authorized n4 same-AZ pilot attempt
  `issue-15-same-az-n4-pilot-20260802T144509Z` was rejected before instance
  creation because IAM user `bloc` lacked `iam:CreateRole` for the generated
  `issue-15-*` role. Its seven partial network resources and temporary key were
  removed; direct authenticated EC2 checks and Terraform state are empty. The
  repository deployer policy now aligns role creation and inline pull-policy
  management under the `bloc-ec2-*` namespace and permits cleanup's global
  read-only `iam:ListRoles` and `iam:ListInstanceProfiles` calls. That policy was
  applied to IAM user `bloc`, and both list operations passed. Authorized retry
  `bloc-ec2-issue-15-same-az-n4-pilot-20260802T150441Z` then stopped during
  Terraform planning because its derived 68-character role name exceeds IAM's
  64-character limit; Terraform applied no resources and the temporary key was
  deleted. Authenticated cleanup output is fully empty, but the frozen same-AZ
  adapter's final jq assertion mis-groups the empty-array expression and rejects
  that valid document. The approved minimal tooling correction now rejects IDs
  longer than 47 characters and correctly accepts empty cleanup for both final
  topologies. Short-ID retry `bloc-ec2-i15-sa-n4-p1` created the expected 15
  resources but failed during staging before measurement because the controller
  setup created `/opt/bloc/ec2` without elevated permissions; an operator's CRS
  transfer also reset while cloud-init was still completing. Terraform destroyed
  all 15 resources and the key, and authenticated cleanup plus Terraform state
  are empty. The approved staging correction then added a bounded host-readiness
  gate, fail-fast transfers, and controller ownership. Retry
  `bloc-ec2-i15-sa-n4-p2` stopped before apply on a transient Terraform provider
  download failure and left no AWS resources. Retry `bloc-ec2-i15-sa-n4-p3`
  reused the exact locked provider, created the expected 15 resources, and passed
  materialization, staging, immutable-image verification, and service startup.
  Its health gate checked each node only once immediately after startup and
  failed before the BMax-128 services became ready. Failure recovery also omitted
  the required Compose image variables, so the retained logs contain an
  interpolation error instead of container output. Terraform destroyed all 15
  resources and the key; authenticated cleanup and Terraform state are empty.
  The approved correction now performs 60 ten-second readiness attempts and
  supplies both immutable image variables during log recovery; its focused and
  topology regressions pass. Retry `bloc-ec2-i15-sa-n4-p4` passed provisioning,
  materialization, staging, digest verification, and Compose startup, then the
  new gate exposed restart loops rather than slow initialization. The frozen
  config requires `/config/cluster.crs`, but `operator-compose.yaml` mounts the
  CRS at `/config/cluster.ec2.crs`. The encrypted corpus is staged with mode
  `0600`, so the non-root mempool image receives `permission denied` on
  `/corpus/encrypted-corpus.json`. The unrecoverable attempt was interrupted to
  avoid extended SSH retries; Terraform destroyed all 15 resources, the EC2 and
  local temporary keys were deleted, direct authenticated EC2/IAM queries are
  empty, and Terraform state contains no resources. The approved correction now
  exposes the canonical CRS mount read-only, stages public config/corpus inputs
  with mode `0644`, and bounds SSH connection attempts. Retry
  `bloc-ec2-i15-sa-n4-p5` passed provisioning, materialization, staging, exact
  digest verification, and Compose startup. Its mempool became healthy, proving
  the public-input correction, while BLOC restarted because the mode-`0600`
  `/run/secrets/operator.json` remained owned by the host `ubuntu` user and is
  unreadable by the frozen image's runtime identity `10001:10001`. No
  measurement began. Terraform destroyed all 15 resources, the EC2 and local
  temporary keys were deleted, authenticated resource queries are empty, and
  Terraform state contains no resources. The approved secret correction now
  retains mode `0600` and assigns only `operator.json` to `10001:10001`; its
  red/green and topology regressions pass. Retry `bloc-ec2-i15-sa-n4-p6` was
  interrupted during host readiness by the local execution channel's
  five-minute boundary before the ownership correction was exercised; its
  authenticated cleanup and state are empty. Persistent-session retry
  `bloc-ec2-i15-sa-n4-p7` passed provisioning, materialization, staging, secret
  ownership (`10001:10001 0600`), exact image verification, and startup. Both
  containers remained running, but the health gate cannot pass: Compose keeps
  mempool port 8080 internal while the gate probes host
  `127.0.0.1:8080`. No measurement began. The five instances and every exact
  p7 network/IAM/key resource were manually removed after the interrupted
  wrapper cleanup; authenticated queries, Terraform state, and local key checks
  are empty. The approved loopback-only binding and its resolved-Compose
  regression now pass on the task branch and were overlaid byte-for-byte onto
  the detached frozen worktree. Retry `bloc-ec2-i15-sa-n4-p8` passed frozen
  validation, provisioning, materialization, staging, exact image verification,
  and Compose startup. The loopback probe reached mempool successfully, then
  readiness failed because the operator host does not install `jq`, although
  the unchanged health command uses it to validate `returned_count=8`. No
  measurement began. Terraform destroyed all 15 resources, the EC2 and local
  temporary keys were deleted, and authenticated resource queries plus
  Terraform state are empty. The approved `jq` dependency was then added to
  both EC2 user-data variants with a real command-boundary regression and
  overlaid exactly onto the frozen worktree. Retry
  `bloc-ec2-i15-sa-n4-p9` passed validation, provisioning, staging, exact image
  verification, startup, and every readiness gate, proving the `jq` correction.
  The controller evaluator then failed all three batch invocations because the
  frozen runtime UID `10001` cannot create the requested output below the
  host-owned `/opt/bloc/ec2/results` bind mount. The measurement loop failed to
  propagate those SSH errors, artifact validation was not enabled, and the
  runner consequently wrote an incorrect `complete` manifest despite retaining
  no run measurements. Recovery logs also omitted required Compose `NODE_ID`,
  and automatic cleanup left the local private key after deleting its AWS key
  pair. The exact local key was removed manually. Terraform destroyed all 15
  resources; authenticated resource queries and Terraform state are empty. All
  attempts through p9 remain invalid and contain no metric observation. The
  approved fail-closed correction set then passed five independent red/green
  boundaries and was overlaid exactly onto the frozen worktree. Retry
  `bloc-ec2-i15-sa-n4-p10` passed provisioning, staging, exact image checks,
  startup, health, controller output, recovery, mandatory artifact validation,
  and automatic local/cloud cleanup. It retained nine measured attempts: all
  three batch-8 attempts completed consistently within the boundary, while all
  six batch-32/128 attempts failed before protocol execution. Each separate
  evaluator invocation restarted at slots 1-4, but the persistent nodes had
  already terminalized those slots during batch 8 and correctly returned
  `409 Conflict` (`slot N must be greater than previous slot 4`). The p10
  artifact is complete negative readiness evidence, not an accepted readiness
  pilot and not primary metric evidence. Terraform destroyed all 15 resources;
  authenticated resource queries and state are empty, recovery logs are usable,
  and the local temporary key is absent. The approved monotonic slot allocator
  now passes a red/green readiness and full-primary regression, is committed on
  the task branch, and is overlaid byte-for-byte onto the frozen worktree.
  Authorized retry `bloc-ec2-i15-sa-n4-p11` then passed the complete live
  readiness lifecycle. All nine measured attempts were successful, consistent,
  and within 12 seconds: batch 8 was 89.350--99.365 ms, batch 32 was
  312.324--319.261 ms, and batch 128 was 1.625--1.698 s. Slots were monotonic
  across batch invocations (`1--4`, `5--8`, and `9--12` including warmups), all
  four recovery logs are usable, the manifest and artifact validators pass,
  Terraform destroyed all 15 resources, authenticated local/cloud cleanup and
  state are empty, and the temporary key is absent. P11 is accepted readiness
  evidence. The authorized primary n4 same-AZ latency attempt
  `bloc-ec2-i15-sa-n4-latency-p1` then completed all 3,000 measured attempts:
  each batch retained 1,000 successful, consistent, deadline-met rows across
  all 10 blocks. Cleanup destroyed all 15 resources, authenticated queries and
  Terraform state are empty, all recovery logs are present, and no private key
  remains. The user approved invalidating the frozen validator's incorrect
  globally unique `run_id` assumption. Final attempt identity is now explicitly
  `(measurement_block, run_id)`; a 10-block regression accepts block-local IDs
  and still rejects duplicate pairs. The corrected final-phase and cleanup gates
  pass the retained artifact, so n4 latency is accepted without a live rerun.
  Two subsequent n7 latency launches stopped before measurement during staging.
  `bloc-ec2-i15-sa-n7-latency-p1` lost its one-shot SCP connection while
  transferring the immutable corpus to operator 4. The unchanged p2 retry also
  recorded `stage=failed` after three instances took about 17 minutes to become
  ready. Both attempts destroyed all 18 resources and their temporary keys;
  independent authenticated cleanup validation passes and Terraform state is
  empty. The approved staging-helper correction now gives SCP the same bounded
  connection/server-alive settings as SSH and retries each transfer at most
  three times. Recovery and exhaustion regressions, the complete local campaign
  runner suite, byte-identical frozen-worktree overlay, and n7 p3
  `--validate-only` passed. Authorized retry
  `bloc-ec2-i15-sa-n7-latency-p3` then provisioned the expected 18 resources and
  passed materialization, all seven corpus transfers, exact image verification,
  startup, and health. Measurement stopped during block 2 when the foreground
  controller SSH session timed out. The recovered controller artifact proves
  the remote batch-128 command nevertheless completed all 100 measured rows
  after terminal output stopped at row 71; block 1 is complete and block 2
  retains complete batch-32/128 cells, for 500 measured rows total. A blind
  command retry is unsafe because it can re-execute completed work against
  terminalized slots. The phase is invalid and incomplete. Terraform destroyed
  all 18 resources and the temporary key; independent cleanup validation passes,
  Terraform state is empty, and no private key remains. Resource phases are
  paused pending an explicit execution-tooling decision. The user approved the
  reconnectable option. The task branch now stages a controller-local helper,
  atomically claims one block/batch/first-slot job identity, launches it at most
  once, and polls durable status through short SSH connections. Tests prove a
  lost start response plus transient poll failures reconnect without duplicate
  execution, exhausted polling fails closed, a completed job can be reattached,
  nonzero/ambiguous/lost states remain terminal, job state is recovered, and the
  monotonic slot schedule is unchanged. Focused lifecycle/helper/contract,
  29 artifact tests, Bash syntax, diff hygiene, and complete runner portability
  pass. The helper and lifecycle were overlaid byte-for-byte onto frozen
  `cf36eb` with SHA-256
  `247158b5b9cdf0d4b7bc78b2907fd5c530e02266e3b8cbf9963ca7e8f7c84082`
  and `0c2e8d943636a1b9d4856f9d8a75f839d99fec7e173461fd8133e47ad033ebcf`;
  exact n7 latency p4 `--validate-only` passes. Authorized live p4 then passed
  provisioning, staging, exact image checks, startup, and health, and the
  reconnectable helper retained 30 unique job identities without a duplicate
  launch. The controller's unchanged 8 GiB root volume filled during the final
  block-10 batch-128 job: 29 jobs exited zero, the final job retained 74 of 100
  measured attempts, its `runs.jsonl` ends mid-JSON, and its atomic exit-status
  file is empty. The phase is invalid with 2,974 complete measured records and
  26 missing records; none are accepted or combined with n4. Recovery retained
  about 4.7 GiB of evaluator output but an optional resource-directory `rsync`
  ran despite the latency sampler being off and hung for more than nine hours;
  terminating only that subprocess allowed automatic teardown to continue.
  Terraform destroyed all 18 resources and deleted the key pair. Independent
  authenticated cleanup validation passes, Terraform state is empty, and no
  private key remains. Before a from-zero p5, the task requires an explicit
  decision to increase controller-only storage and to bound or skip optional
  resource recovery; source, images, corpus, schema, schedule, and protocol
  remain unchanged. The lifecycle also reports successful destroy and cleanup
  as failed after any earlier phase failure because its event labels use the
  cumulative status; the independent cleanup artifact is authoritative for p4.
  That decision is now approved and implemented on the task branch and frozen
  overlay: both final topologies allocate a 16 GiB encrypted controller root
  volume while operator volumes remain unchanged, recovery uses bounded rsync
  and omits resource directories when the sampler is off, and post-measurement
  lifecycle stages record independent outcomes. Regression-first lifecycle and
  adapter tests, both direct Terraform validations, static Terraform contract,
  29 artifact tests, race-gate contract, full runner portability, exact-overlay
  hashes, and exact frozen n7 p5 same-AZ and three-region `--validate-only`
  checks pass. Authorized live p5 then provisioned the expected eight
  `t3.small` instances in `us-east-1a` with 8 GiB encrypted operator volumes
  and the corrected 16 GiB encrypted controller volume. Materialization and
  staging passed, but the controller stopped answering SSH during its final
  digest-pinned image pull and verification. It was reachable again during
  recovery about one minute later. No service started and no measurement was
  attempted, so `bloc-ec2-i15-sa-n7-latency-p5` is rejected rather than metric
  evidence. Recovery, destroy, and authenticated cleanup all passed;
  Terraform destroyed all 18 resources, its state is empty, the AWS and local
  keys are absent, and the independent cleanup validator passes. The approved
  tooling correction now gives each exact digest-pinned image operation at
  most three attempts over bounded SSH and propagates every operator/controller
  failure immediately. Regression-first tests prove third-attempt recovery,
  three-attempt exhaustion, unchanged digest/architecture verification, and
  that the first operator failure cannot be masked by later hosts. The focused
  and complete lifecycle suites, both topology adapters, final contract, 29
  artifact tests, race-gate contract, runner portability, Bash syntax, both
  Terraform validations, task/frozen byte equality, and exact frozen n7 p6
  same-AZ `--validate-only` pass without AWS access. The task and frozen helper
  SHA-256 is
  `ac64399ec838e82ca70bfb183fa5e41026b758d9c1366e97ead3139fce8fb666`.
  Frozen source, image digests, corpus, schema, schedule, configuration, and
  protocol semantics remain unchanged. Authorized from-zero attempt
  `bloc-ec2-i15-sa-n7-latency-p6` then completed the primary n7 same-AZ
  latency phase in 3h10m06s. Each batch retained 1,000 measured attempts over
  all 10 balanced blocks, and all 3,000 attempts were successful, consistent,
  and within the 12-second completion boundary. Type-7 total-slot latency was
  p50/p95/p99 143.081/156.662/301.749 ms for batch 8,
  388.567/484.247/1,026.110 ms for batch 32, and
  1,730.534/2,064.372/3,232.609 ms for batch 128. The manifest binds the run
  to frozen source `cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`, the exact
  BLOC and mempool image digests above, encrypted corpus
  `5506222c7dfba596817276ea1d919e976bbfe6c1cfeb5cda9d66c4066c8be528`,
  seven `t3.small` operators in `us-east-1a`, seed `20260621`, 10 warmups,
  1,000 measured attempts per batch, 10 blocks, and resource sampling off.
  Final-phase and cleanup validators pass. Terraform destroyed all 18
  resources and the temporary key; its state is empty, the local PEM is
  absent, and direct authenticated EC2/IAM queries found no scoped residual
  resources. The n7 latency artifact is accepted primary evidence. Separate
  n4/n7 resource phases remained the next gated work. Authorized n4 resource
  attempt `bloc-ec2-i15-sa-n4-resource-p1` then passed provisioning, staging,
  and exact image verification but was rejected before measurement. Operator
  1's service-start SSH call timed out; the per-host startup loop did not
  propagate that failure, so later host success masked it. Node 0 consequently
  remained at HTTP 503 while retrying the absent libp2p peer. No resource
  sampler or evaluator measurement ran. Terraform destroyed all 15 resources
  and deleted the temporary key. A transient credential rejection invalidated
  the wrapper's first cleanup-verification event, but a fresh authenticated
  check passes with empty instances, volumes, VPC/network objects, key pairs,
  IAM role/profile objects, and Terraform state. The approved fail-closed
  correction now propagates every per-host service-start and sampler
  start/stop failure immediately. Its focused regression, complete lifecycle,
  contract, Terraform, runner-portability, 29 artifact, and full node/BTE/
  mempool race suites pass; task and frozen lifecycle helpers are byte-identical
  at SHA-256
  `0ae2371303f027bd226d273c337870d42a9b1490170ac78d780a50fa70026296`,
  and exact n4/n7 resource `--validate-only` passes. Authorized from-zero n4
  resource attempt `bloc-ec2-i15-sa-n4-resource-p2` then cleared every
  provisioning, staging, image, service, health, and sampler gate. It was
  rejected during block 2, batch 128 after the reconnectable supervisor
  reported the cell `LOST`. Recovered durable evidence proves the cell instead
  completed normally: `exit.status` is `0`, stdout contains all 100 successful
  attempts for slots 401--500, and stderr is empty. The status helper has a
  check-then-act race: `exit.status` can appear after its initial file test but
  before its dead-PID test, causing a false `LOST` without rechecking the now
  durable status. Measurement stopped fail-closed, sampler stop and recovery
  passed, Terraform destroyed all 15 resources and deleted the key, and fresh
  authenticated cleanup is fully empty. The approved supervision correction
  now rechecks `exit.status` after a failed PID liveness test before declaring
  `LOST`. Its deterministic regression failed against the old helper with the
  exact false-`LOST` result and passes after the four-line correction. The
  focused helper, complete lifecycle, contract, Terraform, runner-portability,
  29 artifact, race-gate-contract, and Bash syntax suites pass; task and frozen
  helpers are byte-identical at SHA-256
  `a0bfb2e28e04bed69c2a7394b3be16440f89c35051146efa1899d20869949cac`.
  Frozen protocol/source/image/corpus/configuration/schedule/schema remain
  unchanged. Authorized n4 resource p3 then completed all 3,000 evaluator
  attempts with 30/30 controller jobs exiting zero, but is rejected as resource
  evidence. Every recovered operator sampler log contains only the required-
  argument error because `final_sampler_start` omits the node's `--region`; no
  resource CSV exists. The lifecycle recorded sampler start/stop as successful
  because it checks only asynchronous SSH launch/touch completion, resource
  recovery suppresses missing-file failures, and `assert-final-phase` checks
  the sampler manifest flag without invoking resource coverage/cadence/counter/
  restart/OOM validation. The retained p3 manifest is reclassified `invalid`.
  Terraform destroyed all 15 resources and the key, and authenticated cleanup
  plus state are empty. A safe retry requires an explicit frozen-tooling
  invalidation covering per-node region and configuration labels, bounded
  sampler startup/minimum-row/shutdown gates, mandatory resource recovery, and
  final resource evidence validation/summary generation. That approved tooling
  correction is now implemented and overlaid without changing frozen protocol,
  source, images, corpus, configuration, evaluator schema, or schedule. Each
  block/batch cell has a region-bound sampler segment; startup requires a live PID, exact
  header, and four rows; shutdown is bounded and attempts every node; recovery
  requires every operator directory; acceptance requires the exact 30-cell
  coverage per node and regenerates segment and per-batch summaries while
  checking cadence, counters, restart, and OOM state. The focused regressions,
  33 artifact tests, lifecycle/contract/remote-job/race-gate/Terraform/runner
  suites, both direct Terraform validations, task/frozen helper equality, and
  exact n4 p4/n7 p1 resource `--validate-only` contracts pass. Authorized n4
  resource p4 then passed provisioning, immutable staging/images, service
  startup, and health, but failed closed before measurement at the first
  block-1/batch-8 sampler gate. Three operators retained 7--9 samples at about
  2.0-second intervals, which the 250 ms cadence contract correctly rejects;
  node 2 exited after two samples, below the four-row minimum, with an empty
  sampler log. The sampler's nominal 250 ms loop executes bounded
  `docker stats --no-stream` network collection on every sample, and its
  `set -e` path exits on a transient sample failure without identifying the
  failed sub-read. P4 is invalid and contains no evaluator observation.
  Terraform destroyed all 15 resources and the key; the cleanup artifact,
  fresh instance/VPC queries, absent IAM role, empty state, and missing local
  key confirm complete cleanup. N7 resource collection has not launched. A
  further retry requires an explicit decision either to replace per-sample
  Docker network reads with a non-blocking container-network counter source and
  add failure diagnostics, preserving 250 ms evidence, or to relax the accepted
  cadence contract. The user has deferred that decision and all further
  resource collection; issue #15 remains open for the paused resource scope,
  while its accepted n4/n7 same-AZ latency evidence is the matched control for
  issue #16. Issue #16's authorized n4 three-region latency run
  `bloc-ec2-i16-tr-n4-latency-p1` completed and is accepted without a live
  rerun: all 3,000 measured attempts were successful, consistent, and within
  12 seconds across 10 balanced blocks. Type-7 p50/p95/p99 was
  299.452/323.761/539.382 ms for batch 8,
  517.925/627.276/1,039.952 ms for batch 32, and
  2,016.202/2,238.784/3,131.810 ms for batch 128. Its original post-destroy
  cleanup event failed because the three-region Bash adapter appended an extra
  closing brace while passing valid region JSON to `jq`; measurement,
  recovery, and destroy had already passed. A regression-first serializer fix
  now passes the full lifecycle and runner-portability suites and is
  byte-identical in the task and frozen worktrees. Fresh authenticated cleanup
  queries are empty for all regional EC2/network/key categories, IAM
  role/profile categories, and Terraform state; final cleanup and phase
  validators pass, and replay events preserve the original failure and later
  acceptance. Issue #16's authorized n7 three-region latency run
  `bloc-ec2-i16-tr-n7-latency-p1` is also accepted: all 3,000 measured attempts
  were successful, consistent, and within 12 seconds across 10 balanced blocks,
  and all 30 durable controller jobs exited zero. Type-7 p50/p95/p99 was
  366.012/457.844/654.747 ms for batch 8,
  745.101/876.041/1,384.713 ms for batch 32, and
  2,183.349/2,954.622/3,800.734 ms for batch 128. The complete manifest binds
  the same frozen source and immutable images, the n7 BMax-128 corpus, seed,
  deadline, and sampler-off latency contract. Measurement, recovery, destroy,
  and cleanup lifecycle events all passed. The final phase and cleanup
  validators pass; all regional EC2/network/key categories, IAM role/profile
  categories, and Terraform state are empty both in the retained cleanup
  artifact and in independent authenticated API queries. Issue #16's amended
  latency-only scope is complete and the issue is closed as completed. Resource
  collection remains paused under issue #15, and extension and economic
  analysis remain deferred.
- **Evidence completeness:** the final evidence contract requires p99-capable
  same-region and three-region VM performance campaigns, complete per-operator
  VM resource measurements, RQ3 fault campaigns, and operator cost synthesis.
  The accepted M3 campaign remains valid historical p50/p95 evidence but is not
  the final release-candidate campaign. Local issue #8 output is
  validation-only preflight evidence, not local performance or resource
  evidence.

## Bounded Prototype Limitations

- BBA uses a deterministic rather than cryptographic common coin; RQ3 liveness
  claims will be restricted to the exercised schedules and fault model.
- The CRS retains inherited insecure diagonal elements and a trusted generator
  creates all shares; secure setup and DKG are future work.
- The accepted issue #39 evidence predates share proofs. Since
  pull request 48, one corrupt operator can no longer stall decryption or take
  more than its equal list quota of a batch, and every list entry is a signed
  placeholder that carries a penalty. The penalty contract and the
  account-balance check do not exist, so garbage from empty accounts is still free.
  On branch `codex/minimum-penalty`, each penalty is at least a shared minimum
  (0.001 ETH by default, decision 0044, issue #49). One fixed amount does not deter
  attacks on the most valuable blocks. There is no slot deadline.
- The current prototype assigns BTE puncture indexes from local/corpus
  position. This coordinated model is retained for the thesis metrics;
  paper-aligned independent index sampling and collision-distribution evidence
  are deferred to issue #22.
- Builder API integration, DVT/SSV signing, execution payload construction, and
  block publication are future integration work and outside the measured path.

## Immediate Next Actions

1. Review and integrate the minimum penalty (issue #49), which changes the
   mock placeholders, then decide whether to run the other 11 cells of the matrix.
   [Pull request 48](https://github.com/VascoMS/bloc/pull/48) brought the
   review fixes, share proofs, list quotas, and signed placeholders (decisions
   0039 to 0042, issue #47) into `main`. It changes runtime
   behavior after frozen source `b718bed`, so the accepted 12-cell gate remains the baseline before this change. One n10/B512 three-region arm of
   source `eb7be30` passed 30/30 on 2026-12-28 with total-slot p50 `2001.85 ms`
   (October: `2301.66 ms`). The same arm from source `8332a03`, with list quotas and
   signed placeholders, passed 30/30 on 2026-12-29 with p50 `2101.92 ms`. The other
   11 cells have not run on either source. Encrypted corpora must be regenerated as
   `bloc-encrypted-corpus-v2`. A new
   campaign still needs its own full 30-attempt gate, plus campaign-contract support for
   `max_share_workers`. Cluster configs must be regenerated to include
   verification keys.
2. Hold issue #39's six 1,000-observation phases until the user resumes them.
   The 12 n4/n7/n10 × B8/32/128/512 30-attempt gates have passed. When
   resumed, use `c8i.2xlarge` 8/8 from frozen source `b718bed`, unique new
   arm IDs, and separate B8/32/128 `latency` and B512 `extension-full` phases
   for each committee. Recheck quota, offering, occupancy, image, bundle, and
   the $60 gross campaign stop ceiling before each deployment, and prove
   authenticated cleanup before the next. Use issue #38's result methodology;
   keep gate, historical, and both stopped invalid diagnostics distinct.
3. Preserve issue #35's complete local bounded-decode campaign and issues #36
   and #37's separately retained n4/n7 AWS pilot arms, worker provenance,
   checksum manifests, and verified cleanup. Keep issue #36's p1/p2/p3 attempts
   as invalid diagnostics. Keep matched n4/n7 C8i comparisons separate from
   lower-batch historical rows; issue #39 owns the now-authorized n10 and
   subsequent full-matrix scope. Post issue #36's validation outcome only after the
   rejected GitHub publication receives explicit approval.
4. Preserve `bloc-ec2-i30-tr-n4-b512-p2` as the complete serial-combine
   n4/batch-512 negative performance boundary. Issue #33 owns the accepted
   bounded parallel-combine evidence; do not reinterpret the old artifact as
   evidence for that architecture.
5. Keep issue #33 source `7d462dc58e6c6a2f763deeded120cd9891fecd63`,
   its recorded image digests, and its three BMax-512 worker-two bundles bound
   to that historical campaign. Issue #39 requires a newly frozen source,
   image pair, and matched-worker bundles; do not reuse the pre-fix image or
   relabel older artifacts as issue #39 evidence.
6. Keep source-`95a3d039` BMax-128 and source-`e632b04` BMax-512 preliminary
   rows labeled separately; never pool them into one latency distribution and
   do not publish p99 from any 30- or 100-observation cell.
7. Retain the accepted `n=10,b=8/32/128` cells as eligible for later full
   continuations, but keep the new worker-two B=512 rows separate. The n10/B=512
   cell is a negative performance boundary and does not qualify for a
   continuation.
8. Keep issues #36/#37's separate n4/n7 AWS rows, issue #33's phase breakdown,
   issue #34's local combine-worker curve, and issue #35's local decode campaign
   distinct. Neither old pilot supports p99; issue #39's full cells need their
   own qualifying 1,000-observation evidence.
9. Leave issue #15 open and paused for resource collection. Do not admit its
   resource-phase rows, rejected attempts, or any older source/image results
   into issue #30's p99 distributions.
10. Keep selective/hash-only ECHO, GossipSub, alternate RBC, and other protocol
   changes outside this campaign so the architectural comparison remains
   attributable.
11. Track granular work in the [BLOC Thesis Prototype GitHub
   Project](https://github.com/users/VascoMS/projects/1) while keeping this file
   limited to milestone state, major blockers, accepted evidence, and next
   actions.

## Last Known Good Baseline

- Date: `2026-09-14`
- Source: `95a3d039ca3c3a6079baa33ce78a5de4fc31e72d`
- BLOC image:
  `632783683536.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:c8583b8f9e10c78e74b1c1556fb63f576b84993d600073811a090d1fb91858b1`
- Mempool image:
  `632783683536.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:3424f27384c8ffa594ac9a56cd1ee8c89b84605af5eeaea5bcbe5885cf757c66`
- Replacement-candidate validation and freeze:
  `results/release-candidate/95a3d039ca3c3a6079baa33ce78a5de4fc31e72d/issue-30-predeployment/`
- Accepted issue #30 readiness evidence:
  `results/ec2/bloc-ec2-i30-tr-n4-ready-p1/`
- Accepted issue #30 n10/batch-8 pilot evidence:
  `results/ec2/bloc-ec2-i30-tr-n10-b8-p1/`
- Accepted issue #30 n10/batch-32 pilot evidence:
  `results/ec2/bloc-ec2-i30-tr-n10-b32-p1/`
- Accepted issue #30 n10/batch-128 pilot evidence:
  `results/ec2/bloc-ec2-i30-tr-n10-b128-p1/`
- Rejected issue #30 n4/batch-512 negative evidence:
  `results/ec2/bloc-ec2-i30-tr-n4-b512-p1/`
- Historical M4 local safety evidence:
  `results/local/acs-common-subset-safety/rc-2bc8efc/`
- Historical M4 accepted distributed-campaign preflight:
  `results/local/distributed-preflight-2bc8efc/`
- Linux RBC/ACS/BBA race evidence:
  `results/release-candidate/2bc8efc9269798a7f7ab58021f8b9bda1012ae5d/validation/logs/hbbft-linux-amd64-race.log`
- Issue #23 local image freeze:
  `results/local/acs-common-subset-safety/issue-23-local-gate-87ae409/local-image-manifest.json`
- Accepted distributed evidence:
  `results/ec2/m3-three-region-synthetic-accepted-20260718-1/`
- Canonical validation commands and evidence semantics:
  [VALIDATION.md](VALIDATION.md)
- Reproduction and deployment procedures: [WORKFLOWS.md](WORKFLOWS.md) and the
  module-local deployment runbooks.

## Planned And Deferred Work

- Active: `M5. Performance, Scaling, And Resource Evidence`
- Planned after M5: `M6. Fault And Adversarial Robustness Evidence`
- Planned after M6: `M7. Cost Analysis And Thesis Evidence Synthesis`
- Deferred: Builder API boundary, SSV/DVT signing integration, secure CRS/DKG,
  cryptographic common coin, and PBS prefix enforcement.

See [ROADMAP.md](ROADMAP.md) for milestone objectives and done criteria.
