# Validation

## Evidence Policy

Module tests are the default preflight. Local `eval-local` and `eval-suite` runs
provide correctness, configuration, and artifact-contract preflight under
controlled conditions. Docker Compose validates local deployment mechanics but
is not an independent-machine performance substrate.

VM/EC2-per-sidecar campaigns provide the distributed evidence shape: one machine
per operator and a separate controller running `eval-remote`, artifact
collection, and Prometheus/Grafana. The accepted M3 three-region campaign is the
current distributed baseline. Its scope is honest-path p50/p95 latency and
resource/network observation, not Byzantine safety, production confidentiality,
or a causal topology comparison.

Charts are a reporting step after valid evidence exists. They are not a reason
to run an experiment or a substitute for raw accepted artifacts.

## Result Preservation And Catalog Semantics

The storage procedure and path classes are in [WORKFLOWS.md](WORKFLOWS.md).
An artifact's directory name, catalog row, or runner `status=complete` does not
make it accepted evidence. Acceptance still requires the task's source and
input provenance, every planned/terminal attempt, schema and outcome checks,
phase/resource gates where applicable, and independently verified cleanup for
cloud runs. Record accepted, rejected, and diagnostic conclusions in the issue
and the matching section below; do not infer them from a directory name.

For a frozen retained root, verify the relative-path checksum manifest from
that root (`shasum -a 256 -c checksums.sha256` on macOS), record the manifest's
own SHA-256, and keep derived charts outside the raw root. A cataloged
checksum-manifest hash only identifies the manifest bytes; it does not prove
that every referenced file still matches. Copied roots require independent
verification at both locations before either can replace a cited path.
Exclude private bundles and operator keys from public reports and shared
archives. Preserve invalid and failed attempts as diagnostic evidence without
counting them in successful latency distributions.

Local `eval-suite` output is validation-only. It may establish execution,
outcome retention, consistency, provenance, schema completeness, timing
additivity, and chart-loader compatibility, but it must not support local
quantile, maximum, throughput, scaling, topology, resource, or local-versus-VM
claims. Final RQ1/RQ2 performance evidence is VM-only.

Resource evidence is collected only in dedicated `resource-measured` phases,
never while primary latency/p99 observations run. Each balanced block/batch cell
has a separately started and stopped node-local segment labeled by node region,
`n`, batch, and block. Acceptance requires the exact node/block/batch segment
set, the canonical CSV header, at least four 250 ms samples per segment,
contiguous sample indexes, matching inventory metadata, monotonic CPU/network
counters, no restart/OOM signal, and generated per-segment plus
per-batch/node/cluster summaries. Cluster memory fields are sums of per-node
maxima/peaks, not temporally synchronized readings. Container network bytes must
not be presented as protocol message bytes. Accepted historical M3 `resource-samples.csv`
artifacts retain their original running/restart/OOM stability gate but are coarse
evidence and must not yield a host-resource summary.

## Superseded Evaluation Release Candidate

The following M4 candidate is historical and must not be used for new M5/M6
evidence:

- source: `2bc8efc9269798a7f7ab58021f8b9bda1012ae5d`;
- image: `bloc-node@sha256:ee99ceb095e241fb75af930e5b2c0674ba2fa32f63abba754882aa5611f7b754`;
- image platform/user/entrypoint: `linux/amd64`, `10001:10001`,
  `["bloc-node"]`;
- validation root:
  `results/release-candidate/2bc8efc9269798a7f7ab58021f8b9bda1012ae5d/validation/`;
- ACS safety root: `results/local/acs-common-subset-safety/rc-2bc8efc/`;
- evaluator artifact schema: `bloc-eval-suite/v3`.

Issue #30's three-region-only replacement VM primary honest-path configuration
is `n=4,t=3` and `n=7,t=5`, batches `8/32/128`, persistent evaluator
execution, trace-off
`persistent-lanes`, broadcast ECHO, 10 warmups, 1,000 measured attempts per
scenario, 10 balanced repetition blocks, seed `20260621`, and a 12-second
completed-within-deadline boundary. Failed, inconsistent, and timed-out
attempts remain in the artifact but never enter latency quantiles. The guarded
VM extension covers `n=10,t=7` at batches `8/32/128` and batch 512 at
`n=4/7/10`. Each unique extension cell starts with 5 warmups, 30 observations,
and 3 blocks, then may continue to 10 warmups and 1,000 observations/10 blocks
or a documented 100-observation/10-block boundary. P99 is withheld below 1,000
successful observations. Batches through 128 require exact BMax-128 bundles;
batch 512 requires exact BMax-512 bundles.

Issue #30 readiness phase `bloc-ec2-i30-tr-n4-ready-p1` is accepted from source
`95a3d039ca3c3a6079baa33ce78a5de4fc31e72d` and the frozen BLOC/mempool image
pair. For batches `8/32/128`, all `3/3` measured observations were successful,
consistent, and within the 12-second deadline. Total-slot p50 was
`295.801/676.718/1972.466 ms`, while ACS p50 was
`232.458/353.482/519.595 ms`. These nine readiness observations demonstrate
deployment viability only and are not p99-eligible. The phase and independent
cleanup validators pass; Terraform destroyed all 39 resources, fresh
authenticated regional/IAM queries are empty, and the state file contains zero
resources. The provider-cache-free retained artifact has 115 checksummed files
under `results/ec2/bloc-ec2-i30-tr-n4-ready-p1/`.

Issue #30 extension pilot `bloc-ec2-i30-tr-n10-b8-p1` is accepted from the
same frozen source and image pair with the exact n10 BMax-128 bundle. All
`30/30` measured observations were successful, cross-node consistent, and
within the 12-second deadline across three balanced blocks. Aggregate
total-slot p50 was `380.934 ms` and ACS p50 was `290.982 ms`; these preliminary
observations qualify the cell for a later full continuation but remain
p99-ineligible. All 11 lifecycle events, three controller jobs, the independent
phase/cleanup validators, a fresh authenticated regional/IAM absence audit,
and the zero-resource Terraform state pass. Terraform destroyed all 45
resources. The provider-cache-free retained root is
`results/ec2/bloc-ec2-i30-tr-n10-b8-p1/`, whose 446-entry checksum manifest has
SHA-256 `b94da25b0f50335a10d47719549aa445360bd0745242c14c6d93dffaa11ff75a`.

Issue #30 extension pilot `bloc-ec2-i30-tr-n10-b32-p1` is accepted under the
same frozen contract. All `30/30` measured observations were successful,
cross-node consistent, and within the deadline across three blocks. Aggregate
total-slot p50 was `751.841 ms` and ACS p50 was `412.075 ms`, so the cell
qualifies for a later full continuation but remains p99-ineligible. All
lifecycle events and controller jobs passed, Terraform destroyed all 45
resources, both independent validators and the fresh authenticated absence
audit passed, and state is empty. The provider-cache-free retained root is
`results/ec2/bloc-ec2-i30-tr-n10-b32-p1/`; its 446-entry checksum manifest has
SHA-256 `e8259ecc13a8bccb3afe47857b64de43b111c0154547b0eb9ea2bfdb97ea274f`.

Issue #30 extension pilot `bloc-ec2-i30-tr-n10-b128-p1` is accepted under the
same frozen source, image, and n10 BMax-128 bundle contract. All `30/30`
measured observations were successful, cross-node consistent, and within the
deadline across three blocks. Aggregate total-slot p50 was `2283.689 ms` and
ACS p50 was `640.273 ms`, so the cell qualifies for a later full continuation
but remains p99-ineligible. All 11 lifecycle events and three controller jobs
passed, Terraform destroyed all 45 resources, both independent validators and
the fresh authenticated absence audit passed, and state is empty. The
provider-cache-free retained root is
`results/ec2/bloc-ec2-i30-tr-n10-b128-p1/`; its 446-entry checksum manifest has
SHA-256 `97d5c30fd8e3b1b1fdf0a6f820a399fd35f49d320d4bb4962857b164751fda5b`.

Issue #30 extension pilot `bloc-ec2-i30-tr-n4-b512-p1` is retained as complete
but rejected negative evidence. All 5 warmups and all `30/30` measured attempts
terminated consistently at node 0 with `reason=proposal`; zero attempts were
successful, consistent, or deadline-met, so the artifact supports no latency
quantile or continuation. The failure is a deployment-contract defect rather
than a measured WAN timeout: the frozen EC2 operator Compose command fixes
mempool-il at `-max-items 128`, while the batch-512 evaluator requests and
requires exactly 512 candidates. The same defect applies at n7 and n10, so
those two live pilots must remain held until the cap is parameterized and the
corrected provenance contract is refrozen or otherwise explicitly resolved.
Artifact completeness still passes: all 11 lifecycle events and three
controller jobs exited cleanly, Terraform destroyed all 39 resources, the
phase and cleanup validators plus a fresh authenticated absence audit passed,
and state is empty. The provider-cache-free retained root is
`results/ec2/bloc-ec2-i30-tr-n4-b512-p1/`; its 125-entry checksum manifest has
SHA-256 `f0f9f760293bdca51e14d046be62f87325f1cd1d63475a695252cda5f9acbdc0`.

The selected preliminary-campaign recovery is a narrow deployment-only source
transition. The accepted n10 batch-8/32/128 pilots remain preliminary evidence
from source `95a3d039ca3c3a6079baa33ce78a5de4fc31e72d`; they are not rerun. The rejected
n4/batch-512 artifact remains negative deployment evidence and contributes no
latency statistic. New n4/n7/n10 batch-512 pilots use one corrected deployment
source with the same immutable runtime images and cryptographic corpora. Rows
from the two sources must remain labeled and must not be pooled as one final
distribution. Any later thesis-qualifying full campaign must run every included
configuration from one frozen source. In the corrected deployment contract,
operator Compose has no fixed mempool default: the lifecycle supplies the
validated bundle BMax, and readiness requests and requires that exact corpus
count before measurement.

Corrected extension pilot `bloc-ec2-i30-tr-n4-b512-p2` is accepted as complete
negative performance evidence from deployment source
`e632b04c07df89391c9b427ed32bf78bfdc6e2ac`, the unchanged immutable runtime
image pair, and the fresh n4/t3 BMax-512 bundle. Exact-512 readiness passed and
all 30 attempts were retained. `23/30` were successful, cross-node consistent,
and deadline-met; seven timed out waiting for the Ireland operator result, with
block completion of `4/10`, `10/10`, and `9/10`. Successful-run Type-7
total-slot p50/p95 were `10132.754/11417.152 ms`, maximum was `11436.964 ms`,
and ACS p50/p95 were `748.217/858.263 ms`; p99 is ineligible. This crosses the
issue #30 stop rule of at least three deadline misses, so it does not qualify
for a continuation. All 11 lifecycle events, three controller jobs, both
independent validators, the 39-resource destroy, fresh authenticated absence
audit, and empty Terraform state pass. The provider-cache-free retained root is
`results/ec2/bloc-ec2-i30-tr-n4-b512-p2/`; all 230 checksum entries verify and
the checksum-manifest SHA-256 is
`21693b1134afd583a2e5b6f4494c57abfbbad937751639af3c7e7a92e30f2b8f`.
The ordered campaign contract required accepted n4 evidence before n7/b512 and
accepted n7 evidence before n10/b512; neither larger batch-512 pilot was run.

Issue #33 preserves that serial n4 artifact as negative performance evidence
and evaluates a new bounded-parallel-combine architecture without relabeling or
pooling the old rows. The development candidate keeps trace-off
`persistent-lanes`, broadcast ECHO, and disabled selective/hash-only ECHO, and
sets `max_combine_workers=2` only in newly frozen BMax-512 bundles. Sub-batches
may execute concurrently, but threshold-subset enumeration within each
sub-batch remains serial; lowest-failure semantics must match the one-worker
path. Committed attempts also had to match it at the time; decision 0039 later
changed how failed multi-worker calls are charged.

The accepted local pre-publication evidence is validation-only:

- the isolated B=512 benchmark retained ten samples each for workers one, two,
  and the `GOMAXPROCS=2` cap; local means were `4.044/2.148/2.147 s`, a 46.9%
  two-worker wall-clock reduction, with fixture construction excluded; and
- one n4/t3, n7/t5, and n10/t7 `eval-local` B=512 smoke each completed
  successfully and consistently with batch size 512 and configured/effective
  worker counts two on every node.

