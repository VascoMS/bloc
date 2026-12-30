# bloc-node

`bloc-node` is the integrated BLOC prototype node and local evaluator. It combines:

- slot-scoped ACS from `sbc/hbbft`,
- cluster-facing batched threshold encryption from `bte/btd-impl-main`,
- deterministic inclusion-list merging and materialization,
- protobuf operator messaging over libp2p streams,
- evaluation and reporting commands.

For the cross-module system design, read [docs/ARCHITECTURE.md](../docs/ARCHITECTURE.md).
For the node's protocol state machine, merge/share path, and failure semantics,
read [docs/modules/bloc-node.md](../docs/modules/bloc-node.md). For the
validation matrix, read [docs/VALIDATION.md](../docs/VALIDATION.md). For the
standard demo and experiment flow, read [docs/WORKFLOWS.md](../docs/WORKFLOWS.md).
Compose and VM/EC2 operation live in
[deploy/docker-compose/README.md](../deploy/docker-compose/README.md) and
[deploy/ec2/README.md](../deploy/ec2/README.md).

This module is a prototype harness, not a production DVT client. It still uses
a trusted setup/key generator and a local evaluation environment.

## Quick Local Run

Generate a local cluster config:

```sh
go run ./cmd/bloc-node gen-config \
  --nodes 4 \
  --threshold 3 \
  --bmax 16 \
  --max-decrypted-gas 63000 \
  --base-http-port 18300 \
  --base-p2p-port 19300 \
  --out cluster.json
```

Start four operators:

```sh
go run ./cmd/bloc-node run --config cluster.json --secrets secrets/operator-0.json --id 0 --out results/manual/node-0.json
go run ./cmd/bloc-node run --config cluster.json --secrets secrets/operator-1.json --id 1 --out results/manual/node-1.json
go run ./cmd/bloc-node run --config cluster.json --secrets secrets/operator-2.json --id 2 --out results/manual/node-2.json
go run ./cmd/bloc-node run --config cluster.json --secrets secrets/operator-3.json --id 3 --out results/manual/node-3.json
```

Submit one transaction to each operator:

```sh
go run ./cmd/bloc-node submit --url http://127.0.0.1:18300 --tx 0x010203 --gas 21000 --fee-wei 40
go run ./cmd/bloc-node submit --url http://127.0.0.1:18301 --tx 0x040506 --gas 21000 --fee-wei 30
go run ./cmd/bloc-node submit --url http://127.0.0.1:18302 --tx 0x070809 --gas 21000 --fee-wei 20
go run ./cmd/bloc-node submit --url http://127.0.0.1:18303 --tx 0x0a0b0c --gas 21000 --fee-wei 10
```

The node signs a demo placeholder for each submission. These sample bytes are not
Ethereum transactions, so the result lists their placeholders under
`kept_placeholders`; pass a signed transaction to see it materialized.

Trigger the slot and inspect results:

```sh
curl -s -X POST http://127.0.0.1:18300/start
curl -s http://127.0.0.1:18300/result
cat results/manual/node-0.json
```

All correct operators should report the same `batch_id`, merged-set hash, selected gas, `ethereum_tx_hashes`, and `plaintexts_hex` ordering.

## Config Notes

`gen-config` writes three kinds of files:

- public `cluster.json` with operator HTTP/libp2p addresses and peer IDs,
- explicit HTTP/libp2p listen and advertised addresses for container deployments,
- the BTE public key plus the path and SHA-256 of public `cluster.crs`,
- one `secrets/operator-<id>.json` containing only that operator's
  trusted-dealer BTE share and libp2p private key,
- blockspace caps and defaults, including the minimum placeholder penalty
  (`--min-penalty-gwei`, 0.001 ETH by default; `mempool-il` has a matching flag),
- provider mode, mempool URL, and mempool request timeout,
- each operator's public BTE verification key, used to check share proofs (configs
  generated before these existed must be regenerated),
- shared resource limits for encoded proposals and libp2p envelopes plus bounded
  combine workers.

The clean v2 config boundary rejects legacy files that combine the CRS seed,
all BTE shares, and all libp2p private keys. The public CRS does not contain the
setup seed/scalars, but it still retains inherited insecure diagonal elements;
it is not a production-secure setup.

