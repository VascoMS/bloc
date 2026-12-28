# btd-impl-main

Proof-of-concept implementation of the BEAT-MEV batched threshold encryption scheme plus the cluster-facing library used by `bloc-node`.

This module is still prototype-grade and should not be treated as production cryptography.

For the system role of this module, read [docs/ARCHITECTURE.md](../../docs/ARCHITECTURE.md).
For the cryptographic construction, hybrid envelope, wire format, planner, and
known security limitations, read [docs/modules/bte.md](../../docs/modules/bte.md).
For test coverage and benchmarks, read [TESTING.md](../../bte/btd-impl-main/TESTING.md)
and [docs/VALIDATION.md](../../docs/VALIDATION.md).

## Notes

- The source groups `G_1` and `G_2` are swapped relative to the paper because `G_1` operations are more efficient in this implementation.
- The cluster-facing `PlanBatch` path used by `bloc-node` enables BEAT-MEV-style `Opt-2` sub-batching by default: `alpha = ceil(2*sqrt(B))`, raised only when repeated indices require more sub-batches.
- The integrated path uses Opt-2 planning and exposes bounded sub-batch combine
  workers. It does not expose runtime switches for normal combine or `Opt-1`;
  use the inherited benchmark code for those planning-variant comparisons.
- `DecodeBatchBounded` is the bounded concurrent decode API. `DecodeBatch`
  remains the serial-compatible wrapper; a decode worker count of one preserves
  its order and first-error behavior.
- Every decryption share carries a 64-byte proof that it was made with its
  operator's key. Cluster combination uses any threshold of proven shares and
  reports a payload that does not open as a per-item error.
- Active cluster callers load a versioned public CRS artifact rather than a
  shared setup seed. The artifact still contains inherited diagonal elements
  marked insecure for a real setup, so this is only partial hardening and not a
  production CRS.
- [CLUSTER_BTE.md](../../bte/btd-impl-main/CLUSTER_BTE.md) is retained only as a compatibility pointer to the canonical deep dive.

## Tests and Benchmarks

Run all tests:

```sh
go test ./...
```

Run the cluster-facing full-path benchmarks:

```sh
go test ./be -run '^$' -bench '^BenchmarkHybridFullPath' -benchtime=1x
```

Run the local-only B=512 combine-worker scaling matrix:

```sh
mkdir -p results/local/combine-worker-scaling-b512
GOCACHE=/tmp/bte-go-cache-scaling GOMODCACHE=/tmp/bloc-go-mod-verify GOMAXPROCS=8 \
  go test ./be -run '^$' -bench '^BenchmarkCombineSharesBoundedB512$' \
  -benchtime=1x -count=30 -benchmem -timeout=90m \
  | tee results/local/combine-worker-scaling-b512/retained.txt
```

The 12 leaves cover `(n,t)=(4,3),(7,5),(10,7)` and configured workers
`1/2/4/8`. Fixture construction is outside the timed region; only combine
wall-clock time and allocations are measured. The ignored output supports
local implementation comparison, not an AWS latency claim. The historical
Issue #33 `GOMAXPROCS=2` ten-sample n4 means remain separately labeled.

Run the separate local-only B=512 decode-worker campaign (or rebuild its
retained summaries):

```sh
bash ../../bloc-node/scripts/run-parallel-decode-campaign.sh \
  --campaign-id b512-workers-1-2-4-8-20260927 --resume --report-only
```

It compares decode workers `1/2/4/8` in 12 leaves with 30 observations each
and an integrated worker-one control versus worker-two candidate smoke. The
retained result is an immutable local implementation/deployment-candidate gate:
its contract binds the clean source, platform, matrix, seed, 90-second harness,
and unchanged 12-second deadline; report-only requires the frozen contract,
accepted-input hashes, and exit-zero stage receipts. It
does not authorize AWS activity or establish an AWS or thesis-latency claim.

You can also rerun the original benchmark script with:

```sh
./bench.sh
```