Issue #34 adds separate local-only combine-worker scaling evidence at
`GOMAXPROCS=8`: the isolated B=512 benchmark retained 30 samples for every
one of the n4/t3, n7/t5, and n10/t7 committees crossed with workers one, two,
four, and eight. Every one of the 360 observations reported its configured and
effective worker counts, 46 sub-batches, one committed attempt per sub-batch,
and consensus-order byte-identical plaintexts. Type-7 p50 speedups range from
`1.967x` to `1.991x` with two workers, `3.352x` to `3.548x` with four, and
`6.481x` to `6.875x` with eight; the detailed method, allocation medians, p95s,
and source/host metadata are in
[`bte/btd-impl-main/TESTING.md`](../bte/btd-impl-main/TESTING.md). This is
implementation-comparison evidence only. It neither changes the historical
`GOMAXPROCS=2` means nor supports an AWS, deployment, or thesis-latency claim.

Issue #35 separately retains immutable local B=512 bounded-decode evidence at
`results/local/parallel-decode/b512-workers-1-2-4-8-20260927/`, bound to clean
source `b8d37043fd961f02771032da03457cfe823a5dcf`. The exact
`BenchmarkDecodeBatchBoundedB512` matrix contains 360 observations (30 for
each n4/t3, n7/t5, and n10/t7 × workers 1/2/4/8 leaf). Worker two improved
decode p50 at all committees, and its median bytes/op and allocations/op stayed
within the per-committee 10% gate. The persistent-lanes control (decode worker
one) and candidate (two) smokes each retained three successful, consistent,
deadline-met BMax-512 measurements per committee with two combine workers;
candidate total-slot p50 met the ≤5% regression gate in every committee. The
90-second harness startup timeout leaves the 12-second slot deadline unchanged.
`decision.json` therefore names worker two a local deployment candidate with no
failed gates. Its contract freezes source/platform/matrix/seed/modes and the
90-second harness/12-second deadline; accepted inputs hash the full raw set and
accepted stages require exit-zero receipts. The pre-hardening `20260925` run
and nonzero sandbox EPERM control attempt are excluded diagnostics. This result has no AWS allocation or authorization, is not p99
eligible, and is not AWS/deployment/thesis-latency evidence. Rebuild only its
reports with `bash bloc-node/scripts/run-parallel-decode-campaign.sh --campaign-id
b512-workers-1-2-4-8-20260927 --resume --report-only` from the frozen source.

These timings do not support an AWS latency claim. The pre-publication gate
passes the complete normal suites, complete BTE race suite, repeated focused
parallel-combine race tests, campaign contracts, Terraform validation, branch
hygiene, and inline whole-branch review. The complete `bloc-node` race command
remained CPU-runnable in quadratic CRS validation when bounded attempts timed
out at 45 and 90 minutes; after the focused changed-path race passed 20
repetitions, the user explicitly waived that repository-wide race command. It
must be reported as waived, not passed.

### Issue #39 C8i parallelization matrix

Issue #39 extends the existing trace-off `persistent-lanes`, broadcast-ECHO,
12-second three-region campaign contract to `c8i.xlarge` operators at matched
`2/2` or `4/4` combine/decode workers and `c8i.2xlarge` operators at matched
`4/4` or `8/8`. The controller stays `t3.small`. The runner, materializer,
Terraform input, and final-artifact validator must agree on the exact instance
type, n/t, BMax, batch schedule, configured workers, and measured effective
workers. For B=8, eight configured combine workers can correctly yield six
effective workers because Opt-2 creates at least six sub-batches; successful
rows require the recorded count to stay within the sub-batch and vCPU bounds.

The sizing pilot uses three distinct n10/t7 B=512 deployments: xlarge `4/4`,
2xlarge `4/4`, then 2xlarge `8/8`. Each has five warmups and 30 retained
measured attempts in three blocks. The two `4/4` arms isolate instance size;
the two 2xlarge arms isolate worker count. Preserve failures and deadline
misses, compare non-additive phase and total-slot fields, and verify full
destroy and authenticated absence before starting the next arm. These pilot
arms can support p50/p95 descriptions but no p99 claim. Freeze one clean source
and image pair before the pilot and retain it for the final matrix; select the
instance size and worker setting only after the pilot. Use the `latency`
phase for each committee's B8/32/128 group and `extension-full` for B512;
both have 10 warmups and 1,000 measured attempts per cell in 10 balanced
blocks. The `extension-pilot` phase remains available for a single lower-batch
feasibility cell. Report p99 only for a qualifying 1,000-observation cell.
Never pool earlier T3, issue #36, or issue #37 rows into the final matrix.

The 2026-10-03 read-only quota preflight found 16 Standard On-Demand vCPUs in
each selected region. n10 on xlarge needs 18/12/12 vCPUs and n10 on 2xlarge
needs 34/24/24, including the controller in US East. The request for
40/32/32 first failed for missing `servicequotas:RequestServiceQuotaIncrease`,
then for missing Service Quotas service-linked-role creation. The active
`bloc` user could not add its own IAM permissions. The repository deployer
policy scopes both actions to the EC2 quota and Service Quotas role, and an
AWS administrator applied them live. AWS then accepted 40/32/32 vCPU
increase requests in US East, Ireland, and Frankfurt on 2026-10-03. Each
returned `PENDING`. On 2026-10-06 the applied quotas reached 40/32/32.
The fixed zones offered both C8i sizes and the T3 controller, both exact ECR
image digests were present, and there were no active instances or capacity
reservations. Current compute rates imply approximately $2.01542/hour for
the xlarge fleet and $4.01004/hour for a 2xlarge fleet, excluding storage,
IPv4, and transfer; retain the $45 gross three-arm stop ceiling and recheck
each arm before allocation. The clean frozen
execution source is
`b718bedf836d1c38e391c9dd870ba9eb8f4f1880`. The pulled-back linux/amd64
image digests are BLOC
`sha256:6b106d900949229d62ba2d2b2879bb013c87d298723c06f9775b030f3cb49f46`
and mempool
`sha256:d4ff3369545e71d8f81bfe6260e32afac81d8a4118ca419d79e7870994497866`.
The ignored private `results/private/m5-three-region-bte-20261003t123838z/n10-bmax512/`
bundles were independently verified for `w4` and `w8`; their manifest SHA-256
values are respectively
`fc7af6e0dd21b38d2cce3bee69382914b6f73e92eb0f00b5f69673ae4b5d0ff9`
and `74ac7707701ae554e8c55761259a0189c567782dde10d125cb4c195e5291be93`.
All three `extension-pilot` arm commands passed side-effect-free
`--validate-only` checks against those inputs. Recheck quotas, fixed-zone
offerings, active occupancy, exact image availability, cost ceiling, and
source/bundle provenance immediately before any live phase. The code-only
preflight and old C8i arms are not new latency evidence.

On 2026-10-06 all three issue #39 sizing arms completed from the frozen
source/images after separate live quota, fixed-zone offering, occupancy,
reservation, image, bundle, IP, and cost checks. Each retained 30/30 measured
successful, consistent, deadline-met attempts across three blocks with the
configured effective workers. Total-slot p50/p95 values were `3296.57/3366.73`
ms for xlarge 4/4, `2565.45/2655.30` ms for 2xlarge 4/4, and
`2300.47/2350.91` ms for 2xlarge 8/8. Mean combine times were
`1736.07/1117.89/881.97` ms; mean ciphertext-decode times were
`248.64/168.42/124.24` ms in that order. Phase fields are non-additive.
The final-phase and cleanup validators passed for all three; Terraform
destroyed 45 resources per arm. Independent authenticated regional/IAM
absence audits and empty Terraform state passed before proceeding. The
retained checksum manifests verified 447, 448, and 448 files; their manifest
SHA-256 values are `af8a71949d96dd373f2409938f7dbb0b5859ca067579669e639f45c03e18cfe6`,
`92b18646763538f34cd67378cb7cea3a4147b106d65cc1c095472620569ff35a`,
and `00e6235bf6c67cbaa7e005bfb550e00225f1d2c249821a94c032363f7f909cb8`.
The ignored analysis report at `results/analysis/i39-c8i-matrix-20261006/PILOT.md`
lists immutable raw roots and full provenance. Accept these 90 pilot observations
as descriptive sizing evidence, select 2xlarge 8/8 for the final matrix, and
make no p99 or completed-matrix claim from them.

The user then required a 30-measured-attempt gate at every one of the 12
n4/n7/n10 × B8/32/128/512 cells before any 1,000-observation phase. Use a
unique `extension-pilot --batch-size <B>` attempt for each cell with the
selected 2xlarge 8/8 setting, five warmups, three balanced blocks, the same
seed and 12-second deadline. Use each committee's verified BMax128 bundle for
B8/32/128 and BMax512 bundle for B512. Accept a cell only after all 30
measured attempts succeed consistently within the deadline with valid
configured/effective workers and phase evidence, checksum verification, full
destroy, and authenticated regional/IAM/empty-state cleanup. For B8, six
effective combine workers can be valid under the Opt-2 sub-batch bound.
Classify failures explicitly and resolve them before any 1,000-observation
phase; the gate itself supports descriptive p50/p95 only. All 12 exact gate
commands passed side-effect-free `--validate-only` on 2026-10-06.

On 2026-10-06–07, all 12 distinct gate deployments completed sequentially
from source `b718bed` and the frozen images. All 360 measured attempts were
successful, consistent, deadline-met, and retained across three blocks per
cell. B8 recorded six effective combine workers and eight decode workers;
the other 9 cells recorded eight of each. Every cell passed final-phase and
cleanup validators, retained checksum verification, independent authenticated
regional/IAM absence, and empty Terraform state before the next deployment.
Total-slot p50 for B8/32/128/512 was `247.31/291.63/683.25/2155.06 ms`
at n4, `299.60/480.86/838.76/2201.83 ms` at n7, and
`362.15/483.55/858.03/2301.66 ms` at n10. The ignored analysis report
`results/analysis/i39-c8i-matrix-20261006/GATE.md` records all raw roots,
checksum-manifest hashes, descriptive p95, and non-additive mean phase fields.
Accept these as feasibility and descriptive latency evidence only. The gate
for starting the six separate 1,000-observation phases is now satisfied;
no p99 or completed full-matrix claim follows from the 30-run cells.

The n4 B8/32/128 1,000-observation attempt
`bloc-ec2-i39-tr-n4-b8to128-2xl-w8-f2` was stopped at the user's request
while measurement was running. It has no retained measurement files and is
an invalid diagnostic, not an accepted full-phase cell. Manual Terraform
destroy removed 39 resources, all three temporary key pairs were deleted,
the final cleanup validator passed, and an independent authenticated
regional/IAM audit and Terraform state check found zero resources. Its 22
retained files passed checksum verification; checksum-manifest SHA-256 is
`73029b7cad720bdafc16906e5a39f309fddea3126702cf30a4af62f0315f791d`.
The 1,000-observation continuation is deferred until the user resumes it.

The initially launched n4 B8/32/128 `latency` phase
`bloc-ec2-i39-tr-n4-b8to128-2xl-w8-f1` was stopped before measurement when
this ordering was clarified. It is an invalid diagnostic with zero measured
observations, not a gate or full-matrix cell. Manual Terraform destroy removed
39 resources and all three temporary key pairs were deleted. The campaign
cleanup validator, a separate authenticated regional/IAM absence audit, and
empty Terraform state passed. All 20 retained diagnostic files verified;
checksum-manifest SHA-256 is
`c5377d80aa48492a6f40fead9dbf2d82d85347522ed595a1aa1a9ba01b9ef6b1`.
Its immutable raw root is in the frozen-source worktree's `results/ec2/`.