ACS and BTE share messages use protobuf envelopes over authenticated,
multiplexed libp2p streams. The generated bindings live in
`proto/bloc/v1/messages.proto` and `internal/pb/blocv1/messages.pb.go`. The
local multiaddresses use TCP underneath; libp2p is not gRPC.

`network.stream_mode` selects the envelope-stream lifecycle:

| Stream mode | Protocols | Writers per remote peer | Routing |
| --- | --- | ---: | --- |
| `fresh` | `/bloc/envelope/1.0.0` | 0 persistent | one stream per envelope |
| `persistent` | `/bloc/envelope/2.0.0` | 1 | all envelope types share one FIFO |
| `persistent-lanes` | `/bloc/envelope/3.0.0/control`, `/bloc/envelope/3.0.0/data` | 2 | READY/BVAL/AUX on control; PROOF/ECHO/share on data |

Omission retains the `fresh` compatibility path. Both persistent modes prewarm
their outbound stream or streams, confirm libp2p's lazy protocol handshake
before readiness, and carry repeated length-delimited protobuf frames. The
underlying libp2p peer connections are persistent in all modes.
`persistent-lanes` is an application-stream isolation mode selected for issue
#30's complete M5 development evaluation. That selection is not a thesis
performance claim or a bandwidth optimization: payload volume, recipient
counts, protocol rounds, libp2p connection congestion, and TCP loss
head-of-line blocking are unchanged.

The v2 defaults are 8 MiB per encoded proposal, 16 MiB per inbound/outbound
envelope. Share candidates
are restricted to authenticated configured operators, one batch identity, and
one point per sub-batch; planning prunes the pre-plan `N*BMax` bound to
`N*alpha`. `limits.max_share_workers` (`--max-share-workers` on `gen-config` and
`eval-local`) bounds concurrent local share generation and means one when
omitted. `limits.max_combine_workers` defaults to one only when omitted;
explicit zero, negative, and over-bound values fail validation. Old v2 files
without `limits` receive the compatibility defaults.
`limits.max_decode_workers` follows the same omission-to-one compatibility
rule and is bounded to `1..64`; configured and effective decode counts are
retained in evaluator artifacts.

The `mempool-http` provider uses a node-owned HTTP client with no retries.
`mempool_timeout_ms` and `--mempool-timeout-ms` default to `2000`; zero in an
older v2 config receives that default, while negative or unrepresentable
durations are rejected during configuration validation.

For deployment configs, use `--address-mode container`. The old `http_addr`
and `p2p_addr` fields remain backward-compatible defaults for local configs,
while the newer
`http_listen_addr`, `http_advertise_url`, `p2p_listen_addr`, and
`p2p_advertise_addr` fields separate local binding from dialable addresses.

Regenerate the protobuf bindings after schema edits with:

```sh
protoc --go_out=. --go_opt=module=bloc-node proto/bloc/v1/messages.proto
```

## Local Evaluation Harness

Run a reproducible local experiment:

```sh
go run ./cmd/bloc-node eval-local \
  --nodes 4 \
  --batch-sizes 8,32 \
  --tx-size 256 \
  --bmax 64 \
  --max-decrypted-gas 252000 \
  --tx-gas 21000 \
  --base-port 24000 \
  --out-dir results/local
```

For the issue #33 B=512 two-worker correctness/artifact-shape smoke, run the
three committee sizes on non-overlapping port ranges:

```sh
go run ./cmd/bloc-node eval-local --nodes 4 --threshold 3 --bmax 512 --batch-sizes 512 --max-combine-workers 2 --base-port 31000 --timeout 60s --out-dir results/issue-33/n4-b512 --print summary
go run ./cmd/bloc-node eval-local --nodes 7 --threshold 5 --bmax 512 --batch-sizes 512 --max-combine-workers 2 --base-port 41000 --timeout 60s --out-dir results/issue-33/n7-b512 --print summary
go run ./cmd/bloc-node eval-local --nodes 10 --threshold 7 --bmax 512 --batch-sizes 512 --max-combine-workers 2 --base-port 51000 --timeout 60s --out-dir results/issue-33/n10-b512 --print summary
```

