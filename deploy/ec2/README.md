# VM/EC2 Deployment And Campaign Runbook

This runbook owns VM/EC2 operation for the BLOC prototype: manual deployment,
the A1 pilot, same-AZ and cross-AZ matrices, the three-region campaign, Merge +
Plan attribution, IAM prerequisites, and cleanup. Evidence meaning and acceptance
criteria remain canonical in [docs/VALIDATION.md](../../docs/VALIDATION.md).
For result naming, raw-root immutability, private bundles, and the cross-worktree
catalog, use [docs/WORKFLOWS.md](../../docs/WORKFLOWS.md#experiment-and-result-naming).
Runner-created `results/ec2/<experiment-id>/` directories remain the exact raw
attempt roots; a comparison report groups distinct arms without relocating them.

AWS commands can allocate billable resources. Run real applies only with explicit
authorization. All maintained campaign entry points are Bash 3.2-compatible and
provide a side-effect-free `--validate-only` mode.

## Prerequisites

- Bash 3.2 or newer, AWS CLI, Terraform, Docker, OpenSSH/SCP, Python 3, and `jq`
- an authenticated AWS profile with the scoped EC2, VPC, ECR, IAM, and regional
  permissions required by the chosen runner
- Docker access from the same terminal
- a clean committed source tree for evidence campaigns that enforce source
  freezing

Verify Docker before provisioning:

```sh
docker version --format '{{.Server.Version}}'
```

Validate all campaign runner interfaces without allocating resources:

```sh
bash scripts/test-campaign-runners.sh
```

Individual runners also accept `--validate-only`.

## Deployment Model

Each operator EC2 host runs exactly one `bloc-node` container from
`operator-compose.yaml` plus one local immutable-corpus `mempool-il` container.
A separate controller host runs Prometheus/Grafana from
`controller-compose.yaml` and executes `eval-remote`.

Generated configuration separates:

- shared public cluster JSON and CRS, copied to every operator;
- one `secrets.ec2/operator-<id>.json` file per operator, installed only on that
  operator as `/etc/bloc/operator.json` with mode `0600`; and
- the controller's remote-evaluator configuration, which never receives
  operator secrets.

Never commit secret files or include them in experiment artifacts.

The issue #15 final runner validates or executes one topology, phase, and node
count at a time. Validation never sources the live adapter and therefore cannot
invoke AWS, Terraform lifecycle commands, Docker, SSH, SCP, or rsync:

```sh
bash deploy/ec2/run-same-az-campaign.sh \
  --phase readiness-pilot \
  --bundle-root <private-n4-bundle> --node-count 4 \
  --source-sha <replacement-source-sha> \
  --bloc-image <account>.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:<digest> \
  --mempool-image <account>.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:<digest> \
  --experiment-id bloc-ec2-i15-sa-n4-p1 \
  --admin-cidr <controller-public-ip>/32 --aws-profile <profile> \
  --validate-only
```

Replace only `--validate-only` with `--execute-live` after separate authorization.
`run-three-region-campaign.sh` has the same interface. The same-AZ adapter fixes
all `t3.small` hosts in `us-east-1a`; the three-region adapter keeps the
controller in `us-east-1` and maps operator `id % 3` to `us-east-1`,
`eu-west-1`, and `eu-central-1` through three peerings and six routes.
Both final adapters give only the controller a 16 GiB encrypted root volume so
the full retained n7 evidence set fits alongside the OS and container layers;
operator root volumes retain the AMI default. Every root volume is deleted with
its instance.

Issue #23 ACS diagnostics use the same shared lifecycle with one explicit trace
schema. These exact commands validate the matched same-AZ and three-region
interfaces without sourcing a live adapter or allocating resources:

```sh
bash deploy/ec2/run-same-az-campaign.sh \
  --phase latency \
  --bundle-root <private-n4-bundle> --node-count 4 \
  --source-sha <replacement-source-sha> \
  --bloc-image <account>.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:<digest> \
  --mempool-image <account>.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:<digest> \
  --experiment-id bloc-acs-sa-n4 \
  --admin-cidr <controller-public-ip>/32 --aws-profile <profile> \
  --acs-trace-schema bloc-acs-trace/v1 \
  --validate-only

bash deploy/ec2/run-three-region-campaign.sh \
  --phase latency \
  --bundle-root <private-n4-bundle> --node-count 4 \
  --source-sha <replacement-source-sha> \
  --bloc-image <account>.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:<digest> \
  --mempool-image <account>.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:<digest> \
  --experiment-id bloc-acs-3r-n4 \
  --admin-cidr <controller-public-ip>/32 --aws-profile <profile> \
  --acs-trace-schema bloc-acs-trace/v1 \
  --validate-only
```

The trace schema enables bounded ACS tracing in generated operator configs and
requires every recovered evaluator root to contain a matching manifest,
`node_measurements.csv`, and `acs_trace.jsonl`. The diagnostic latency contract
uses 5 warmups, 30 measured attempts, and 3 balanced blocks per batch with the
resource sampler off. Historical campaigns without `acs_trace_schema` remain
valid and do not require trace artifacts. Live execution still requires the
separate authorization described above.

Issue #23 phase 1 compares fresh and persistent logical envelope streams under
trace v2. It requires four separate immutable n4 latency runs from the same
source, images, bundle, batches, seed, warmups, measurements, and block
schedule: same-AZ fresh, same-AZ persistent, three-region fresh, then
three-region persistent. Never switch an existing deployment in place. The
first invalid artifact or unproven cleanup stops the sequence. Resolve
`--bundle-root` to an absolute path before both validation and live execution;
the lifecycle verifier runs from the `bloc-node` module directory.

Use the matching topology wrapper and one of these mode/ID pairs with the same
common arguments shown above:

```sh
# Same AZ
--experiment-id bloc-ec2-i23-p1-sa-fr-c3 --stream-mode fresh \
  --acs-trace-schema bloc-acs-trace/v2
--experiment-id bloc-ec2-i23-p1-sa-ps-c3 --stream-mode persistent \
  --acs-trace-schema bloc-acs-trace/v2

# Three regions
--experiment-id bloc-ec2-i23-p1-tr-fr-c3 --stream-mode fresh \
  --acs-trace-schema bloc-acs-trace/v2
--experiment-id bloc-ec2-i23-p1-tr-ps-c3 --stream-mode persistent \
  --acs-trace-schema bloc-acs-trace/v2
```

`--stream-mode` defaults to `fresh` for historical contracts. Persistent mode
is accepted with `bloc-acs-trace/v2` for the historical fresh/persistent
experiment and with `bloc-acs-trace/v3` when it is the matched control for
`persistent-lanes`. Lane mode requires v3 only when ACS tracing is enabled;
issue #30's headline M5 candidate explicitly uses trace-off
`persistent-lanes`. Materialization and final acceptance require exact mode
agreement across the public cluster config, remote evaluator config, phase
manifest, evaluator manifests, and retained run/node rows even when tracing is
off. Phase v2/v3 validation additionally reconciles encode, queue-wait,
stream-open, write, finalization, and stream open/reuse aggregates. The
diagnostic comparison surface is p50/p95/max ACS and milestone/transport
phases; 30 observations do not support p99.

Issue #26's matched lane diagnostic uses two separate n4 three-region latency
deployments from one committed source, image pair, bundle, schedule, and seed.
Use these mode/ID pairs with the common three-region arguments above:

```sh
--experiment-id bloc-ec2-i26-tr-ps-v3-p1 --stream-mode persistent \
  --acs-trace-schema bloc-acs-trace/v3
--experiment-id bloc-ec2-i26-tr-ln-v3-p1 --stream-mode persistent-lanes \
  --acs-trace-schema bloc-acs-trace/v3
```

The v3 validator additionally requires every recovered transport trace to be
sealed and finalized, with each subtype satisfying
`scheduled_count = terminal_count = send_count + send_failure_count`. Run the
control first, prove final artifacts and authenticated cleanup, and only then
launch treatment. The fixed trace diagnostic contract supplies five warmups,
30 measured attempts, and three balanced blocks for every batch.

Evaluator invocations do not remain attached to a long-lived SSH session. The
runner stages `run-final-remote-job.sh` on the controller, atomically claims one
job identity per block/batch/first-slot tuple, starts that job at most once, and
polls its durable status every three seconds through short reconnectable SSH
calls. A repeated start
only observes the existing identity. Missing, ambiguous, lost, nonzero, or
poll-exhausted jobs fail closed and are never automatically re-executed.
The runner prepares all hosts at the same time: staging, image pulls, service
startup, health checks, and log recovery each run on every operator in parallel
and fail the phase if any operator fails.
When PID liveness fails after the initial exit-file check, status rechecks the
atomically published exit file before declaring the job lost.
Controller job commands, stdout, stderr, PID, and exit status are recovered
alongside evaluator artifacts. Recovery transfers use a 60-second rsync I/O
timeout plus the same bounded SSH connection/server-alive settings as ordinary
control calls. Latency and readiness phases do not request resource-sampler
directories because their sampler is off; resource phases recover them.
Recovery, destroy, and cleanup-verification lifecycle events report their own
outcomes even when an earlier measurement has already invalidated the phase.

Both adapters use two pre-existing private ECR repositories in `us-east-1`.
Instances receive repository-scoped pull access only. They pull and inspect the
exact digest and `linux/amd64` architecture before services start; the runner
never builds, tags, pushes, or substitutes an image. Each exact image operation
receives at most three attempts over bounded SSH, and every attempt repeats the
digest and architecture checks. Exhaustion on any operator or controller stops
the phase before services start. Each operator receives the same encrypted
corpus and only its own mode-0600 secret.

The fixed phases are `readiness-pilot` (n4 only: 1 warmup, 3 attempts, sampler
off), `latency` (n4/n7: 10 warmups, 1,000 attempts, 10 blocks, sampler off), and
`resource` (n4/n7: 0 warmups, 1,000 attempts, 10 blocks, sampler on). All use
batches 8/32/128, seed 20260621, and the 12-second boundary. Issue #30 adds
single-batch extension phases for n10 at batches 8/32/128 and batch 512 at
n4/n7/n10:

- `extension-pilot`: 5 warmups, 30 attempts, 3 blocks;
- `extension-full`: 10 warmups, 1,000 attempts, 10 blocks; and
- `extension-boundary`: 10 warmups, 100 attempts, 10 blocks.

Pass the unique batch with `--batch-size`. Batches through 128 require an exact
BMax-128 bundle; batch 512 requires an exact BMax-512 bundle. Extension phases
require trace-off `persistent-lanes` and always keep the resource sampler off.
Issue #33 preserves that stream/RBC contract and changes only the new B=512
bundles to `max_combine_workers=2`. Its preliminary campaign consists of three
independent 30-observation three-region cells at `(n,t)=(4,3),(7,5),(10,7)`;
one cell's performance boundary does not suppress either later committee.
Accepted BMax-128 pilots are not rerun.
The lifecycle passes the bundle's validated BMax to operator Compose as
`MEMPOOL_MAX_ITEMS`; Compose has no independent default. Before measurement,
the health gate requests exactly that many corpus entries and requires the
provider to return the full count. This prevents a BMax-512 evaluator from
silently running against a 128-item mempool cap.
An explicit
`bloc-acs-trace/v1`, `bloc-acs-trace/v2`, or approved n4 three-region
`bloc-acs-trace/v3` latency diagnostic is the narrow
exception: it uses the 5-warmup/30-attempt/3-block contract above and does not
run a resource phase.

Generate the deterministic 12-cell three-region deployment plan before
resolving bundle paths or proposing any live phase:

```sh
bash deploy/ec2/plan-final-scaling-matrix.sh > /tmp/bloc-m5-matrix.json
jq '.cells | length' /tmp/bloc-m5-matrix.json
```

The planner has no cloud side effects. It records the selected trace-off
`persistent-lanes`/broadcast-ECHO configuration and assigns every three-region
committee and batch tuple its exact threshold, BMax, primary or extension
classification, and permitted pilot/full/boundary schedules.
It also records the expected n10 instance and per-region vCPU footprint used by
the live quota preflight.

For example, validate one extension cell without loading lifecycle tools or
calling AWS:

```sh
bash deploy/ec2/run-three-region-campaign.sh \
  --phase extension-pilot --batch-size 512 \
  --bundle-root <absolute-n10-bmax512-bundle> --node-count 10 \
  --source-sha <40-char-source> \
  --bloc-image <private-ecr-bloc-image@sha256:digest> \
  --mempool-image <private-ecr-mempool-image@sha256:digest> \
  --experiment-id bloc-ec2-i33-tr-n10-b512-p1 \
  --admin-cidr <controller-public-ip>/32 --aws-profile <profile> \
  --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
```

The runner requires worker count two to agree across the B=512 bundle manifest,
cluster identity, frozen inputs, generated public config, evaluator config,
scenario manifests, and retained run/node rows. Omission-to-one compatibility is
reserved for accepted historical inputs. Before building or publishing a new
image, complete the source review gate: normal/race suites, focused concurrency
tests, campaign contracts, local n4/n7/n10 B=512 smokes, both Terraform
validations, and a clean branch review. Image publication and live execution
remain separate external mutations.

Issue #35's immutable bounded ciphertext-decode worker-two result
(`b512-workers-1-2-4-8-20260927`, source `b8d37043fd961f02771032da03457cfe823a5dcf`)
is a retained local gate, not an EC2 result. It passed its 30×12 benchmark and control/candidate
smokes with no failed decision gates, but allocated no AWS resources. Any EC2
phase using `max_decode_workers=2` requires a separately authorized source,
bundle/identity/evaluator provenance review and the normal image-publication,
cost, lifecycle, and cleanup gates; the local 90-second startup harness does
not alter this runbook's 12-second deadline. The pre-hardening 20260925 result
and nonzero sandbox EPERM attempt are diagnostics, never EC2 inputs.

Issue #36 authorizes only a preliminary n4/B=512 three-region comparison on
`c8i.xlarge` operators and the existing `t3.small` controller. Its two
independent `extension-pilot` arms use matched combine/decode worker pairs
`2/2` and `4/4`, 5 warmups and 30 measured attempts each. Pass
`--operator-instance-type c8i.xlarge` with the matching
`--max-combine-workers` and `--max-decode-workers` values. At the frozen issue
#36 source, the runner and artifact validator rejected other C8i shapes;
issue #39 extends the current contract while retaining the earlier evidence.
Generate separate verified BMax-512 bundle manifests from the same
CRS, shares, and encrypted corpus, with only the worker limits changed. The
operator inventory and phase manifest must record the C8i shape. Each arm
requires its own unique experiment ID and authenticated empty-resource cleanup
before the next arm. These 30-observation cells are preliminary and cannot
support p99 or be pooled with earlier T3 results.
The first issue #36 `2/2` launch was rejected because the account was on the
Free plan and `c8i.xlarge` was ineligible. Its partial topology was destroyed
and cleanup verified; no measured slots exist. AWS reported the account as
`PAID`/`ACTIVE` on 2026-09-27, and the user resumed the pilot.
The next `2/2` attempt created the C8i topology but failed before measurement
because the `bloc-node` materializer still required `t3.small` operators.
All 39 Terraform resources were destroyed and cleanup verified. The
materializer now accepts the exact n4/BMax-512 C8i pilot shape; both bundles
passed offline materialization against the saved live inventory. The next
`2/2` retry reached healthy services but the evaluator rejected an unsupported
`--max-decode-workers` runner argument before measurement. Its 39 resources
were destroyed and cleanup verified. The runner now relies on worker
provenance in `remote-eval.json`. The clean-source retry `w2-p4` and matched
`w4-p1` arm then completed 30/30 successful, consistent, deadline-met measured
slots each. Both retained phase and cleanup validators passed, 39 Terraform
resources per arm were destroyed, and fresh regional/IAM absence audits passed.
Their provider-cache-free artifacts and checksum manifests are retained under
`results/ec2/bloc-ec2-i36-tr-n4-b512-w2-p4/` and
`results/ec2/bloc-ec2-i36-tr-n4-b512-w4-p1/`. These preliminary n4 C8i
results do not authorize a larger sweep or a p99 claim.

Issue #37 separately authorizes the same B=512 matched `2/2` and `4/4`
three-region `c8i.xlarge` pilot shape at n7/t5. Use separate verified n7
bundles and experiment IDs while retaining the same private CRS, shares,
encrypted corpus, source/image pair, five warmups, 30 measured slots in three
blocks, and 12-second deadline. Confirm the seven-operator regional footprint
and live quotas before launch, and prove authenticated cleanup before the
second arm. n10, full-size runs, and p99 remain outside this pilot.
The clean-source `w2-p1` and `w4-p1` arms completed 30/30 successful,
consistent, deadline-met measured slots each. Their total-slot p50s were
`3636.662 ms` and `3175.069 ms`. The retained phase and cleanup validators,
fresh regional/IAM absence checks, empty Terraform states, and both 339-entry
checksum manifests passed; Terraform destroyed 42 resources per arm. The
provider-cache-free artifacts are
`results/ec2/bloc-ec2-i37-tr-n7-b512-w2-p1/` and
`results/ec2/bloc-ec2-i37-tr-n7-b512-w4-p1/`. These preliminary n7 results
do not authorize an n10 or full-size continuation.

Issue #39 extends only the three-region trace-off `persistent-lanes` path to
`c8i.xlarge` at matched workers `2/2` or `4/4` and `c8i.2xlarge` at `4/4` or
`8/8`; the controller remains `t3.small`. It admits n4/n7/n10 and B8/32/128/512.
For the final B8/32/128 group, use `--phase latency` and an exact BMax-128
bundle; this yields 1,000 measured attempts per batch in one deployment.
For B512, use `--phase extension-full --batch-size 512` and an exact BMax-512
bundle. Both full phases have 10 warmups per batch and 10 balanced blocks.
Use `extension-pilot` for each n10/B512 sizing arm: xlarge `4/4`, 2xlarge
`4/4`, then 2xlarge `8/8`. Each arm needs its own verified bundle, experiment
ID, 30 measured attempts, phase/checksum validation, and authenticated empty
cleanup before the next. Keep source, images, CRS, secrets, corpus, seed,
deadline, and mode fixed across matched arms. A valid B8 `8/8` run can report
six effective combine workers because only six Opt-2 sub-batches exist for
the distinct-index eight-transaction corpus.

The n10 xlarge fleet needs 18/12/12 Standard On-Demand vCPUs and the n10
2xlarge fleet needs 34/24/24 in `us-east-1`/`eu-west-1`/`eu-central-1`,
including the controller. The repository deployer policy scopes the quota
request to EC2 Standard On-Demand vCPUs and service-linked-role creation to
`AWSServiceRoleForServiceQuotas` with
`iam:AWSServiceName=servicequotas.amazonaws.com`. After both actions were
applied live, AWS accepted 40/32/32 vCPU increase requests on 2026-10-03.
On 2026-10-06 the applied quotas reached 40/32/32, the fixed zones offered
both C8i sizes, and the exact ECR images were present. The three n10/B512
sizing arms then completed sequentially with 30/30 valid attempts and verified
cleanup each. Total-slot p50 was 3296.57 ms on xlarge 4/4, 2565.45 ms on
2xlarge 4/4, and 2300.47 ms on 2xlarge 8/8. The selected final-matrix
setting is `c8i.2xlarge` with matched 8/8 workers; the 30-observation pilot
does not support p99. Exact retained roots and checksums are recorded in
`results/analysis/i39-c8i-matrix-20261006/PILOT.md` and `docs/VALIDATION.md`.
Before any `latency` or `extension-full` phase, run each of the 12 matrix
cells as a separate `extension-pilot --batch-size 8|32|128|512` arm with the
selected 2xlarge 8/8 setting. The pilot phase retains five warmups and 30
measured attempts in three blocks for one batch. Use the exact BMax128 bundle
for batches 8/32/128 and BMax512 for 512. Validate all 12 phase artifacts,
checksums, effective workers, and authenticated cleanup before proceeding to
the 1,000-observation matrix. The prematurely launched n4 full phase was
stopped before measurement and retained only as an invalid diagnostic with
verified cleanup; see `docs/VALIDATION.md`.
Before each live arm, verify approved quota, fixed-zone offerings, running/pending
occupancy, image digests, a phase cost ceiling, and exact
`--validate-only` output. The runner's validate-only mode makes no AWS calls.
Historical T3 and issue #36/#37 C8i rows remain separate.

The 12 required 30-attempt gate cells completed on 2026-10-06–07: all
360/360 measured attempts passed consistency and deadline checks. B8 used six
effective combine workers under its six Opt-2 sub-batches; the other nine
cells used eight. Each distinct deployment passed final-phase and checksum
validation, full destroy, independent authenticated regional/IAM absence,
and empty Terraform state. Raw roots, checksum-manifest hashes, descriptive
latency, and phase means are in the ignored
`results/analysis/i39-c8i-matrix-20261006/GATE.md`. Continue with the six
separate 1,000-observation full phases under the same frozen source, images,
bundles, 2xlarge 8/8 setting, and $60 gross campaign stop ceiling; verify
cleanup before every subsequent phase. Gate rows do not support p99.
The user deferred the full campaign after the first n4 B8/32/128 phase had
begun measuring. Attempt `bloc-ec2-i39-tr-n4-b8to128-2xl-w8-f2` was stopped
before completion and has no retained measurement files. It is an invalid
diagnostic with verified manual destroy, three deleted temporary keys,
independent authenticated AWS absence, empty Terraform state, and a sealed
22-file checksum inventory. Resume full phases only on a new unique arm ID
after fresh preflight; do not treat this attempt as latency evidence.

The historical issue #30 n10 T3 capacity preflight was 11 `t3.small`
instances including the controller,
using 10/6/6 vCPUs in `us-east-1`/`eu-west-1`/`eu-central-1` for the
modulo-three topology. The generic same-AZ runner remains available for
historical and separately scoped work, but issue #30 does not execute it.
For issue #39, use the C8i footprints above and record current quotas,
instance offerings, a phase cost ceiling, and cleanup scope before live
execution.

## Manual Deployment Recipe

Provision the single-region topology:

```sh
cd deploy/ec2/terraform
terraform init
terraform apply
terraform output -json inventory > ../inventory.json
```

Generate cluster and controller configuration from `bloc-node/`:

```sh
go run ./cmd/bloc-node gen-ec2-config \
  --inventory ../deploy/ec2/inventory.json \
  --cluster-out ../deploy/ec2/cluster.ec2.json \
  --remote-eval-out ../deploy/ec2/remote-eval.ec2.json \
  --cluster-id bloc-ec2 \
  --nodes 4 \
  --bmax 128
```

The generated cluster config uses the same 2,000 ms `mempool-http` request
default as `gen-config`. Override it with
`--mempool-timeout-ms <milliseconds>` when a deployment needs a different
bounded provider deadline.

Copy the shared JSON/CRS and only the matching secret to each operator, set
`NODE_ID`, and start `operator-compose.yaml`. On the controller, derive
`prometheus.ec2.yml` from `prometheus.ec2.example.yml`, start
`controller-compose.yaml`, and run `eval-remote` against
`remote-eval.ec2.json`.

Destroy the Terraform deployment immediately after artifact collection:

```sh
terraform -chdir=deploy/ec2/terraform destroy
```

## A1 Pilot And Kept-Environment Recovery

Use the cost-controlled A1 runner for a four-operator same-AZ readiness pilot:

```sh
bash deploy/ec2/run-a1-pilot.sh \
  --admin-cidr "<your-ip>/32" \
  --aws-profile bloc \
  --experiment-id bloc-ec2-a1-pilot-same-az-n4-20260719t120000z
```

The default pilot runs batches `8,32,128`, one warmup, and three measured
repetitions. It builds a `linux/amd64` image, prompts before apply, collects
artifacts under `results/ec2/<experiment-id>/`, and destroys resources in its
cleanup path. The runner accepts only `n=4/7/10` and batches
`8/32/128/512`, derives `BMax` from the largest requested batch, and accepts
`--repetition-blocks` plus `--seed` for stable balanced scheduling. Measured
repetitions must divide evenly across blocks.

While actively debugging a failed deployment, `--keep-resources-on-failure` may
retain the environment. Reuse it with:

```sh
bash deploy/ec2/rerun-a1-pilot-existing.sh \
  --artifact-root results/ec2/<experiment-id> \
  --aws-profile bloc \
  --batch-sizes 128 \
  --first-slot 1000
```

The rerun path pulls the selected image, restarts the complete sidecar cluster,
uses fresh slots, performs bounded health/metrics checks, validates consistency,
and collects logs. Destroy the retained Terraform workdir as soon as debugging
ends:

```sh
terraform -chdir=results/ec2/<experiment-id>/generated/terraform-work destroy \
  -var-file=results/ec2/<experiment-id>/generated/terraform-work/a1-pilot.tfvars \
  -auto-approve
```

## Same-AZ And Cross-AZ Matrices

Run the same-AZ wrapper:

```sh
bash deploy/ec2/run-m3-same-az.sh \
  --admin-cidr "<your-ip>/32" \
  --node-counts 4,7,10 \
  --batch-sizes 8,32,128
```

It defaults to `n=4,7,10`, batches `8,32,128`, five warmups, and thirty measured
repetitions. The runner prompts before allocating resources and between phases.
For a final p99 campaign, explicitly pass
`--warmups 10 --repetitions 1000 --repetition-blocks 10 --seed 20260621`; the
ordinary defaults remain a preflight-sized campaign.

Run the same-region cross-AZ wrapper:

```sh
bash deploy/ec2/run-m3-cross-az.sh \
  --admin-cidr "<your-ip>/32" \
  --node-counts 4,7 \
  --batch-sizes 8,32,128
```

It defaults to `n=4,7` and distributes operators across `us-east-1a/b/c`. The
runner prompts before allocating resources and between phases; acceptance gates
and cleanup verification remain mandatory.

## Three-Region Campaign

The dedicated runner creates directly peered VPCs in `us-east-1`, `eu-west-1`,
and `eu-central-1`, keeps the controller in the US, and assigns operators by
`node_id % 3`. Its deploy identity policy is
`bloc-three-region-deployer-policy.json`.

Run a no-allocation plan and allowlist check first:

```sh
bash deploy/ec2/run-m3-three-region.sh \
  --admin-cidr "127.0.0.1/32" \
  --aws-profile bloc \
  --plan-only \
  --unattended
```

For a separately authorized probe:

```sh
bash deploy/ec2/run-m3-three-region.sh \
  --admin-cidr "<your-ip>/32" \
  --aws-profile bloc \
  --node-counts 4 \
  --batch-sizes 8,128 \
  --warmups 1 \
  --repetitions 3
```

The canonical full defaults are `n=4,7`, batches `8,32,128`, five warmups,
thirty measurements, `t3.small`, and a 60-second evaluator timeout:

```sh
bash deploy/ec2/run-m3-three-region.sh \
  --admin-cidr "<your-ip>/32" \
  --aws-profile bloc
```

The runner requires verified 8/4/4 vCPU headroom, records pairwise health and
resource evidence, destroys on success or failure, retries Terraform teardown,
removes regional keys, and authenticates empty cleanup. It has no
preserve-on-failure mode. Final p99 collection must explicitly use 10 warmups,
1,000 measurements, balanced repetition blocks, and the predeclared seed.
Both same-region and three-region runners retain failed and timed-out attempts
as complete collection records while excluding them from successful latency
quantiles. The scale extension proceeds only under issue #30's
pilot/continuation decision. P99 remains withheld unless a cell retains 1,000
successful qualifying observations.

## Resource Evidence

Same-region and three-region runners execute a separate `resource-measured`
evaluation pass after the primary latency phase. Each operator samples its own
container every 250 ms with cgroup-v2 CPU/memory counters and Docker fallback;
the sampler records neither credentials nor process configuration. A separate
sampler process and CSV segment wraps each balanced block/batch evaluator job,
with `n`, batch, and block bound into its scenario label. Startup requires the
operator region, a live PID, the exact CSV header, and at least four data rows;
shutdown creates only that segment's stop file, waits at most ten seconds for
process exit, and rechecks the header and retained row count. A single sampling
iteration permits at most four two-second Docker calls.

Resource-directory recovery is mandatory for every operator. The finalizer
requires the exact node/block/batch segment set and matching metadata before it
writes merged `resource_timeseries.csv`, per-segment
`resource-segment-summary.csv`, and per-batch/node/cluster
`resource-summary.csv`. The raw series retains timestamp, sample index,
node/region, scenario/phase, CPU microseconds, memory current/peak, network
receive/transmit bytes, restart count, and OOM state. Cluster memory fields are
sums of per-node maxima/peaks, not temporally synchronized cluster readings.
Host/container network
counters are separate from `bloc_protocol_message_bytes_total` protocol-message
metrics. Historical M3 `resource-samples.csv` artifacts retain only the coarse
running/restart/OOM stability gate and intentionally produce no host summary.

Final-campaign operator service-start and sampler-start loops fail closed; a
later host cannot mask an earlier failure. Sampler shutdown attempts every
operator so one failed stop cannot leave later samplers running, while retaining
the aggregate failure. Measurement failure still proceeds through bounded
recovery, teardown, and authenticated absence checks.

## EC2 Merge + Plan Attribution

Use the attribution runner only after relevant protocol, chart, deployment, and
canonical-document changes are committed:

```sh
bash deploy/ec2/run-merge-plan-attribution.sh \
  --admin-cidr "<your-ip>/32" \
  --aws-profile bloc \
  --auto-approve-plan
```

It runs Compute Flex `n=4`, Compute Flex `n=7`, and an independently accepted or
rejected T3 `n=7` comparison under one image digest. It requires at least 16
Standard On-Demand vCPUs, bounds phases to 90 minutes, and applies the runner's
conservative campaign cost ceiling. Partial or failed T3 observations remain
diagnostic and never enter accepted headline statistics.

## Final Thesis Runs

`plan-final-thesis-matrix.sh` prints all 39 launches in execution order, with
their IDs and vCPU use. Run each entry through `run-final-campaign.sh` with its
`id`, `topology`, `phase`, and `node_count`. Add `--batch-size 512` for the
batch-512 launches and `--fault MODE` for `thesis-faults`. All launches also need:

```sh
  --operator-instance-type c8i.2xlarge --stream-mode persistent-lanes \
  --max-combine-workers 8 --max-decode-workers 8
```

Generate the six bundles (n4/n7/n10 by BMax 128/512) with
`gen-campaign-identity --max-combine-workers 8 --max-decode-workers 8
--max-share-workers 8`. The runner rejects a thesis bundle without the eight
share workers.

| Region | Applied Standard On-Demand vCPUs (October) | Needed |
|---|---:|---:|
| `us-east-1` | 40 | 82 for n10 in one zone; 58 for n7 |
| `eu-west-1` | 32 | 24 |
| `eu-central-1` | 32 | 24 |
| `ap-northeast-1` | not checked | 24 |

`wide-region` reuses the three-region Terraform with Frankfurt and Tokyo as the
second and third regions. Check `c8i.2xlarge` in the chosen Tokyo zone before the
first launch. Each launch needs the user's approval under the usual rules.

## IAM And Naming Constraints

ECR-backed low-level experiment IDs must begin with `bloc-ec2-` because the
project policy scopes role and instance-profile names to `bloc-ec2-*`. Canonical
campaign wrappers keep human-facing IDs in the grammar defined by
[docs/WORKFLOWS.md](../../docs/WORKFLOWS.md) and derive shorter AWS names.
Final-campaign IDs are limited to 47 characters so the derived IAM role and
instance-profile names remain within AWS's 64-character limit.

Before using a new account or changed deploy policy, confirm the profile can
create and clean up the exact scoped role/profile surface. The three-region
workflow uses `bloc-three-region-deployer-policy.json`; do not broaden its
resource-name constraints merely to bypass a failed preflight.

## Cleanup Contract

Every real run must retain evidence that all scoped instances, volumes, VPCs,
peerings, campaign-created ECR repositories, temporary keys, IAM roles, and
instance profiles are absent after teardown. Successful results without
authenticated cleanup are not accepted evidence.

For the final campaign runner, the two shared ECR repositories are pre-existing
inputs and are never teardown targets; cleanup instead proves the exact regional
compute/network/key/IAM resources and Terraform state are empty. Historical
runners that created an experiment-scoped repository must still prove that
repository was removed.

Use preserve-on-failure only for a bounded active debugging window. The
three-region runner never preserves resources. Inter-region transfer and T3
Unlimited surplus credits can be billable even when an instance type is marked
Free Tier eligible.
