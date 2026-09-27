# Task 6 Report: Repeatable Local Decode Campaign

## Scope and retained evidence

Implemented the approved local-only campaign runner and its runner contract.
The retained campaign is
`results/local/parallel-decode/b512-workers-1-2-4-8-20260925/`; it contains a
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
  --campaign-id b512-workers-1-2-4-8-20260925 --resume --report-only
(cd results/local/parallel-decode/b512-workers-1-2-4-8-20260925 && shasum -a 256 -c checksums.sha256)
bash scripts/test-campaign-runners.sh
rg -n 'max_decode_workers|DecodeBatchBounded|parallel decode' README.md docs bloc-node/README.md bte/btd-impl-main/README.md bte/btd-impl-main/TESTING.md deploy/ec2/README.md
git diff --check
```

`docs/STATUS.md` was reviewed and updated: issue #35 local evidence is now
accepted, its stale immediate action was replaced, and AWS authorization remains
separate.