Require success, consistency, batch size 512, configured workers two, and
effective workers two in every node result. Local stage timings are validation
diagnostics, not AWS latency evidence.

For a bounded ACS diagnostic artifact, use `eval-suite --acs-trace`. The flag
is opt-in and propagates to generated isolated and persistent configs; new
evaluator runs write validated `bloc-acs-trace/v3` records to
`acs_trace.jsonl`; readers retain historical v1/v2 compatibility. The trace
admits ACS sends synchronously when they are emitted, seals at local ACS output,
and finalizes after every admitted send terminates. Per-subtype
`pending_at_decision` is an immutable historical count, while final artifacts
require `scheduled_count = terminal_count = send_count + send_failure_count`.
Successful phase totals describe sender-side completion, not remote receipt.

When tracing is enabled, result publication waits for finalization; `ACSUS`,
protocol progress, merge/plan, share generation, and materialization retain
their existing boundaries. Each RBC entry records whether its first READY was
triggered by `echo_quorum` or `ready_relay`, together with matching ECHO/READY
counts before local self-admission. The ten-repetition v3 observer check showed
trace-on medians of `+7.673%` at `n4/batch8` (`+0.120 ms`) and `+2.015%` at
`n7/batch128` (`+1.419 ms`). Those relative increases remain an explicit
observer warning, while their absolute cost is accepted as negligible for the
matched multi-region lane objective. See the ACS trace diagnostic gate in
[docs/VALIDATION.md](../docs/VALIDATION.md) before interpreting or comparing
these diagnostics.

Run the professor-facing demo flow:

```sh
./scripts/demo-local.sh
```

The demo runs three four-operator scenarios:

- `normal`: signed Ethereum transaction payloads complete over libp2p;
- `blockspace-cap`: `--max-decrypted-txs 4` deterministically bounds the
  decrypted set; and
- `withhold-share`: one operator withholds BTE shares while the remaining
  threshold completes.

Artifacts are written under `results/mvp-demo/<timestamp>/` and include
`summary.json`, `summary.csv`, generated public configuration, per-node logs,
per-node results, and an aggregated `DEMO_REPORT.md`. Regenerate a report with:

```sh
go run ./cmd/bloc-node report \
  --dir results/mvp-demo/<timestamp> \
  --out results/mvp-demo/<timestamp>/DEMO_REPORT.md
```

The scripted runs demonstrate agreement and deterministic post-ACS processing
for their exercised schedules, threshold completion under one withheld share,
syntactically valid signed Ethereum payloads, and deterministic blockspace
bounds. They do not prove Byzantine ACS safety, broadcast or execute a
transaction on Ethereum, provide PBS/Builder/DVT integration, replace the
trusted dealer with DKG, or establish production-hardened libp2p operation.

Useful fault-injection examples:

```sh
go run ./cmd/bloc-node eval-local --fault 3:omit-proposal
go run ./cmd/bloc-node eval-local --fault 3:withhold-share
go run ./cmd/bloc-node eval-local --fault 3:corrupt-share
```

The harness writes `summary.json`, `summary.csv`, per-run configs, per-node logs, and per-node result artifacts under the chosen `results/` directory.

## Repeated Latency Suite

Use `eval-suite` for M1 latency statistics across a configuration matrix:

```sh
go run ./cmd/bloc-node eval-suite \
  --profile m1-baseline \
  --experiment-id m1-baseline \
  --out-dir results/m1-local/baseline-persistent
```

The profile runs 4/7/10 operators and 8/32/128 transactions over libp2p with
5 warmups plus 30 measurements per scenario: 9 scenarios and 315 runs. It uses
one persistent cluster per operator count, but constructs a fresh ACS and clean
protocol state for every slot. Cluster startup, slot preparation, and transaction
submission are recorded separately from protocol latency. The suite keeps raw
per-node results, uses the slowest correct node as the run-level latency, and
produces backward-compatible Type-7 p50/p95 summaries. It emits p99 only after
a scenario has 1,000 successful, consistent measured observations.

Final evidence runs must set their contract explicitly. For example:

```sh
go run ./cmd/bloc-node eval-suite \
  --execution-mode persistent \
  --node-counts 4,7 \
  --batch-sizes 8,32,128 \
  --warmups 10 \
  --repetitions 1000 \
  --repetition-blocks 10 \
  --seed 20260621 \
  --deadline 12s \
  --experiment-id final-local-p99 \
  --out-dir results/local/final-local-p99
```

Measured scenarios are interleaved in stable seeded blocks. The manifest and
run/node CSVs retain the block ID, within-block iteration, seed, planned
scenario count, and run order. Every attempt is classified as `completed`,
`failed`, or `timed_out`; completed-within-deadline counts remain separate, and
failed/inconsistent/timed-out attempts never enter latency quantiles. See
[docs/VALIDATION.md](../docs/VALIDATION.md) for metric boundaries and the
short smoke command.

Use `--execution-mode isolated` when validating process startup and teardown on
every sample. Custom suites remain isolated unless persistent mode is requested.

For the phase-one envelope-stream experiment, run matched `n=4` suites with
`--execution-mode persistent --acs-trace` and set `--stream-mode fresh` or
`--stream-mode persistent` explicitly. Each evidence cell uses batches
`8/32/128`, 5 warmups, 30 measured repetitions, and seed `640`. Compare the
two complete roots with:

```sh
cd latency-charts
.venv/bin/python -m bloc_latency_charts transport-attribution \
  --fresh-root ../bloc-node/results/phase1-streams/local-fresh \
  --persistent-root ../bloc-node/results/phase1-streams/local-persistent \
  --out-dir ../bloc-node/results/phase1-streams/local-comparison
```

The analyzer rejects mode, schedule, trace, failure, consistency, and retained
provenance mismatches. Its p50/p95 confidence-interval classifications are
diagnostic rather than a causal proof; 30 observations do not support p99.

The historical application-stream isolation experiment kept `persistent` as
the control and compared it with `persistent-lanes` using the finalized v3
trace contract. Its local `n=4` batches `8/32/128` gate was a correctness and
queue-regression diagnostic only. The authorized matched three-region campaign
later retained 90/90 accepted measurements per arm. At batch 128, lanes removed
the READY queue wait and advanced first RBC output, but did not improve RBC
output quorum or end-to-end ACS latency. Decisions 0028 and 0029 now select
trace-off `persistent-lanes` for a new clean three-region development matrix at
n4/n7/n10 and batches 8/32/128/512. The earlier result remains mechanism-only
historical evidence and is not merged into the new distributions. See the
[September ACS communication findings](../docs/archive/ACS_COMMUNICATION_LATENCY_FINDINGS_2026-09.md)
for the complete result and evidence limits.

## Frozen Campaign Bundles

Generate one network-independent public identity, CRS, and private secret set
per final node count before topology provisioning:

```sh
go run ./cmd/bloc-node gen-campaign-identity \
  --cluster-id final-campaign-n4 --nodes 4 --threshold 3 --bmax 128 \
  --max-decrypted-txs 128 \
  --identity-out <private-bundle>/cluster-identity.json \
  --crs-out <private-bundle>/cluster.crs \
  --secrets-dir <private-bundle>/secrets
```

After `mempool-il encrypt-corpus` writes and self-checks
`encrypted-corpus.json`, bind the clean source and the two published private-ECR
digests:

```sh
go run ./cmd/bloc-node verify-campaign-bundle \
  --bundle-root <private-bundle> \
  --source-sha <40-character-source-sha> \
  --bloc-image <account>.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:<digest> \
  --mempool-image <account>.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:<digest> \
  --write-manifest

go run ./cmd/bloc-node verify-campaign-bundle \
  --bundle-root <private-bundle> \
  --source-sha <40-character-source-sha> \
  --bloc-image <same-bloc-reference> --mempool-image <same-mempool-reference>
```

The first command refuses to overwrite outputs. The verifier checks the public
identity, CRS, every operator secret, immutable corpus and prefix identities,
file hashes, source, and image references; the second invocation proves the
written manifest without modifying it. Never copy bundle secrets into public
campaign artifacts.