On 2026-12-28 one three-region n10/B512 `extension-pilot` arm ran from source
`eb7be30` (decisions 0039 and 0040), with the same 2xlarge 8/8 setting, seed,
12-second deadline, CRS, secrets, and encrypted corpus as the October gate. New
images were BLOC
`sha256:094d4229ce5a18f4e26e6e481099b4691a923cbc9c6172ad10b852fce9f0cb9c` and
mempool `sha256:a0c424ac0275839132d1091317cf52e836615a36978c4c53b0a278c5e43dbd2a`.
All 30 measured attempts were successful, consistent, and deadline-met, with one
combine per slot and no rejected shares, lists, or ciphertexts. Total-slot
p50/p95 was `2001.85/2111.13 ms`, against `2301.66/2346.67 ms` for October's gate
arm. Mean stage times moved as expected from checking capsule proofs once:
merge + plan `178.25` to `237.99 ms`, threshold wait `344.61` to `74.58 ms`, and
combine `879.74` to `822.48 ms`; ACS was `786.66` and `775.94 ms`. Phase and
cleanup validators passed, Terraform destroyed 45 resources, and an independent
authenticated audit found nothing left. The raw root is
`results/ec2/bloc-ec2-shareproof-tr-n10-b512-2xl-w8-g1/` (449 files, checksum
manifest SHA-256
`714fa522ad7459e97726fd8ed14309c20d0d55efb8ec6bfd06f21c3d064d5584`); the ignored
comparison is in `results/analysis/share-proofs-aws-20261228/`. This is
descriptive evidence for one cell with honest operators. The two arms ran on
different days, the net change does not isolate the cost of share proofs, and the
rows must not be pooled or used for p99.

