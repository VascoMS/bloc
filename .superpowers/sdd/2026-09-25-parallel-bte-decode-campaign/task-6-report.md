# Task 6 Report: Repeatable Local Decode Campaign

## Scope and retained evidence

The original section below is superseded and must not be read as accepted
evidence; the review-fix round is the authoritative result for this task.

Implemented the approved local-only campaign runner and its runner contract.
The initial `20260925` campaign is now rejected pre-hardening diagnostic-only
evidence; the accepted immutable campaign is `20260927` (review-fix details
below). The initial run contained a
30-sample matrix across n4/t3, n7/t5, n10/t7 and workers 1/2/4/8 (360 benchmark
observations), control/candidate smoke artifacts, `decision.json`,
`decode-scaling.csv`, and `checksums.sha256`.

Worker two is the local deployment candidate with no failed gates. Exact
worker-one / worker-two decode p50 and p95 values (ns/op), plus median bytes
and allocations, are:

| Committee | w1 p50 / p95 | w2 p50 / p95 | bytes w1 → w2 | allocs w1 → w2 |
| --- | ---: | ---: | ---: | ---: |
| n4/t3 | 622810916 / 630715412.35 | 314821917 / 338099981.40 | 31236800 → 31237184 | 231435 → 231437 |
| n7/t5 | 613728479 / 635737552.30 | 310211771 / 314468585.05 | 31236800 → 31237088 | 231435 → 231436 |
| n10/t7 | 607642958.50 / 620688254.50 | 303556979 / 306159359.75 | 31236800 → 31237088 | 231435 → 231436 |

All decode-p50 gates passed and both bytes/op and allocations/op are within the
allowed 10% increase. The BMax-512 persistent-lanes smoke uses two combine
workers, one warmup, and three measurements per committee. Its control →
candidate p50 values in µs are n4 `3130894 → 2846593` total and `610100 →
324756` decode; n7 `3333957 → 3019469` and `650033 → 334422`; n10 `4399221 →
4274209` and `679430 → 444599`. Each candidate total-slot p50 passed the ≤5%
regression gate. The startup harness is 90 seconds; the slot deadline remains
12 seconds. Retained rejected and interrupted control diagnostics are excluded
from these samples.

## Boundaries

This is local implementation evidence only. It allocated no AWS resources,
does not authorize AWS work, and supports neither p99 nor AWS/thesis-latency
claims. A separate approved source/bundle/image and EC2 authorization are
required before any deployment phase.

## Validation

Run after the documentation update:

```sh
bash bloc-node/scripts/run-parallel-decode-campaign.sh \
  --campaign-id b512-workers-1-2-4-8-20260927 --resume --report-only
(cd results/local/parallel-decode/b512-workers-1-2-4-8-20260927 && shasum -a 256 -c checksums.sha256)
bash scripts/test-campaign-runners.sh
rg -n 'max_decode_workers|DecodeBatchBounded|parallel decode' README.md docs bloc-node/README.md bte/btd-impl-main/README.md bte/btd-impl-main/TESTING.md deploy/ec2/README.md
git diff --check
```

`docs/STATUS.md` was reviewed and updated: issue #35 local evidence is now
accepted, its stale immediate action was replaced, and AWS authorization remains
separate.

## Review-fix round (2026-09-27)

The prior 20260925 result is rejected pre-hardening diagnostic evidence. The
sole accepted artifact is `results/local/parallel-decode/b512-workers-1-2-4-8-20260927/`,
bound to clean source `b8d37043fd961f02771032da03457cfe823a5dcf` by
`campaign-contract.json`. Its accepted-input hashes, three exit-zero receipts,
and final checksums were verified before frozen-source report-only regeneration.

The 360 samples gave w1/w2 decode p50 and control/candidate total-slot p50
tuples: n4 `(566021041.5,293703896,3120167,2872468)`, n7
`(571413729.5,300778646,3320536,3037232)`, n10
`(583675666.5,301150312.5,4339384,4189891)`. Decision: candidate true, no
failed gates. The 90-second harness leaves the 12-second deadline unchanged.

RED/green runner evidence covered contract-less/stale report-only, changed
source/settings/provenance, raw/final checksum drift, receipts, incomplete
smoke evidence, and retry retention. Runner fix commit: `b8d3704`. The
nonzero sandbox EPERM control attempt remains retained under `attempts/` and is
excluded. No AWS, push, merge, or image build occurred.

## Review-fix round 2

Commit `1b55b66` removes the dirty-checkout escape hatch entirely. Resume and
report-only now verify an exact one-to-one final checksum inventory before any
mutation; added, missing, unlisted, or altered retained files fail closed.
Attempts use collision-resistant `mktemp -d` directories. Smoke acceptance now
binds all 12 run rows to 84 node rows, 12 JSONL records, three successful
cluster rows, and each retained per-run/node result file. The runner suite and
Bash syntax checks passed; the accepted 20260927 measurements were not rerun.