Issue #30 uses `(n,t)=(4,3),(7,5),(10,7)`. Generate BMax 128 bundles with exact
8/32/128 corpus prefixes for the smaller batches, and separate BMax 512 bundles
with exact 8/32/128/512 prefixes for batch 512.
For issue #39's C8i matrix, generate and verify separate manifests for each
matched combine/decode setting. The materializer accepts three-region
`c8i.xlarge` operators at `2/2` or `4/4` and `c8i.2xlarge` at `4/4` or `8/8`
for n4/n7/n10 and BMax 128/512. The controller remains `t3.small`; every
operator must have the same selected instance type. Use
[the EC2 runbook](../deploy/ec2/README.md) for the phase and cleanup contract.

## Container and Remote Evaluation

Build the sidecar image from the repository root:

```sh
docker build -f bloc-node/Dockerfile -t bloc-node:local .
```

Run a node inside a container with public config/CRS mounts plus only that
operator's secret file and `NODE_ID`:

```sh
docker run --rm \
  -e NODE_ID=0 \
  -v "$PWD/cluster.json:/config/cluster.json:ro" \
  -v "$PWD/cluster.crs:/config/cluster.crs:ro" \
  -v "$PWD/secrets/operator-0.json:/run/secrets/operator.json:ro" \
  bloc-node:local run --config /config/cluster.json --secrets /run/secrets/operator.json
```

The node exposes `/healthz`, `/metrics`, `/tx`, `/slot/prepare`,
`/slot/status`, `/start`, and `/result` on its configured HTTP listen address.

Use `eval-remote` when a sidecar cluster is already running. Docker Compose is
a useful local rehearsal for deployment mechanics, but the primary distributed
thesis evaluation target is one VM/EC2 instance per BLOC operator with a
separate controller running the evaluator.

Example against the local Docker Compose rehearsal:

```sh
go run ./cmd/bloc-node eval-remote \
  --config ../deploy/docker-compose/remote-eval.compose.json \
  --experiment-id compose-smoke \
  --batch-size 8 \
  --repetitions 1 \
  --out-dir results/distributed/compose-smoke
```

`eval-remote` does not spawn processes. It prepares slots, submits generated
signed Ethereum transactions, starts all sidecars, polls `/result`, verifies
cross-node consistency, and writes chart-compatible CSV/manifest outputs. It
accepts the final matrix values `n=4/7/10` and batches `8/32/128/512` when the
cluster `BMax` covers the selected batch. Campaign wrappers pass
`--measurement-block`, `--planned-scenario-runs`, and `--seed` so separately
executed blocks still form one auditable balanced schedule.

For VM/EC2-per-sidecar runs, generate a cluster config whose advertised HTTP
and libp2p addresses are reachable between the controller and operator hosts,
run one sidecar per machine, and point the remote-evaluator config at those
operator HTTP endpoints.

For final encrypted-corpus runs, generate and self-check a cluster-specific
artifact offline, bind it with `bind-encrypted-corpus`, and run
`eval-remote --final-campaign --tx-source mock-encrypted-corpus
--mempool-url <mempool-il>`. The evaluator requests the exact scenario batch
size, does not submit `/tx` payloads, validates corpus provenance, and records
requested/received counts. `mock-placeholder` remains development-only and is
rejected by final-campaign mode.

## Local Campaign Runners

Protocol campaigns use the portable Bash entrypoints:

```sh
bash scripts/run-acs-safety-campaign.sh
bash scripts/run-merge-plan-campaign.sh --phase baseline --campaign-id <id>
bash scripts/run-parallel-decode-campaign.sh --campaign-id <id>
```

All support `--validate-only`; the decode runner also supports resumable
`--report-only` summaries only from its immutable clean-source contract. It retains a 30×12 local benchmark matrix and
worker-one/worker-two persistent-smoke gate at BMax 512, with a 90-second
startup harness and unchanged 12-second slot deadline. Generated evidence,
including rejected/interrupted diagnostics, remains under ignored `results/`
directories; accepted benchmark/smoke stages require exit-zero receipts and
complete raw evaluator evidence, while incomplete attempts are retained as
diagnostics. Resume and report-only verify the exact retained checksum inventory
before mutation. A local candidate never authorizes AWS work.