On 2026-12-29 the same arm shape ran from source
`8332a038cbb2dba030f16f8540558521982afa40`, which adds list quotas and signed
placeholders (decisions 0041 and 0042). CRS, secrets, and plaintext corpus were
unchanged; the corpus was encrypted again as `bloc-encrypted-corpus-v2`. Images were
BLOC `sha256:3b134369d300b41ed6557cb60707ae5ac054e3ef3d715ac612515d9bdfe8735c` and
mempool `sha256:47a6aa9ba81b262db108abf0d27fe8a607046042d2a2ba5b58b199d856585aa2`.
All 30 measured attempts were successful, consistent, and deadline-met, with 512
selected transactions, no kept placeholders, and the same transaction set as the
2026-12-28 arm in a first-slot check. Total-slot p50/p95 was `2101.92/2186.24 ms`,
against `2001.85/2111.13 ms`. Mean proposal preparation rose from `31.69` to
`64.43 ms` (placeholder signing in the mock mempool plus the node's own checks),
merge from `4.58` to `20.51 ms` (sender recovery), and ACS from `775.94` to
`807.76 ms`, with 5% more ACS bytes; ACS time also varies between runs. Combine was
unchanged. Selected gas rose from 16.0 to 39.7 million, because every entry reserves
at least its placeholder's own gas. Phase and cleanup validators passed, and an
independent authenticated audit found nothing left. The raw root is
`results/ec2/bloc-ec2-placeholders-tr-n10-b512-2xl-w8-g1/` (449 files, checksum
manifest SHA-256
`7dd91672734170b67fa7696118b9481f162cec96f77c0e3dffd3c09ed6a15c5f`); the ignored
comparison is in `results/analysis/placeholders-aws-20261229/`. The same limits
apply: one cell, honest operators, different days, no pooling, and no p99.

Issue #37 separately authorizes a preliminary n7/t5 B=512 three-region C8i
matched-worker comparison using `2/2` and `4/4`. Each arm retains five
warmups, 30 measured slots in three balanced blocks, trace-off
`persistent-lanes`, and the 12-second deadline. The exact n7 C8i guards admit
only this shape at issue #37's source; later issue #39 changes the admission
contract without changing its retained evidence. Freeze one clean source and
digest-pinned image pair, write and independently verify two manifests sharing
the same CRS, shares, and encrypted corpus, then run local smoke and live
offering/quota/cost/absence preflight. Validate every retained AWS phase,
checksums, worker provenance, and fresh authenticated cleanup before accepting
an arm or starting the next one. Thirty observations are preliminary only.
The preflight local smokes at `results/local/i37-n7-c8i-preflight/worker-2-2/`
and `worker-4-4/` each passed 3/3 successful, consistent, deadline-met
measured slots with effective worker counts matching configuration. Their
total-slot p50 values were `3521.499 ms` and `3399.531 ms`; these are local
checks, not AWS results. Live read checks on 2026-09-27 found the selected C8i
offering and a 16-vCPU Standard On-Demand quota in each region, with no active
instances. The n7 C8i placement would use 14/8/8 vCPUs, including the T3
controller. Current on-demand rates imply about `$1.41302/hour` for the fleet;
keep the two capped arms and transfer/storage/IPv4 allowance inside the
combined `$30` stop ceiling.

The accepted n7 pilot used clean source
`4325517b4be312267f2fd3f66b24c70b4f68202e`, private node image digest
`sha256:447fd7ac940c7993f559a13bcc74572e9706ade916477ef66a4efdc14ce5b1f9`,
and the verified existing mempool image digest
`sha256:b695e66930244ce78106c1331251a8521fd3350356535a1097e52f21b329ffc3`.
The independently verified `results/ec2/i37-n7-c8i-bundles-4325517-oci/w2/`
and `w4/` bundles share identical CRS, seven operator secrets, encrypted
corpus, public configuration ID, and encrypted corpus ID. Exact runner
`--validate-only` checks passed for both distinct experiment IDs before launch.
The unchanged three-region Terraform configuration passed `terraform validate`
with provider execution access.

Retained AWS arms `results/ec2/bloc-ec2-i37-tr-n7-b512-w2-p1/` and
`results/ec2/bloc-ec2-i37-tr-n7-b512-w4-p1/` each contain 30/30 successful,
cross-node consistent, deadline-met measured slots, split across three
balanced blocks after five warmups. Every measured row records the matching
configured and effective combine/decode worker count. Median phase fields,
in milliseconds, are:

| Recorded field | `2/2` | `4/4` | Change |
|---|---:|---:|---:|
| Total slot | 3636.662 | 3175.069 | -12.69% |
| ACS | 706.488 | 703.806 | -0.38% |
| Merge/plan | 351.661 | 291.886 | -17.00% |
| Ciphertext decode | 312.687 | 246.858 | -21.05% |
| BTE combine | 2144.553 | 1726.523 | -19.49% |
| Materialization | 74.701 | 75.276 | +0.77% |

These recorded fields may overlap and their medians are not additive. The
phase and cleanup validators passed independently for both arms. Terraform
destroyed 42 resources per arm; fresh authenticated regional/IAM absence and
empty-state checks passed after each. Both provider-cache-free 339-entry
checksum manifests verify. Their manifest SHA-256 values are
`c6177af973eb02ad09b223ea047a7c4b7864cfb9df724e63587d34602bf6347d`
and `6b769d26482246ead8657e42ca14028a6b1677ad49f320f984737de895f7edb3`.
The observed pilot runtime stayed within its stop ceiling, but billed AWS cost
is not yet final. Keep n4, n7, and T3 samples separate; 30 samples per arm
cannot support p99 or a thesis-latency claim.

Issue #36 is a separately authorized preliminary n4/B=512 three-region AWS
worker comparison. The matched `c8i.xlarge` operator arms use combine/decode
worker pairs `2/2` and `4/4`, a `t3.small` controller, trace-off
`persistent-lanes`, five warmups, 30 measured attempts in three balanced
blocks, and the unchanged 12-second slot deadline. Both arms must bind one
clean committed source and digest-pinned image pair, use the same CRS, shares,
encrypted corpus, placement, and schedule, and have distinct verified bundle
manifests and experiment IDs. Each arm must pass the exact runner contract,
retained attempt and worker-provenance checks, phase validation, teardown,
empty Terraform state, and fresh authenticated regional/IAM absence checks.
Check live offerings, the 16-vCPU regional quotas, prices, and the approved
combined spending ceiling before launch. Retain failed attempts and do not
claim p99, pool these rows with T3 pilots, or continue to n7/n10 or 1,000
observations under this authorization.
The local 4/4 preflight at
`results/local/i36-n4-c8i-preflight/worker-4-4/` passed three of three measured
n4/B=512 slots with successful, consistent, deadline-met outcomes and effective
combine/decode counts of four. Its total-slot p50 was `1,806.952 ms`; it is
local-only validation, not AWS evidence.
The first `2/2` AWS attempt (`bloc-ec2-i36-tr-n4-b512-w2-p1`) was rejected at
Terraform apply because the account's Free plan excludes `c8i.xlarge`.
Its phase is invalid, has no slot measurements, and is retained only as a
diagnostic. Terraform destroyed 35 partial resources, and the phase cleanup
document passed authenticated regional/IAM and empty-state validation. The
`4/4` arm was not launched; the user paused this pilot. Available Free Tier
eligible types in all three regions have at most two vCPUs, so a higher-worker
comparison required a Paid plan. AWS confirmed `PAID`/`ACTIVE` on 2026-09-27.
The user resumed the pilot, and the next `2/2` attempt
(`bloc-ec2-i36-tr-n4-b512-w2-p2`) created the C8i topology but failed at
public-configuration materialization because that validator still required
`t3.small` operators. This phase is also invalid and has no slot measurements;
all 39 Terraform resources were destroyed and authenticated cleanup passed.
The focused correction restricts C8i admission to the exact three-region
n4/BMax-512 2/2 or 4/4 bundle shape. Both bundles materialized offline against
the saved live C8i inventory, and the full normal `bloc-node` suite passed.
The corrected `2/2` retry (`bloc-ec2-i36-tr-n4-b512-w2-p3`) reached healthy
services but failed before its first measured slot: the runner supplied
`--max-decode-workers` to `eval-remote`, which does not accept that flag.
The evaluator reads the worker count from the validated remote configuration;
the unsupported argument was removed and the focused lifecycle and runner
tests passed. This phase is invalid with no measured slots. Terraform destroyed
all 39 resources and authenticated cleanup passed. The final clean source
`3886e44360a7ceb22d4f5318f82fa0ac5714414c` and a verified private ECR
manifest digest were bound into two independently verified bundles sharing the
same CRS, shares, encrypted corpus, placement, and schedule. Exact runner
contract checks and fresh regional offering, quota, absence, and cost checks
passed before each launch.

The accepted `2/2` arm is
`results/ec2/bloc-ec2-i36-tr-n4-b512-w2-p4/`; the accepted `4/4` arm is
`results/ec2/bloc-ec2-i36-tr-n4-b512-w4-p1/`. Each has 30/30 successful,
consistent, deadline-met measured slots in three balanced blocks. Aggregate
total-slot p50 was `3588.507/3128.565 ms` for `2/2` and `4/4`; the latter is
`12.82%` lower in this preliminary n4 C8i comparison. Combine p50 was
`2076.504/1718.356 ms` and ciphertext-decode p50 was `315.528/245.711 ms`.
Both final-phase and cleanup validators passed, Terraform destroyed all 39
resources after each arm, fresh authenticated regional/IAM absence audits and
empty state passed, and the provider-cache-free 231-entry checksum manifests
verify. Their manifest SHA-256 values are
`0922224284f7f09d03503ddcc6c76343f8a787a18cf449cdcb5971de729b7189`
and `9a16d9e5b9f9425b33946c1ab52aa96d2cd418b5165835bc2a01b8be3edd05c6`.
These rows are not p99-eligible, are not pooled with the T3 campaigns, and do
not establish n7/n10 or thesis-latency performance. The full `bloc-node` race
suite remains waived, not passed.

The deployable issue #33 contract is frozen at source
`7d462dc58e6c6a2f763deeded120cd9891fecd63`, BLOC image
`632783683536.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:16c57d493ddf21c61841c791b5c0466902f3d1b6ef0bdd6a93ea0dd4078e3846`,
and mempool image
`632783683536.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:b695e66930244ce78106c1331251a8521fd3350356535a1097e52f21b329ffc3`.
Real bundle generation first exposed that the strict mempool campaign-identity
decoder did not recognize `max_combine_workers`; the source above contains the
regression-tested compatibility fix, and the earlier source/image attempt is
superseded for campaign use. Fresh n4/n7/n10 BMax-512 bundles carry worker count
two, exact source/images, write-once manifests, mode-0600 operator secrets, and
independently reverified identity, CRS, corpus, prefix, and self-decryption
contracts. All three exact three-region `extension-pilot --validate-only`
invocations pass with trace-off `persistent-lanes`, five warmups, 30 measured
attempts, three blocks, seed `20260621`, and the 12-second deadline.

Current preflight evidence records no running or pending instances, fixed-zone
`t3.small` offerings, and 16 Standard On-Demand vCPUs in each region. The n10
maximum uses 10/6/6 vCPUs in `us-east-1`/`eu-west-1`/`eu-central-1` and fits.
Official AWS price files published `2026-09-18` preserve the conservative USD
15 operational ceiling for each two-hour extension pilot, including maximum T3
Unlimited surplus credits, public IPv4, gp2, and a USD 10 inter-region reserve.
Capacity must be rechecked immediately before every live cell. The live design
is three independent three-region 30-observation cells at n=4/7/10 and batch
512. One cell's boundary does not suppress the later cells; none supports p99
or authorizes a 1,000-run continuation. Accepted BMax-128 pilots are not rerun.

The authorized issue #33 sweep completed all three independent cells from the
frozen contract above. Every cell passed all 11 lifecycle events, all three
durable controller jobs, the independent final-phase and cleanup validators,
empty Terraform state, and a fresh authenticated regional/IAM absence audit.
Terraform destroyed 39, 42, and 45 resources for n4, n7, and n10 respectively.

| Nodes | Attempted | Successful, consistent, <=12 s | Timeouts | Blocks | Total p50/p95 (ms) | ACS p50/p95 (ms) | Merge+Plan p50/p95 (ms) | Combine p50/p95 (ms) |
|---:|---:|---:|---:|---|---:|---:|---:|---:|
| 4 | 30 | 29 | 1 | 9/10/10 | 9707.420 / 11539.625 | 768.805 / 945.342 | 1468.150 / 2166.530 | 6520.757 / 7404.462 |
| 7 | 30 | 29 | 1 | 9/10/10 | 9367.011 / 11274.385 | 1005.510 / 1425.424 | 1114.599 / 2118.440 | 6471.354 / 6493.887 |
| 10 | 30 | 16 | 14 | 2/5/9 | 9984.553 / 11288.223 | 1388.084 / 1513.542 | 1266.049 / 1698.849 | 6492.668 / 7712.309 |

Quantiles are Type-7 estimates over only successful, consistent, deadline-met
measurements; failed and timed-out attempts remain in the complete artifacts
but do not enter latency quantiles. The n10 cell is accepted as complete
negative performance evidence and crosses the at-least-three-timeout boundary,
so it does not qualify for any continuation. None of these cells is p99
eligible. The separately labeled serial n4 pilot had 23/30 qualifying rows,
total-slot p50 `10132.754 ms`, and combine p50 `7450.442 ms`; the worker-two n4
cell therefore changes those preliminary p50s by -4.2% and -12.5%, respectively,
without making a pooled or final-source claim.

Provider-cache-free retained roots are
`results/ec2/bloc-ec2-i33-tr-n4-b512-p1/`,
`results/ec2/bloc-ec2-i33-tr-n7-b512-p1/`, and
`results/ec2/bloc-ec2-i33-tr-n10-b512-p1/`. Their 231, 337, and 420 checksum
entries verify. The checksum-manifest SHA-256 values are
`128368f6091f4db92fe8bc9ac8d8112d7dc801bbbff4a6bf62318418961dd3eb`,
`34087fd691e5e8785fb350111c45aa54455675630640158a4e61655d008f31c7`,
and `f37c3bbc4931216ef737390a3743f6092646cd3a1be9eaa176893b85372d0c63`.

Issue #8's local distributed-campaign preflight runs `n=4,t=3` and `n=7,t=5`,
batches `8/32/128`, with 1 warmup and 1 measured observation per cell. Its
extension runs `n=10,t=7`, batches `8/32/128`, and batch `512` at `n=4/7/10`,
with 1 warmup and 3 measured observations per unique extension cell. Primary
measurements must succeed consistently within 12 seconds and be artifact-valid;
extension measurements may miss the boundary when they terminate consistently
with a complete retained outcome. The local harness uses a 60-second timeout so
BMax-512 nodes can finish initialization; this does not change the 12-second
slot-completion boundary. The preflight retains
`classification=validation-only` and `performance_claims_allowed=false` under
`results/local/distributed-preflight-2bc8efc/`.

Issue #8's preflight passed from the frozen source: all six primary and all
eighteen extension measured observations were retained successfully and
consistently, primary deadline coverage passed, and schema, provenance,
per-node coverage, timing additivity, aggregate, and chart-loader checks passed.
No resource phase ran. A rejected 30-second startup attempt remains preserved
inside the artifact root; it contains no slot observation and is not accepted
evidence. The accepted preflight remains validation-only and contributes no
RQ1/RQ2 performance statistic.

Replacement corpus-backed protocol campaigns use
`tx_source=mock-encrypted-corpus` and immutable cluster-specific encrypted
artifacts derived from the committed 512-target nested master corpus. Exact
prefixes 8, 32, and 128 preserve the agreed size distribution and carry
plaintext/encrypted prefix identities. The balanced 500-target issue #13
corpus is only for per-class client-overhead evidence and must not be substituted
for the protocol workload. Manifests and CSV/JSON rows must retain the source
SHA, both image digests, public/corpus/prefix identities, requested and received
counts, seed, block/order metadata, planned scenario count, transaction source,
configuration, attempt outcome, and schema version.
For multi-block final phases, evaluator `run_id` values are scoped to their
invocation block; the retained attempt identity is therefore
`(measurement_block, run_id)`. Every pair must be unique, and duplicate pairs
invalidate the phase.

No final campaign may mix source revisions or image digests. A code,
configuration, corpus, or schema change requires an explicit invalidation
decision, a newly frozen release candidate, and rerunning every affected phase.
Measurements from the old and new candidate must not be merged into one
campaign, even when their CSV columns remain compatible.

## Validation Matrix

| Change area | Minimum validation | When to go further |
|---|---|---|
| `bloc-node` logic | `go test ./...` in `bloc-node` | Run `eval-local` or the demo for consensus, transport, or end-to-end changes |
| `mempool-il` logic | `go test ./...` in `mempool-il` | Add a service or mock-placeholder smoke for API/source changes |
| BTE library logic | `go test ./...` in `bte/btd-impl-main` | Run the isolated B=512 bounded-combine benchmark plus full-path benchmark for combine/planning changes |
| `sbc/hbbft` logic | `go test ./...` in `sbc/hbbft` | Run the ACS safety campaign for safety/liveness changes |
| Latency charts | `python -m pytest` in `latency-charts` | Render from representative accepted-schema artifacts |
| Cross-module protocol behavior | Affected module tests plus `bloc-node` smoke | Use `eval-suite` for local preflight validation; collect new cloud evidence only when explicitly authorized |
| Deployment artifacts | Runner portability/validation and Terraform validation | Use the relevant deployment runbook and acceptance contract |
| Documentation only | Local link, ownership, command, and coherence review | No code tests unless documented commands or behavior changed |

## Canonical Module Commands

```sh
cd bloc-node && go test ./...
cd mempool-il && go test ./...
cd bte/btd-impl-main && go test ./...
cd sbc/hbbft && go test ./...
cd latency-charts && python -m pytest
```

Run commands from the relevant module root; the repository contains multiple Go
modules rather than one root workspace.

For final-campaign readiness, run the automated split race gate:

```sh
bash scripts/tests/run-final-campaign-race-gate.sh
```

It runs the complete `bloc-node/internal/app` suite normally, including every
BMax-128 identity, bundle mutation, secret, and topology-materialization test;
then races BTE directly, races mempool state/API code, and races every other
bloc-node application test. Only eleven exact-name deterministic cryptographic
tests are omitted from the final race invocation. This test-process split avoids
repeating CPU-bound CRS parsing under instrumentation and does not bypass or
weaken bundle verification in tests or live execution.

## `bloc-node` Local Evaluation

Use local evaluation for controlled protocol behavior and preflight validation:

```sh
cd bloc-node
go run ./cmd/bloc-node eval-local \
  --nodes 4 \
  --batch-sizes 8 \
  --tx-size 256 \
  --bmax 16 \
  --out-dir results/local
```

For a fast integrated smoke:

```sh
cd bloc-node
./scripts/demo-local.sh
```

The demo runs normal, blockspace-cap, and share-withholding scenarios. It is
honest-path/fault-injection prototype evidence and must not be phrased as a proof
of Byzantine ACS safety.

## M1 Evidence Campaign

The named M1 profile runs 4/7/10 operators and batches `8/32/128` over libp2p,
with five warmups and thirty measured repetitions: nine scenarios and 315 runs.
It is a deliberate evidence refresh, not a per-change test.

```sh
cd bloc-node
go run ./cmd/bloc-node eval-suite \
  --profile m1-baseline \
  --experiment-id m1-baseline \
  --out-dir results/m1-local/baseline-persistent
```

Persistent mode starts one cluster per operator count and gives every sample a
fresh sequential slot. Failed and inconsistent observations remain in raw output
and make the command fail; the evaluator restarts the affected cluster rather
than replacing the observation.

For a short harness check:

```sh
go run ./cmd/bloc-node eval-suite \
  --profile m1-baseline \
  --execution-mode persistent \
  --node-counts 4 \
  --batch-sizes 8,128 \
  --warmups 0 \
  --repetitions 2 \
  --out-dir results/m1-smoke
```

M1 remains a historical local baseline. It is not an outstanding campaign
requirement: final p99/scaling evidence is VM-only under M5, and issue #8 uses
local evaluation only to validate the distributed-campaign contract.

## ACS Trace Diagnostic Gate

Use `eval-suite --acs-trace` only for diagnostic runs. A minimal local artifact
smoke is:

```sh
cd bloc-node
go run ./cmd/bloc-node eval-suite \
  --execution-mode persistent --node-counts 4 --batch-sizes 8 --bmax 8 \
  --warmups 0 --repetitions 1 --repetition-blocks 1 --seed 20260621 \
  --timeout 30s --deadline 12s --acs-trace --stream-mode persistent-lanes \
  --experiment-id local-lane-smoke \
  --out-dir results/local/acs-persistent-lanes/smoke
```

Acceptance requires a successful and consistent measured run, manifest
`schema_version=bloc-eval-suite/v3`, manifest
`acs_trace_schema=bloc-acs-trace/v3`, and exactly one validated
`acs_trace.jsonl` record per node. Every record must be sealed and finalized,
and every subtype must satisfy
`scheduled_count = terminal_count = send_count + send_failure_count`.
`pending_at_decision` is historical and remains unchanged after the admitted
sends finish. Historical v1/v2 artifacts remain readable, but neither satisfies
the finalized-v3 contract. Local listener-based evaluation may need to run
outside a restricted network sandbox; preserve any failed environmental
attempt rather than rewriting it as protocol evidence.

Measure observer overhead from `sbc/hbbft` with:

```sh
go test -run '^$' -bench '^BenchmarkACSTrace$' -benchmem -count 10
```

The paired cases use the retained encoded proposal sizes 12,234, 50,982, and
201,622 bytes for batch 8, 32, and 128 at `n=4/7`, with identical input and FIFO
delivery schedules for trace-off and trace-on. Retain raw output under ignored
`results/local/acs-latency-attribution/`. The finalized-v3 run exceeded the
original relative-only 2% threshold at `n4/batch8` (`+7.673%`) and
`n7/batch128` (`+2.015%`). The corresponding absolute trace-on median deltas
were only `+0.120 ms` and `+1.419 ms`; these remain an explicit observer-cost
warning but are accepted as negligible for the matched multi-region lane
objective, where both arms use the same tracing. Report both absolute and
relative deltas, keep instrumentation matched, and do not promote these local
benchmark timings to VM or topology evidence.

## Persistent Envelope-Stream Experiment Gate

Issue #23 phase 1 tests whether reusing logical libp2p envelope streams changes
the accepted n4 ACS latency signal. It does not change the persistent libp2p
peer connection used by either arm. `fresh` uses `/bloc/envelope/1.0.0` with
one stream per message; `persistent` uses `/bloc/envelope/2.0.0` with one
prewarmed framed stream and a capacity-one writer queue per peer.

Before collecting evidence, require the normal `bloc-node` and `hbbft` suites,
the persistent-writer race stress, the complete chart suite, and a three-run
smoke for each stream mode. The smoke proves correctness and artifact shape
only. The matched local diagnostic uses `n=4,t=3`, batches `8/32/128`, five
warmups, 30 measured repetitions, seed `640`, persistent evaluator processes,
and ACS tracing. The two config bases must share the same identities, CRS, and
BTE shares and differ only in `network.stream_mode`.

Analyze complete roots with:

```sh
cd latency-charts
.venv/bin/python -m bloc_latency_charts transport-attribution \
  --fresh-root ../bloc-node/results/phase1-streams/local-fresh \
  --persistent-root ../bloc-node/results/phase1-streams/local-persistent \
  --out-dir ../bloc-node/results/phase1-streams/local-comparison
```

Acceptance requires exactly 30 successful, consistent measured attempts in
every batch/mode cell, `bloc-acs-trace/v2`, zero ACS send failures, matching
provenance and schedule fields, matching manifest/config material apart from
the declared stream-mode difference, and open-plus-reuse counts equal to
successful sends. Retain p50, p95, maximum, and confidence intervals; do not
publish p99 from this sample.

Interpret `encode`, `queue_wait`, `stream_open`, `write`, and `finalize` as
sender-side durations. Fresh finalization is local stream closure, not remote
receipt. Persistent queue wait is explicit serialization/backpressure, not a
libp2p-provided delivery queue. The analyzer reports `acs-signal`,
`sender-finalization-only`, `queue-regression`, or `null-or-mixed` per cell and
requires a non-contradictory result in at least two of three batches for a
stable local classification. The output tests a mechanism; it does not by
itself prove the WAN root cause.

Only after the local gate has no new failures, consistency errors, or stable
queue regression should a separately authorized same-AZ/three-region canary be
prepared. Cloud allocation is never implied by this gate.

## Persistent Control/Data Stream Lane Validation And Development Candidate

`persistent-lanes` is an application-stream isolation mode. It
uses `/bloc/envelope/3.0.0/control` for READY/BVAL/AUX and
`/bloc/envelope/3.0.0/data` for PROOF/ECHO/share, with one independent
capacity-one writer queue per lane and remote peer. It does not change payload
volume, recipient count, ACS rounds, libp2p connection congestion, or TCP loss
head-of-line blocking, so local validation cannot establish a bandwidth or WAN
latency improvement.

Before the mode may advance beyond local validation, require all of these
gates:

- subtype routing covers READY/BVAL/AUX on control, PROOF/ECHO/share on data,
  and fail-closed unclassifiable payloads before encoding or writer selection;
- independent-queue coverage proves a control Send can complete while a data
  write and the data queue are blocked;
- authenticated inbound wrong-lane coverage rejects and resets only the
  offending stream, preserves the sibling lane, and reports bounded reason
  `lane` only after payload and peer authentication;
- mixed-mode coverage proves v3/v2 peers fail readiness rather than silently
  changing framing;
- readiness/prewarm coverage requires both exact v3 protocol advertisements
  and both confirmed cached writers without initiating a new peer dial;
- lane-local reset/no-replay and shutdown coverage proves an uncertain write
  is not replayed, does not reset its sibling, and both workers/dispatchers are
  awaited;
- the complete normal `hbbft` and `bloc-node` suites and the focused transport,
  trace, slot, and evaluator race selection pass;
- a real four-node local evaluation succeeds consistently with four sealed and
  finalized v3 trace records, balanced subtype lifecycles, and zero send
  failures; and
- the full ACS safety campaign passes its 1,000 deterministic schedules,
  100-slot sustained gate, 180-slot n4/n7 matrix, compatibility/identity
  checks, races, and retained trace validation.

The required normal and race commands are:

```sh
cd sbc/hbbft && go test ./... -count=1
cd bloc-node && go test ./... -count=1
cd bloc-node && go test -race ./internal/app \
  -run 'Test(ACS|Trace|Persistent|LibP2P|PrepareSlot|Eval)' -count=1
bash bloc-node/scripts/run-acs-safety-campaign.sh
```

The matched local mechanism diagnostic runs `n=4`, batches `8/32/128`, five
warmups, 30 measured repetitions, one repetition block, seed `20260621`, a
12-second completion deadline, ACS tracing, and persistent evaluator processes
for both `persistent` and `persistent-lanes`. Acceptance requires 30 successful,
cross-node-consistent and deadline-met measured slots per batch/mode, exact
schedule equality, a finalized v3 trace for every node, balanced
`scheduled_count = terminal_count = send_count + send_failure_count`, zero send
failures, and no stable READY queue-wait regression. A null local ACS change is
allowed; correctness or send failure, or stable READY queue regression, blocks
cloud escalation.

The 2026-09-06 local gate retained ignored artifacts under
`bloc-node/results/local/acs-persistent-lanes/`. The smoke had one successful,
consistent run and four finalized v3 node traces. Control and treatment each
had 90/90 successful, consistent, deadline-met measured runs and 420 finalized
v3 traces including warmups, with zero send failures and balanced lifecycles.
The Type-7 per-node-trace READY queue-wait p50 changed from
`0.074/0.097/0.045 ms` in `persistent` to `0.056/0.062/0.038 ms` in
`persistent-lanes` for batches `8/32/128` (`-24.3%/-36.1%/-16.7%`). The
corresponding p95 changed from `0.539/0.563/0.293 ms` to
`0.516/0.476/0.338 ms`; the batch-128 tail increase is not a stable cross-batch
regression. Run-level ACS p50 changed from `1.480/1.648/2.938 ms` to
`1.496/1.681/2.981 ms` (`+0.016/+0.033/+0.043 ms`). This is a passed local
mechanism/regression gate with no local ACS improvement claim.

The original adoption gate required a separately authorized, source- and
workload-matched same-AZ/three-region campaign under the finalized-v3 contract,
with 30 successful consistent observations per batch/mode/topology, zero
deadline misses and send failures, exact provenance/schedule equality, complete
final traces, and balanced subtype lifecycles. The user authorized only the
three-region arm needed to answer the WAN question. Because that arm did not
meet the ACS improvement gate, the mode was not adopted at that decision point;
same-AZ evidence was identified as a prerequisite for reconsideration.

Decision 0028 supersedes that adoption outcome only for development-candidate
selection. Decision 0029 narrows issue #30 to the complete three-region
n4/n7/n10 and batch-8/32/128/512 matrix with broadcast ECHO and headline
tracing disabled. The earlier diagnostic and same-AZ results remain historical
evidence and cannot be combined with the replacement distributions. This
campaign therefore supports no new same-AZ versus three-region comparison.
Trace-off acceptance still requires exact `persistent-lanes` provenance in the
public cluster, remote evaluator, phase manifest, evaluator manifest, run rows,
and node rows.

The authorized 2026-09-06 short three-region campaign used frozen source
`0caecb9298cb14923bfb07b63483ae90f864bba6`, one immutable BLOC image, one
unchanged mempool image, and one verified n4 identity/corpus bundle. The
`persistent` and `persistent-lanes` arms each completed 5 warmups and 30
measurements per batch across three balanced blocks. Both roots retained 90/90
successful, consistent, deadline-met measured slots, 420 sealed/finalized v3
node traces including warmups, exact measured schedules, balanced subtype
lifecycles, and zero send failures. Each separate deployment destroyed all 39
Terraform resources and passed retained plus authenticated cleanup checks.

For batches `8/32/128`, Type-7 run-level ACS p50 changed from
`231.933/258.217/518.620 ms` to `232.113/246.287/525.464 ms`
(`+0.1%/-4.6%/+1.3%`). At the primary batch-128 cell, Type-7 per-node-trace
READY queue-wait p50 fell from `126.493 ms` to `0.044 ms` (`-99.97%`), and the
critical node's first-RBC-output p50 fell from `422.542 ms` to `307.503 ms`
(`-27.2%`). RBC-output-quorum p50, however, changed only from `435.707 ms` to
`433.699 ms` (`-0.5%`). A deterministic 100,000-replicate paired percentile
bootstrap resampled the 30 matched runs, keeping each run's four node traces as
one cluster. Its 95% median-difference intervals were `[-315.570, -0.686] ms`
for READY queue wait, `[-118.857, -72.453] ms` for first RBC output,
`[-42.469, +4.424] ms` for RBC-output quorum, and
`[+0.758, +19.291] ms` for ACS.

This is accepted **mechanism-only** evidence: the application-lane split
removes the batch-128 READY head-of-line queue and advances the first RBC
output, but it neither advances the RBC quorum nor meets the specified `>=5%`
batch-128 ACS improvement gate. The observed batch-128 ACS p50 instead rose
`6.845 ms`. Its p95 moved from `566.092 ms` to `555.132 ms`, while the maximum
moved from `572.826 ms` to `700.215 ms`; with 30 observations these are
exploratory and support neither a tail nor p99 claim.

Full-slot p50 also rose in every treatment cell, including
`1957.121 ms` to `2619.001 ms` (`+33.8%`) at batch 128. The shift was dominated
by later CPU-heavy work that lanes do not change: merge-plan p50 rose `51.5%`
and combine p50 rose `48.6%`. Because control and treatment intentionally used
sequential, separately provisioned fleets, this is a deployment-performance
confound rather than evidence that lanes caused the downstream regression. It
does mean the historical diagnostic observed no end-to-end improvement. That
campaign retained `persistent` as its default and did not establish thesis-
facing lane adoption. Same-AZ was not run; issue #30 later selected the lane
mode for development evaluation, and Decision 0029 then deliberately limited
that new evidence to three-region deployment. Retained roots are
`results/ec2/bloc-ec2-i26-tr-ps-v3-p1/` and
`results/ec2/bloc-ec2-i26-tr-ln-v3-p1/`; the reproducible ignored comparison is
under `results/local/acs-lane-campaign/issue-26-0caecb9/aws-analysis/`.

## ACS Safety Gate

After ACS/BBA safety or liveness changes, run:

```sh
bash bloc-node/scripts/run-acs-safety-campaign.sh
```

The RBC READY-relay regression uses `n=4,f=1`, two distinct matching ECHOs,
and two matching remote READYs. Passing requires the local READY to become the
third distinct READY, one READY broadcast to be queued, and the value to decode
without a third remote READY. Companion tests prove that READY quorum alone
cannot decode without `F+1` matching ECHOs and that later ECHO quorum does not
emit a duplicate READY.

Acceptance requires:

- 1,000 fixed reordered RBC/BBA delivery schedules;
- Linux race validation;
- an `n=4`, batch-128 persistent gate with 100 measured slots;
- an `n=4/n=7`, batch `8/32/128` matrix with 30 measured slots per scenario;
- every measured slot successful and cross-node consistent; and
- retained failure diagnostics containing RBC outputs, BBA decisions, truthy
  proposer IDs, and the ACS waiting reason.

The gate includes mixed-root RBC rejection and post-decode Merkle commitment
checks. Its evaluator stages enable `--acs-trace`, so a passing diagnostic
campaign also proves complete per-node trace artifact retention. New campaign
artifacts must be v3, sealed and finalized, with balanced terminal send
accounting and zero send failures for successful measured slots. It does not
cover conflicting AUX equivocation or sufficiently delayed future-epoch
messages.

The runner records its host OS in `manifest.json`. When the full campaign runs
on a non-Linux host, retain a separate Linux execution of the same
`Test(RBC|ACS|BBA|SlotACS)` race selection and bind that result to the same clean
commit and RBC source hashes. A passing non-Linux race stage alone does not
satisfy the Linux acceptance item.

## Terminal Failure Gate

Changes to slot lifecycle, protocol failure handling, `/result`, or evaluator
polling must preserve these outcomes:

- pending returns HTTP 202 and is distinguishable from unavailable transport;
- success returns HTTP 200 with the stable materialized `Result`;
- the first terminal failure returns HTTP 422 with stable slot, bounded reason,
  and failure timestamp on every read;
- a synchronous failure reached through `/start` returns a bounded 2xx notice
  and remains available as the authoritative 422 `/result`, rather than leaking
  the underlying dynamic error or bypassing evaluator polling;
- a wrong-slot read remains HTTP 409;
- late protocol progress cannot replace a terminal failure with success, and
  local start cannot replace a peer-driven terminal success or failure;
- a failed slot can be replaced only by a strictly greater slot; and
- evaluator JSON, JSONL, and both CSV formats retain a run-level failure reason
  even with zero successful node results, while successful-only latency
  summaries receive no sample from that run.

Run both the normal and race suites:

```sh
cd bloc-node
go test ./...
go test -race ./...
```

## Mempool Provider Gate

Changes to the `mempool-http` provider or cluster configuration must preserve:

- one node-owned client and one request attempt, with no retry loop;
- a generated and old-config compatibility default of 2,000 ms;
- startup rejection of negative or duration-overflowing bounds;
- successful response decoding and ordinary non-2xx status/body diagnostics;
- caller cancellation through the request context; and
- a blocking upstream terminating within the configured client timeout.

Run the focused provider/configuration tests and the complete module suites:

```sh
cd bloc-node
go test ./internal/app -run 'TestMempoolProvider|TestProviderConfig|TestGenConfig|TestParseEC2ConfigRejectsNegativeMempoolTimeout'
go test ./...
go test -race ./...
```

## Resource-Safety Gate

Changes to proposal ingestion, transport envelopes, share admission, or BTE
combination must pass module and race suites:

```sh
cd bloc-node && go test ./... && go test -race ./...
cd bte/btd-impl-main && go test ./... && go test -race ./...
```

Acceptance requires coverage proving:

- old v2 configs receive the 8 MiB proposal, 16 MiB envelope, and 256-attempt
  defaults while invalid overrides fail at startup;
- proposals and envelopes accept the exact limit and reject one byte over;
- provider/direct proposals cannot exceed `BMax` or the encoded proposal cap;
- authenticated operators cannot retain conflicting batch identities,
  out-of-plan sub-batches, or replacement points;
- retention stays within `N*BMax` before planning and `N*alpha` afterward;
- operator identity matches the Kyber public-share index;
- a wrong share, or a proof made for another batch, sub-batch, or operator, never
  counts toward the threshold, including shares that arrive before the plan;
- bad lists and ciphertexts are dropped before planning without changing the
  `BatchID` of the remaining items;
- a payload that does not open is discarded alone, with or without its sender's
  shares;
- a ciphertext copied into another account's placeholder is never decrypted; and
- every selected placeholder either has a matching transaction or is recorded as
  kept, identically on every correct node.

`bloc-node/internal/app/byzantine_test.go` and
`bte/btd-impl-main/be/share_proof_test.go` hold these cases.

## Timing And Statistical Definitions

- `proposal_preparation_us`: local slot start through proposal readiness.
- `acs_us`: proposal readiness through the local ACS decision.
- `merge_plan_us`: ACS decision through merge, ciphertext decoding, and planning.
- `acs_output_decode_us`: accepted-proposal decoding inside `merge_plan_us`.
- `agreed_set_us`: canonical hashing and agreed-set construction.
- `merge_us`: placeholder parsing, sender recovery, deduplication, ordering, and
  selection. Sender recovery exists only since decision 0042, so earlier values
  are not comparable.
- `ciphertext_decode_us`: selected BTE ciphertext deserialization and, since
  decision 0040, capsule-proof checking. Earlier sources checked capsule proofs in
  `share_generation_us` and `combine_us`, so these stages are not comparable
  across that change.
- `batch_plan_us`: deterministic sub-batch layout and `BatchID` construction.
- `share_generation_us`: local share and proof creation and encoding; overlaps
  collection.
- `threshold_wait_us`: plan readiness through threshold proven-share availability.
- `combine_us`: threshold availability through bounded BTE combination. It is
  wall-clock time, not aggregate CPU time, and is not divided by configured or
  effective worker count.
- `materialization_us`: combination through parsed materialized output.
- `commit_to_plaintext_us`: ACS decision through materialization.
- `total_slot_us`: local slot start through materialization.

Durations use process-local monotonic clocks. Run-level headline latency is the
slowest correct node's `total_slot_us`, and that node supplies the stage
breakdown. Stages can overlap and must not generally be summed. Warmups and
failed/inconsistent runs remain in raw output but are excluded from accepted
distributions. Thirty observations support Type-7 p50/p95, not p99.

Worker provenance is independent of timing: run and node artifacts report the
configured limit, while successful nonempty rows also report the effective
count after capping by planned sub-batches and `GOMAXPROCS`. For new B=512 issue
#33 evidence both values must be two. A failed row may report effective zero
only when no combine work occurred.

The five Merge + Plan substages must sum to `merge_plan_us` within 20
microseconds. Harness `prepare_us`, `submission_us`, and cluster startup are not
part of `total_slot_us`.

## Merge + Plan Optimization

Changes to inclusion-list hashing, deterministic merge, ciphertext decoding, or
BTE planning use the local paired campaign:

```sh
bash bloc-node/scripts/run-merge-plan-campaign.sh --phase baseline --campaign-id <id>
bash bloc-node/scripts/run-merge-plan-campaign.sh --phase optimized --campaign-id <id>
```

It writes ignored artifacts under
`results/local/merge-plan-optimization/<id>/`. Retain an optimization only when
protocol identities remain exact and no batch-32/128 pipeline median regresses
by more than 5%.

The EC2 attribution runner and its operational constraints are documented in
[deploy/ec2/README.md](../deploy/ec2/README.md). Its accepted phases require 30
successful and consistent observations per batch, one image digest, finalized
metrics, selected-ciphertext counts equal to the batch, additive substages,
healthy Prometheus targets, and authenticated empty cleanup. A failed optional
T3 phase remains diagnostic and is excluded from headline statistics.

## Prometheus Contract

The `/metrics` endpoint is the live Prometheus/Grafana interface, not a mirror of
evaluator CSV fields. It uses Prometheus base units and bounded labels:

| Metric | Type | Purpose |
|---|---|---|
| `bloc_node_info{cluster_id,node_id}` | gauge | static sidecar identity |
| `bloc_slot_phase{cluster_id,node_id,phase}` | gauge | one-hot current slot phase |
| `bloc_slot_current{cluster_id,node_id}` | gauge | current slot ID |
| `bloc_slot_started_total{cluster_id,node_id}` | counter | started slots |
| `bloc_slot_completed_total{cluster_id,node_id}` | counter | completed slots |
| `bloc_slot_failed_total{cluster_id,node_id,reason}` | counter | bounded failure reasons |
| `bloc_slot_result_available{cluster_id,node_id}` | gauge | result availability |
| `bloc_slot_stage_duration_seconds{cluster_id,node_id,stage}` | histogram | slot-stage durations |
| `bloc_slot_selected_transactions{cluster_id,node_id}` | gauge | selected transaction count |
| `bloc_slot_selected_gas{cluster_id,node_id}` | gauge | selected gas |
| `bloc_protocol_messages_total{cluster_id,node_id,direction,kind}` | counter | protocol messages |
| `bloc_protocol_message_bytes_total{cluster_id,node_id,direction,kind}` | counter | protocol bytes |
| `bloc_protocol_envelopes_rejected_total{cluster_id,node_id,direction,reason}` | counter | envelope rejections |
| `bloc_decryption_shares_accepted_total{cluster_id,node_id}` | counter | admitted shares |
| `bloc_decryption_shares_rejected_total{cluster_id,node_id,reason}` | counter | rejected shares |
| `bloc_decryption_share_subset_attempts_total{cluster_id,node_id}` | counter | one per combined sub-batch since decision 0040; earlier, recovery attempts |
| `bloc_http_requests_total{cluster_id,node_id,method,handler,code}` | counter | normalized HTTP requests |
| `bloc_http_request_duration_seconds{cluster_id,node_id,method,handler,code}` | histogram | HTTP latency |

Labels must not contain slot IDs, batch IDs, transaction hashes, raw URLs, peer
IDs, or free-form errors. Grafana quantiles query histogram buckets, for example:

```promql
histogram_quantile(
  0.95,
  sum by (le) (rate(bloc_slot_stage_duration_seconds_bucket{stage="total"}[5m]))
)
```

Evaluator CSV/JSON retains microsecond columns for offline analysis.

## Compose And Encrypted-Corpus Acceptance

Operational commands live in
[deploy/docker-compose/README.md](../deploy/docker-compose/README.md).

The standard rehearsal requires four healthy sidecars, four Prometheus targets
up, successful cross-node-consistent evaluator output, and chart-compatible
artifacts. Compose latency remains diagnostic.

Encrypted-corpus acceptance additionally requires:

- materialized Ethereum hashes match target corpus transactions;
- inclusion-list responses expose signed placeholders for the requested slot and
  target metadata without exposing raw target bytes; and
- evaluator manifests record `tx_source=mock-encrypted-corpus`, exact
  requested/received counts, and public/plaintext/encrypted prefix identities.

## VM/EC2 Evidence Acceptance

Operational procedures, IAM constraints, and cleanup commands live in
[deploy/ec2/README.md](../deploy/ec2/README.md).

Every accepted VM/EC2 phase requires:

- one sidecar per independent operator machine and a separate controller;
- a committed source SHA and one recorded image/binary identity;
- every measured run `success=true` and `consistent=true`;
- finalized per-node metrics and expected selected-ciphertext counts;
- all Prometheus targets up;
- recorded environment, node count, threshold, batch size, endpoint mode, and
  region/AZ placement;
- operator secrets excluded from artifacts; and
- authenticated absence of all scoped resources after teardown.

### Accepted M3 Three-Region Baseline

Source `8de4af179465f9cd77920eacdcca163ca5cef01d` completed the canonical
`n=4/n=7`, batch `8/32/128`, five-warmup/thirty-measurement matrix across
`us-east-1`, `eu-west-1`, and `eu-central-1` on `t3.small`.

Acceptance retained exactly 180 measured slots and 990 finalized measured node
rows, all successful and consistent; requested selected-ciphertext counts; one
image digest; correct `2/1/1` and `3/2/2` placements; complete pre/post
five-attempt ordered-pair health matrices; all Prometheus targets up; no
restart/OOM evidence; and authenticated empty cleanup after 40- and 43-resource
Terraform destroys.

The four-stage report adds to `total_slot_us` within 20 microseconds:

1. Proposal: `proposal_preparation_us`.
2. ACS: `acs_us`.
3. Merge + Plan: `merge_plan_us`.
4. Decryption + Materialization: `threshold_wait_us + combine_us + materialization_us`.

The accepted artifact root is
`results/ec2/m3-three-region-synthetic-accepted-20260718-1/`. It supports scoped
p50/p95 latency, pairwise-network, stage, and critical-node-region claims. A
matched current-build same-region control is required before causal topology
claims.

The retained pairwise network fields need precise interpretation. Each attempt
launched a new plain-HTTP `curl` process and requested `/healthz` with no request
body. A ready n4 node returned a 26-byte JSON body plus ordinary HTTP headers.
`avg_connect_ms` is the TCP-connect duration and is the closest retained RTT
approximation; `avg_total_ms` includes both the TCP handshake and the subsequent
HTTP request/response, so it is approximately two RTTs for these tiny probes.
Pre-phase p50 connect/total values were `0.182/0.644 ms` intra-region,
`20.135/40.534 ms` Ireland--Frankfurt, `69.133/138.483 ms` US--Ireland, and
`91.554/183.329 ms` US--Frankfurt. These health checks establish connectivity
and small-message path delay. They do not measure throughput or the transfer
time of 50--202 KiB RBC shards/proposals, and must not be described as an RBC
payload benchmark.

## BTE Benchmarks

```sh
cd bte/btd-impl-main
go test ./be -run '^$' -bench '^BenchmarkHybridFullPath' -benchtime=1x
```

Cluster-facing benchmarks exercise the deterministic sub-batched path used by
`bloc-node`. The inherited root benchmarks compare normal, `sqrt(B)`,
`2*sqrt(B)`, and parallel combination. Treat those comparisons as cryptographic
overhead evidence, not M1 slot-latency evidence.

Detailed tests, fuzz entry points, and benchmark interpretation are in
[bte/btd-impl-main/TESTING.md](../bte/btd-impl-main/TESTING.md).

## `hbbft` Bench And Simulation

```sh
cd sbc/hbbft
go test ./...
go run simulation/main.go
go run bench/main.go
```

The module tests cover ordinary and mixed-root RBC behavior, post-decode Merkle
commitment verification, BBA, ACS, queue, and slot-adapter behavior. They do not
establish the missing equivocation, future-message, or cryptographic-common-coin
properties.

## Campaign Runner Portability

```sh
bash scripts/test-campaign-runners.sh
```

Run this after changing a runner or structured-artifact helper. It validates Bash
syntax, Python fixtures, CLI behavior, paths containing spaces, UTF-8 output, and
all eight side-effect-free `--validate-only` paths on macOS Bash 3.2 and Linux
Bash 5. Terraform formatting/validation remains a separate gate.

The migrated Bash runners have produced the accepted M3 three-region evidence;
they are no longer awaiting their first real EC2 pilot.

## Research-Question-Oriented Validation

The evaluated system begins with mempool inclusion-list collection and ends when
the distributed BLOC sidecars publish the same deterministic ordered plaintext
transaction set. Builder API adaptation, execution payload construction,
DVT/SSV signing, and block publication are not part of any measured interval.

### Final Thesis Latency Set

Decision 0046 replaces the planned 1,000-attempt matrix with one set of 39
launches, printed by `deploy/ec2/plan-final-thesis-matrix.sh`:

| Phase | Layout | Batches | Attempts per launch | Launches per n |
|---|---|---|---:|---:|
| `thesis-matrix` | US East, Ireland, Frankfurt | 8, 32, 128 (one deployment); 512 | 100 | 3 + 3 |
| `thesis-tail` | US East, Ireland, Frankfurt | 32, 128 | 350 | 2 |
| `thesis-regions` | one zone; US East, Frankfurt, Tokyo | 32, 128 | 100 | 1 + 1 |
| `thesis-faults` | US East, Ireland, Frankfurt | 128 | 100 | 3 (one per fault) |

Each launch adds ten warm-up slots per batch and runs in ten blocks.
Rules for reporting:

- Pool the launches of a main cell: 300 attempts for batches 8 and 512, and
  1,000 for batches 32 and 128. Report each launch's median beside the pooled
  value. Report p99 only for the 1,000-attempt cells.
- Pooled attempts are not independent across launches. Resample whole launches
  and then attempts within them when giving confidence intervals.
- Keep region and fault runs separate from the main cells. Each has one launch,
  so report median and p95 only.
- Total latency includes the slowest operator, whether honest or faulty.
- With `omit-proposal`, an accepted empty list leaves its quota unused. A slot
  may then select fewer than 128 transactions, down to 86, 78, and 76 for n4,
  n7, and n10. Report the selected count with the latency. Every other run must
  select the full batch.
- `fault-evidence.json` records the fault argument of every running operator.
  The validator requires it on exactly the last `f` operators.
- Retry a failed launch under the same ID with `-r2`, `-r3`, and so on. Keep
  the failed one. The set fails if a planned run has two complete launches.

Two launches may run at the same time when the vCPU limits allow it. Each has
its own instances, networks, keys, Terraform state, and result directory, all
named by its launch ID. Start a pair only if both fit the remaining budget.

After the last launch, accept the whole set:

```sh
bash deploy/ec2/plan-final-thesis-matrix.sh > thesis-plan.json
python3 scripts/lib/campaign_artifacts.py assert-thesis-set \
  --plan thesis-plan.json --results-root results/ec2
```

This repeats every phase check and rejects missing runs, mixed sources, mixed
images, and mixed bundles. Results from before the frozen source stay outside
the set.

#### Slots 12 seconds apart

In the set above, slots follow each other within about a second, except the
first slot of each block, which follows a pause of a few seconds. Over several
regions that first slot is slower (decision 0048). The `thesis-interval` phase
therefore measures slots that start 12 seconds apart, as on Ethereum:

```sh
bash deploy/ec2/plan-final-thesis-matrix.sh --slot-interval > interval-plan.json
```

It has one launch for batches 8, 32, and 128 and one for batch 512 at each n,
with 100 attempts per cell. It uses a later source and its own bundles, so
accept it as its own set with `assert-thesis-set` and never pool it with the
back-to-back set. In the back-to-back set, report slots after a pause
separately, because the block length (10 or 35 attempts) decides how much they
weigh in a pooled p95.

### Shared Final-Campaign Contract

The replacement campaign is frozen at clean source
`cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`, BLOC image
`632783683536.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:a58d8ef4ef5a674ce89341538798b47a422ffdc66d72637d8b3f4351282a2eec`,
and mempool image
`632783683536.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:3c0c147a92d66c89293f9bda89967bded2ae22795bd37de09fa466ca4dbe38aa`.
Final n4/n7 manifests bind `bloc-cluster-v3`, `bte-tx-v2`, and the two
per-cluster BMax-128 corpus artifacts to those identities. Latency collection
and dedicated resource sampling are separate phases. The primary same-AZ
control is `us-east-1a` on `t3.small`; n=10 and batch 512 remain a later
30-observation extension pilot. Final-campaign controllers use a 16 GiB
encrypted, delete-on-termination root volume; operator volumes retain the AMI
default. This storage difference is outside the measured operator set and
retains the complete evaluator evidence alongside controller container layers.

The implemented workflow generates a network-independent BMax-128 identity,
CRS, and private operator files for each node count, encrypts the committed
512-row master corpus offline, and writes a bundle manifest only after checking
every identity, secret, corpus prefix, file checksum, source SHA, and image
reference. Final manifests accept only full private-ECR digest references; a
tag, local-only digest, mismatched source, or cross-bundle identity fails closed.
Topology materialization derives public node and evaluator configuration from
that verified bundle and the Terraform inventory without regenerating keys or
ciphertexts.

`run-same-az-campaign.sh` and `run-three-region-campaign.sh` expose the same
fixed phase contract. `--validate-only` stops before loading any live topology
code. `--execute-live` performs prepare/apply, public materialization, checksum
verified staging, digest/architecture inspection, health gates, measurement,
artifact recovery, destroy, and authenticated absence checks. Cleanup evidence
must cover instances, volumes, VPCs, subnets, security groups, route tables,
key pairs, peering connections, IAM role/profile objects, and empty Terraform
state in every topology region. Cleanup failure invalidates the phase.

Each operator image and the controller evaluator image receive at most three
pull attempts over the existing bounded SSH transport. Every attempt pulls the
same full private-ECR digest reference and repeats the `linux/amd64` and
`RepoDigests` checks. Exhausting any image operation fails immediately and
prevents later hosts or service startup from masking the failure; retries never
permit a tag, alternate registry, rebuild, or image substitution.

Operator service startup and resource-sampler startup are fail-closed per host:
the first failed remote action prevents measurement and a later operator success
cannot overwrite it. Each resource block/batch cell requires a live sampler PID,
canonical header, and four samples before its evaluator job. Shutdown attempts
every operator, waits for process exit, and validates the segment before the next
cell. Resource recovery is mandatory; final-phase acceptance recomputes coverage,
cadence, monotonic counters, restart/OOM state, and summaries from the recovered
segments.

Each evaluator block/batch invocation is a uniquely identified controller-local
job whose directory is claimed atomically before launch. Long-lived evaluator
execution is detached from SSH; the runner uses at most three idempotent start
requests and 180 independent ten-second status polls. Losing a start response or
poll connection cannot launch a duplicate command. Only durable `EXIT:0`
advances the monotonic slot allocator. If PID liveness fails after the initial
exit-file check, the helper rechecks the atomically published `exit.status`
before reporting `LOST`. Missing, ambiguous, lost, nonzero, and exhausted states
invalidate the phase, and retained job state/logs are recovered with the
evaluator artifacts. Recovery uses a 60-second rsync I/O timeout and bounded SSH
transport. It requests operator resource directories only when the phase
sampler is on. Recovery, destroy, and authenticated cleanup events retain their
own status rather than inheriting an earlier measurement failure.

The primary honest-path matrix is:

| Dimension | Values |
|---|---|
| Operators and threshold | `n=4,t=3`; `n=7,t=5` |
| Batch | `8`, `32`, `128` |
| Environment | matched same-region VM; matched three-region VM |
| Sampling | 10 retained warmups; 1,000 measured observations per scenario |
| Scheduling | balanced measurement blocks; scenario order and seed retained |

The VM scale extension adds `n=10,t=7` at batches `8/32/128` and batch `512` at
`n=4/7/10`. Each extension scenario begins with a separate 30-observation pilot.
If the pilot is viable, run 1,000 independent final observations. If it clearly
exceeds the 12-second envelope or fails frequently, retain 100 independent
boundary observations and report that no p99 feasibility claim is made.

Matched VM campaigns use the same source SHA, image digest, instance class,
transaction source and corpus, configuration, warmup policy, and block schedule.
Warmups, failures, inconsistent runs, and timeouts are retained. Successful-run
latency quantiles never hide the attempted-run completion rate.

Headline statistics are Type-7 p50, p95, and p99, maximum, attempted/successful
counts, and the fraction completing consistently within 12 seconds. Quantile
tables include two-sided 95% non-parametric order-statistic confidence
intervals whose one-based ranks are selected from the exact
`Binomial(n, quantile)` CDF. The chart implementation uses pandas linear
interpolation (Type 7) for point estimates and Python `math.comb` for interval
ranks, without SciPy. p99 values and intervals are blank unless the successful,
consistent scenario sample contains at least 1,000 observations; lower-count
artifacts retain p50/p95 compatibility but cannot support a p99 claim.

Evaluator schema `bloc-eval-suite/v3` and its run/node CSVs retain
`measurement_block`, `block_iteration`, schedule seed, planned scenario count,
and the realized run order. Every measured attempt is retained and classified
as completed, failed, or timed out. Attempted, completed, completed consistently
within the deadline, failed, and timed-out counts are reported separately; only
successful, consistent observations enter latency or stage distributions. A
fully retained failed/timeout schedule is complete negative evidence, not an
incomplete artifact.

A scenario supports a positive timing conclusion only when at least 99% of
attempts finish consistently within 12 seconds, empirical p99 is below 12
seconds, and no successful attempt contains divergent outputs. Campaign
acceptance is based on artifact integrity and completeness, not on obtaining a
positive result.

The final VM runners accept only `n=4/7/10` and batches `8/32/128/512`; the
configured/generated `BMax` must be at least the largest requested batch.
`--repetitions` must divide evenly by
`--repetition-blocks`. Stable seeded blocks balance scenario order while making
the order reproducible from the manifest.

#### Accepted Issue #16 n4 Three-Region Latency

Campaign `bloc-ec2-i16-tr-n4-latency-p1` is accepted primary three-region
latency evidence for `n=4,t=3`. It binds frozen source
`cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`, the shared immutable BLOC and
mempool image digests above, the n4 BMax-128 encrypted corpus, four `t3.small`
operators placed 2/1/1 in `us-east-1a`, `eu-west-1a`, and `eu-central-1a`, and
the fixed latency schedule. Each batch retained exactly 1,000 measured attempts
across 10 blocks after 10 warmups; all 3,000 attempts were successful,
consistent, and within 12 seconds.

| Batch | p50 (ms) | p95 (ms) | p99 (ms) | p99 95% order-statistic CI (ms) | Maximum (ms) |
|---:|---:|---:|---:|---:|---:|
| 8 | 299.452 | 323.761 | 539.382 | 462.668--682.491 | 823.162 |
| 32 | 517.925 | 627.276 | 1,039.952 | 894.720--1,311.271 | 1,441.935 |
| 128 | 2,016.202 | 2,238.784 | 3,131.810 | 3,045.863--3,416.407 | 4,404.565 |

The original post-destroy cleanup event failed only while serializing valid
per-region JSON: Bash appended an extra closing brace before `jq --argjson`.
The regression-first adapter correction does not change source, images,
configuration, corpus, measurement, or protocol semantics. A fresh
authenticated replay found empty regional EC2/network/key categories, empty IAM
role/profile categories, and empty Terraform state. Final cleanup and phase
validators pass; the accepted manifest is complete, while the lifecycle retains
both the original failure and successful replay events. No live measurement was
rerun.

#### Accepted Issue #16 n7 Three-Region Latency

Campaign `bloc-ec2-i16-tr-n7-latency-p1` is accepted primary three-region
latency evidence for `n=7,t=5`. It binds frozen source
`cf36eb06bea12eb3b0fcfdfaf94a349c2dbe784f`, the same immutable BLOC and
mempool image digests as the accepted n4 campaign, the n7 BMax-128 encrypted
corpus, seven `t3.small` operators placed 3/2/2 in `us-east-1a`,
`eu-west-1a`, and `eu-central-1a`, and the fixed sampler-off latency schedule.
Each batch retained exactly 1,000 measured attempts, split as 100 attempts in
each of 10 balanced blocks after 10 warmups. All 3,000 attempts were successful,
consistent, and within 12 seconds; all 30 durable controller jobs exited zero.

| Batch | p50 (ms) | p95 (ms) | p99 (ms) | p99 95% order-statistic CI (ms) | Maximum (ms) |
|---:|---:|---:|---:|---:|---:|
| 8 | 366.012 | 457.844 | 654.747 | 608.808--798.036 | 959.149 |
| 32 | 745.101 | 876.041 | 1,384.713 | 1,246.767--1,650.390 | 2,033.775 |
| 128 | 2,183.349 | 2,954.622 | 3,800.734 | 3,654.752--4,233.361 | 5,427.838 |

The repository's Type-7/order-statistic implementation reports every cell as
p99-eligible. Every empirical p99 is below the 12-second boundary, and every
attempt completed successfully and consistently, so all three cells satisfy the
positive timing conclusion gate. The final manifest is complete; lifecycle
events record successful measurement, recovery, destroy of all 42 Terraform
resources, regional key deletion, and authenticated cleanup verification. Both
final phase and cleanup validators pass. The retained cleanup artifact and a
separate direct API audit find no scoped instances, volumes, VPCs, subnets,
security groups, route tables, key pairs, active peering connections, IAM
roles/profiles, or Terraform resources.

Together, the accepted n4 and n7 campaigns complete issue #16's explicitly
amended latency-only scope. Resource collection remains paused under issue #15;
the scale extension and economic analysis are deferred and are not implied by
this acceptance.

#### Local Distributed-Campaign Preflight

Issue #8 runs the final VM configuration space locally without producing a
performance dataset. Its primary matrix is `n=4/7`, batches `8/32/128`, with 1
warmup and 1 measured observation per cell. Its unique extension matrix is
`n=10`, batches `8/32/128`, plus batch `512` at `n=4/7/10`, with 1 warmup and 3
measured observations per cell. Every primary measurement must be successful,
cross-node consistent, within 12 seconds, and artifact-valid. Every extension
measurement must terminate consistently with a complete retained outcome; a
deadline miss alone does not fail the preflight.

The preflight validates startup/teardown, attempt retention and classification,
cross-node consistency, timing additivity, release-candidate provenance, schema
completeness, and chart-loader compatibility. It binds the exact source, image,
corpus, configuration, seed, and schema in a manifest below
`results/local/distributed-preflight-2bc8efc/`, which must state
`classification=validation-only` and `performance_claims_allowed=false`. Do not
collect local CPU, memory, or network evidence. Do not report local quantiles,
throughput, scaling, topology, resource, or local-versus-VM comparisons.

### RQ1: Sidecar Timing Feasibility

Question: can the distributed sidecar produce a common deterministic plaintext
transaction set within an Ethereum-slot-compatible time budget?

Measure critical-path latency from the slot trigger until the slowest correct
node publishes its result, commit-to-plaintext latency, every existing protocol
stage, deadline completion, and cross-node consistency. Report matched
same-region and three-region VM results separately and express latency as both
milliseconds and a fraction of the 12-second slot. Local preflight output is
not RQ1 performance evidence.

The answer applies only to the BLOC sidecar. It does not establish complete
block building, signing, publication, or execution-client feasibility.

### RQ2: Coordination And Cryptographic Overhead

Question: what latency, communication, throughput, and resource overhead do
distributed sidecar coordination and BTE introduce?

For every VM primary scenario record proposal, ACS, merge/planning, share
generation, threshold wait, combine, and materialization time; ACS/share message
and byte counts; CPU seconds; peak resident memory; selected work; and derived
transactions per second. Stage totals and merge/plan substages must satisfy their
documented additivity tolerances.

Benchmark client encryption, ciphertext expansion, share generation,
reconstruction, allocations, and normal/`sqrt(B)`/`2*sqrt(B)`/parallel BTE
variants. Use a benchmark-only plaintext/raw-submission control for relative
client overhead. Do not add a second production protocol mode solely to create a
baseline.

The answer identifies dominant stages, computational versus network effects,
and how overhead changes with batch, operator count, threshold, topology, and
BTE optimization from VM evidence. It does not include DVT threshold-signing
overhead or local preflight performance statistics.

### RQ3: Faults And Adversarial Behavior

Question: how robust is the sidecar under operator faults and adversarial
behavior?

The experimental fault model is `n=3f+1`, `t=2f+1`: `n=4,f=1,t=3` and
`n=7,f=2,t=5`, with selected `n=10,f=3,t=7` threshold confirmation. Run 30
measured repetitions for operational proposal omission, target omission by
faulty operators, share withholding/corruption, and bounded delay. Use
deterministic tests and reordered-delivery simulations for mixed RBC roots,
equivocation, malformed encodings/proofs, wrong slot or cluster scope,
commitment mismatch, conflicting shares, and future/conflicting BBA messages.

Within-bound liveness scenarios must complete with identical outputs at all
correct nodes. A target present in every correct proposal must survive up to
`f` faulty omissions. Up to `f` withheld shares must reconstruct. A
threshold-breaking case may fail, but it must publish a bounded durable failure
and never an inconsistent success. Malformed inputs must be rejected or fail the
slot without producing divergent accepted output.

Experiments demonstrate only exercised behavior. Pending-plaintext secrecy
relies on the BTE construction and state-transition tests; it is not proven by a
campaign. General asynchronous Byzantine liveness is not claimed while the
common coin remains deterministic. Trusted setup remains an explicit prototype
limitation.

### RQ4: Submission And Operational Cost

Question: what incremental submission and operational costs does BLOC impose on
users and sidecar operators?

Use 100 deterministic valid signed transactions in each of the transfer,
128-byte, 256-byte, 1,024-byte, and 4,096-byte payload classes. Measure client
encryption latency, raw transaction bytes, BTE ciphertext bytes,
placeholder/carrier bytes, submission expansion, and a gas-equivalent carrier
estimate. Keep results per class without a weighted or pooled client summary.
The carrier estimate is not reported as paid gas unless a future on-chain path
actually includes it; target execution gas remains outside this off-chain
sidecar measurement.

#### RQ4 Client-Overhead Corpus

The issue #13 corpus is accepted only when its test contract proves:

- exactly 500 valid signed EIP-1559 transactions on development chain 1337;
- unique transaction hashes and recoverable senders;
- exactly 100 rows for each transfer, 128, 256, 1,024, and 4,096-byte target
  calldata class;
- matching JSONL class labels and decoded target sizes; and
- target gas limits at or above the EIP-7623 data-only floor.

Generate local public cluster material and 500 raw client measurements from the
repository root:

```sh
mkdir -p results/issue-13-client-overhead
cd bloc-node
go run ./cmd/bloc-node gen-config \
  --nodes 4 \
  --threshold 3 \
  --bmax 128 \
  --out ../results/issue-13-client-overhead/cluster.json

cd ../mempool-il
go run ./cmd/corpus-report \
  -corpus ../deploy/docker-compose/corpus/client-overhead-targets.jsonl \
  -cluster-config ../results/issue-13-client-overhead/cluster.json \
  -out ../results/issue-13-client-overhead/client_overhead.csv \
  -slot 1 \
  -samples-per-class 100
```

The accepted CSV has one header plus 500 data rows, exactly 100 per class and
500 distinct target hashes. Every client target is measured once; cycling and
weighted or pooled summaries are rejected. The schema is:

```text
class,sample_index,target_hash,raw_bytes,ciphertext_bytes,placeholder_bytes,calldata_bytes,carrier_gas_estimate,encryption_us,submission_serialization_us
```

`encryption_us` times BTE encryption plus canonical ciphertext binary encoding.
Placeholder construction and signing occur after that timer.
`submission_serialization_us` times raw transaction hex encoding and JSON
serialization without network I/O. The two paths use the same signed target
bytes. Ciphertext contents and timings are raw randomized measurements; they
are not expected to repeat exactly.

`carrier_gas_estimate` uses the post-Pectra EIP-7623 data-only floor:

```text
tokens = zero placeholder calldata bytes + 4 * nonzero placeholder calldata bytes
carrier_gas_estimate = 21,000 + 10 * tokens
```

This is not paid gas, a receipt, or an estimate of target execution gas. The
CSV, generated CRS/configuration, and development operator secrets remain under
the ignored `results/issue-13-client-overhead/` root.

#### Full-Protocol Transaction-Size Workload

The separate `deploy/docker-compose/corpus/mock-targets.jsonl` file contains
100 valid signed targets distributed `28/50/12/8/2` across the same five
classes. It is the mock-placeholder input for full-path ACS and BTE evaluation;
it is not the client-overhead sampling frame.

The protocol-workload weighting comes from a mainnet observation at
`2026-07-26T15:01:55Z`. Using full transaction objects returned by
`eth_getBlockByNumber` from `ethereum-rpc.publicnode.com`, the analysis skipped
64 blocks behind the reported head and sampled every twentieth block from
25,617,666 through 25,610,486: 360 blocks, approximately 24 hours, 74,383
transactions, and 55 contract creations.

Input bytes were calculated as `(len(input) - 2) / 2`. Empty input was zero;
contract-creation initcode was retained as payload. For each bin, transaction
share is its transaction count divided by 74,383, and calldata byte share is
its summed input bytes divided by all sampled input bytes:

| Input bytes | Transaction share | Calldata byte share |
|---|---:|---:|
| 0 | 28.408% | 0.000% |
| 1–127 | 43.388% | 5.621% |
| 128–255 | 6.114% | 2.187% |
| 256–1,023 | 11.919% | 12.798% |
| 1,024–4,095 | 7.924% | 29.444% |
| 4,096+ | 2.246% | 49.951% |

The protocol workload maps zero to transfer, 1–255 to 128, 256–1,023 to 256,
1,024–4,095 to 1,024, and 4,096+ to 4,096 bytes. Rounding transaction shares
gives `28/50/12/8/2`. Byte share motivates retaining the rare large classes but
does not set client measurement counts. Treat this as a dated one-day
full-protocol workload approximation, not a universal Ethereum transaction
distribution.

Translate accepted RQ2 measurements into CPU seconds, peak memory, inbound and
outbound bytes, dedicated-cluster hourly cost, and amortized cost per slot and
transaction. Record the provider, region, instance type, pricing date, transfer
assumptions, and formula. Separate dedicated provisioning cost from truly
incremental resource use.

Do not claim proposer profitability, lost MEV, PBS competitiveness, historical
congestion effects, or actual on-chain user fees.

## Milestone Evidence Map

| Milestone | Primary evidence |
|---|---|
| `M0. Current Prototype Baseline` | module tests, demo smoke, documented protocol boundary |
| `M1. Slot Timing and Baseline Latency Evidence` | historical local `eval-suite` baseline |
| `M2. Distributed Deployment-Ready BLOC Sidecar` | Compose rehearsal, Prometheus/Grafana, `eval-remote` |
| `M3. Distributed Sidecar Metrics Collection` | accepted three-region VM/EC2 campaign and raw artifacts |
| `M4. Evaluation Readiness And Prototype Hardening` | correctness blockers, terminal failures, mempool timeout, release-candidate validation and freeze |
| `M5. Performance, Scaling, And Resource Evidence` | validation-only local distributed-campaign preflight; final same-region/three-region VM p99 and resource evidence, BTE/client benchmarks, `n=10`/batch-512 extension |
| `M6. Fault And Adversarial Robustness Evidence` | deterministic adversarial regressions and 30-observation operational fault campaigns |
| `M7. Cost Analysis And Thesis Evidence Synthesis` | user/operator cost model, RQ answer matrix, figures, limitations, checksummed final archive |

M4 is complete and M5 is active; see [STATUS.md](STATUS.md). Granular task
state is tracked in the [BLOC Thesis
Prototype GitHub Project](https://github.com/users/VascoMS/projects/1).

## Review Checklist

- Did validation match the affected module and behavior?
- Did protocol ordering, hashing, identity, or threshold changes receive
  cross-module validation?
- If a command or acceptance rule changed, was its canonical owner updated?
- Are failed or inconsistent observations retained and excluded from accepted
  summaries?
- Was `STATUS.md` reviewed for milestone, blocker, evidence, baseline, and
  next-action changes?
- Does the handoff state whether status required an update?
