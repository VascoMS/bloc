#!/usr/bin/env bash
set -Eeuo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
runner="$repo_root/deploy/ec2/run-final-campaign.sh"
matrix_planner="$repo_root/deploy/ec2/plan-final-scaling-matrix.sh"
same_wrapper="$repo_root/deploy/ec2/run-same-az-campaign.sh"
three_wrapper="$repo_root/deploy/ec2/run-three-region-campaign.sh"
fixture="$(mktemp -d "${TMPDIR:-/tmp}/bloc-final-contract.XXXXXX")"
trap 'rm -rf "$fixture"' EXIT

source_sha="$(git -C "$repo_root" rev-parse HEAD)"
bloc_image="123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
mempool_image="123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
source "$repo_root/scripts/lib/final-campaign-contract.sh"
matrix_plan="$fixture/matrix-plan.json"
matrix_plan_repeat="$fixture/matrix-plan-repeat.json"
"$matrix_planner" >"$matrix_plan"
"$matrix_planner" >"$matrix_plan_repeat"
cmp "$matrix_plan" "$matrix_plan_repeat"
jq -e '
  .schema_version == "bloc-m5-scaling-matrix-v1" and
  .configuration == {
    execution_mode:"persistent",stream_mode:"persistent-lanes",echo_mode:"broadcast",
    acs_trace_enabled:false,selective_echo_enabled:false,seed:20260621,deadline:"12s",
    instance_type:"t3.small"
  } and
  .n10_capacity == {
    "three-region":{instances:11,vcpus_by_region:{"us-east-1":10,"eu-west-1":6,"eu-central-1":6}}
  } and
  (.cells | length) == 12 and
  ([.cells[].id] | unique | length) == 12 and
  ([.cells[] | [.topology, .n, .batch]] | unique | length) == 12 and
  ([.cells[].topology] | unique) == ["three-region"] and
  ([.cells[].n] | unique) == [4, 7, 10] and
  ([.cells[].batch] | unique) == [8, 32, 128, 512] and
  ([.cells[] | select(.classification == "replacement-primary")] | length) == 6 and
  ([.cells[] | select(.classification == "extension")] | length) == 6 and
  all(.cells[];
    (.threshold == (if .n == 4 then 3 elif .n == 7 then 5 else 7 end)) and
    (.bmax == (if .batch == 512 then 512 else 128 end)) and
    (.profiles.pilot == (if .classification == "extension" then {phase:"extension-pilot",warmups:5,repetitions:30,blocks:3} else null end)) and
    (.profiles.full == (if .classification == "extension" then {phase:"extension-full",warmups:10,repetitions:1000,blocks:10} else {phase:"latency",warmups:10,repetitions:1000,blocks:10} end)) and
    (.profiles.boundary == (if .classification == "extension" then {phase:"extension-boundary",warmups:10,repetitions:100,blocks:10} else null end))
  )
' "$matrix_plan" >/dev/null
if final_validate_ecr_image "${bloc_image/us-east-1/eu-west-1}"; then
  echo "final image validator accepted a non-us-east-1 registry" >&2
  exit 1
fi
mkdir -p "$fixture/n4" "$fixture/n7" "$fixture/n10" \
  "$fixture/n4-b512" "$fixture/n4-b512-4" "$fixture/n7-b512" "$fixture/n7-b512-2" "$fixture/n7-b512-4" "$fixture/n10-b512" "$fixture/fake-bin"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":4,"threshold":3,"bmax":128,"max_combine_workers":1,"max_decode_workers":1}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n4/bundle-manifest.json"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":7,"threshold":5,"bmax":128,"max_combine_workers":1,"max_decode_workers":1}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n7/bundle-manifest.json"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":10,"threshold":7,"bmax":128,"max_combine_workers":1,"max_decode_workers":1}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n10/bundle-manifest.json"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":4,"threshold":3,"bmax":512,"max_combine_workers":2,"max_decode_workers":2}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n4-b512/bundle-manifest.json"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":4,"threshold":3,"bmax":512,"max_combine_workers":4,"max_decode_workers":4}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n4-b512-4/bundle-manifest.json"
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":7,"threshold":5,"bmax":512,"max_combine_workers":2,"max_decode_workers":1}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n7-b512/bundle-manifest.json"
for workers in 2 4; do
  printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":7,"threshold":5,"bmax":512,"max_combine_workers":%d,"max_decode_workers":%d}\n' \
    "$source_sha" "$bloc_image" "$mempool_image" "$workers" "$workers" >"$fixture/n7-b512-$workers/bundle-manifest.json"
  printf '{"limits":{"max_combine_workers":%d,"max_decode_workers":%d}}\n' "$workers" "$workers" >"$fixture/n7-b512-$workers/cluster-identity.json"
done
printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":10,"threshold":7,"bmax":512,"max_combine_workers":2,"max_decode_workers":1}\n' \
  "$source_sha" "$bloc_image" "$mempool_image" >"$fixture/n10-b512/bundle-manifest.json"
for root in n4 n7 n10; do
  printf '%s\n' '{"limits":{"max_combine_workers":1,"max_decode_workers":1}}' >"$fixture/$root/cluster-identity.json"
done
jq 'del(.max_decode_workers)' "$fixture/n10/bundle-manifest.json" >"$fixture/n10/bundle-manifest.json.tmp"
mv "$fixture/n10/bundle-manifest.json.tmp" "$fixture/n10/bundle-manifest.json"
printf '%s\n' '{"limits":{"max_combine_workers":1}}' >"$fixture/n10/cluster-identity.json"
printf '%s\n' '{"limits":{"max_combine_workers":2,"max_decode_workers":2}}' >"$fixture/n4-b512/cluster-identity.json"
printf '%s\n' '{"limits":{"max_combine_workers":4,"max_decode_workers":4}}' >"$fixture/n4-b512-4/cluster-identity.json"
for root in n7-b512 n10-b512; do
  printf '%s\n' '{"limits":{"max_combine_workers":2,"max_decode_workers":1}}' >"$fixture/$root/cluster-identity.json"
done
for specification in 'n4-b128-4 4 3 128 4' 'n7-b128-4 7 5 128 4' 'n10-b128-4 10 7 128 4' \
  'n10-b512-4 10 7 512 4' 'n10-b512-8 10 7 512 8'; do
  read -r root nodes threshold bmax workers <<<"$specification"
  mkdir -p "$fixture/$root"
  printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":%d,"threshold":%d,"bmax":%d,"max_combine_workers":%d,"max_decode_workers":%d}\n' \
    "$source_sha" "$bloc_image" "$mempool_image" "$nodes" "$threshold" "$bmax" "$workers" "$workers" >"$fixture/$root/bundle-manifest.json"
  printf '{"limits":{"max_combine_workers":%d,"max_decode_workers":%d}}\n' \
    "$workers" "$workers" >"$fixture/$root/cluster-identity.json"
done

call_log="$fixture/calls.log"
: >"$call_log"
for command in aws terraform docker ssh scp rsync; do
  printf '#!/bin/sh\nprintf "%%s %%s\\n" "%s" "$*" >>"%s"\nexit 99\n' "$command" "$call_log" >"$fixture/fake-bin/$command"
  chmod +x "$fixture/fake-bin/$command"
done

common_args=(
  --source-sha "$source_sha"
  --bloc-image "$bloc_image"
  --mempool-image "$mempool_image"
  --experiment-id contract-test
  --admin-cidr 127.0.0.1/32
  --aws-profile default
)

expect_success() {
  PATH="$fixture/fake-bin:$PATH" "$@" >"$fixture/stdout" 2>"$fixture/stderr" || {
    cat "$fixture/stderr" >&2
    return 1
  }
}

expect_failure() {
  if PATH="$fixture/fake-bin:$PATH" "$@" >"$fixture/stdout" 2>"$fixture/stderr"; then
    echo "expected failure: $*" >&2
    return 1
  fi
}

expect_success "$runner" --topology same-az --phase readiness-pilot --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --validate-only
grep -Fq 'warmups=1 repetitions=3 blocks=1 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
max_experiment_id="$(printf 'x%.0s' {1..47})"
too_long_experiment_id="${max_experiment_id}x"
expect_success "$runner" --topology same-az --phase readiness-pilot --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]/contract-test/$max_experiment_id}" --validate-only
expect_failure "$runner" --topology same-az --phase readiness-pilot --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]/contract-test/$too_long_experiment_id}" --validate-only
grep -Fq 'experiment id must be at most 47 characters' "$fixture/stderr"
expect_success "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --validate-only
grep -Fq 'warmups=10 repetitions=1000 blocks=10 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
expect_success "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --acs-trace-schema bloc-acs-trace/v1 --validate-only
grep -Fq 'warmups=5 repetitions=30 blocks=3 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
grep -Fq 'acs_trace_schema=bloc-acs-trace/v1' "$fixture/stdout"
grep -Fq 'stream_mode=fresh' "$fixture/stdout"
expect_success "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent --acs-trace-schema bloc-acs-trace/v2 --validate-only
grep -Fq 'stream_mode=persistent' "$fixture/stdout"
grep -Fq 'acs_trace_schema=bloc-acs-trace/v2' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent --acs-trace-schema bloc-acs-trace/v3 --validate-only
grep -Fq 'stream_mode=persistent' "$fixture/stdout"
grep -Fq 'acs_trace_schema=bloc-acs-trace/v3' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --acs-trace-schema bloc-acs-trace/v3 --validate-only
grep -Fq 'warmups=5 repetitions=30 blocks=3 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
grep -Fq 'stream_mode=persistent-lanes' "$fixture/stdout"
grep -Fq 'acs_trace_schema=bloc-acs-trace/v3' "$fixture/stdout"
expect_success "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --validate-only
grep -Fq 'warmups=10 repetitions=1000 blocks=10 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
grep -Fq 'stream_mode=persistent-lanes' "$fixture/stdout"
grep -Fq 'acs_trace_schema=disabled' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase latency --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" \
  --stream-mode persistent-lanes --validate-only
grep -Fq 'stream_mode=persistent-lanes' "$fixture/stdout"
grep -Fq 'acs_trace_schema=disabled' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase resource --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" --validate-only
grep -Fq 'warmups=0 repetitions=1000 blocks=10 sampler=on batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"

expect_success "$runner" --topology same-az --phase extension-pilot --batch-size 8 --bundle-root "$fixture/n10" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --validate-only
grep -Fq 'warmups=5 repetitions=30 blocks=3 sampler=off batches=8 seed=20260621 deadline=12s' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --validate-only
grep -Fq 'warmups=5 repetitions=30 blocks=3 sampler=off batches=512 seed=20260621 deadline=12s' "$fixture/stdout"
grep -Fq 'bmax=512' "$fixture/stdout" || {
  echo "extension contract did not expose the validated BMax to the live lifecycle" >&2
  exit 1
}
grep -Fq 'max_combine_workers=2' "$fixture/stdout"
grep -Fq 'max_decode_workers=2' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --operator-instance-type c8i.xlarge --validate-only
grep -Fq 'operator_instance_type=c8i.xlarge' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --operator-instance-type c8i.xlarge --validate-only
for workers in 2 4; do
  expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512-$workers" --node-count 7 "${common_args[@]}" \
    --stream-mode persistent-lanes --max-combine-workers "$workers" --max-decode-workers "$workers" --operator-instance-type c8i.xlarge --validate-only
done
expect_failure "$runner" --topology same-az --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512-2" --node-count 7 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --operator-instance-type c8i.xlarge --validate-only
expect_success "$runner" --topology three-region --phase extension-full --batch-size 512 --bundle-root "$fixture/n7-b512-2" --node-count 7 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --operator-instance-type c8i.xlarge --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512-4" --node-count 7 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 2 --operator-instance-type c8i.xlarge --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 2 --operator-instance-type c8i.xlarge --validate-only
expect_success "$runner" --topology three-region --phase extension-full --batch-size 512 --bundle-root "$fixture/n4-b512-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --operator-instance-type c8i.xlarge --validate-only
for nodes in 4 7 10; do
  expect_success "$runner" --topology three-region --phase latency --bundle-root "$fixture/n${nodes}-b128-4" --node-count "$nodes" "${common_args[@]}" \
    --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --operator-instance-type c8i.xlarge --validate-only
  grep -Fq 'batches=8,32,128' "$fixture/stdout"
done
expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 8 --bundle-root "$fixture/n4-b128-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --operator-instance-type c8i.xlarge --validate-only
expect_success "$runner" --topology three-region --phase extension-full --batch-size 512 --bundle-root "$fixture/n4-b512-4" --node-count 4 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 4 --operator-instance-type c8i.xlarge --validate-only
for workers in 4 8; do
  expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n10-b512-$workers" --node-count 10 "${common_args[@]}" \
    --stream-mode persistent-lanes --max-combine-workers "$workers" --max-decode-workers "$workers" --operator-instance-type c8i.2xlarge --validate-only
done
expect_success "$runner" --topology three-region --phase extension-full --batch-size 512 --bundle-root "$fixture/n10-b512-8" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 8 --max-decode-workers 8 --operator-instance-type c8i.2xlarge --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n10-b512-8" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 8 --max-decode-workers 8 --operator-instance-type c8i.xlarge --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n10-b512-4" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 4 --max-decode-workers 2 --operator-instance-type c8i.2xlarge --validate-only
expect_success "$runner" --topology same-az --phase extension-full --batch-size 128 --bundle-root "$fixture/n10" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --validate-only
grep -Fq 'warmups=10 repetitions=1000 blocks=10 sampler=off batches=128 seed=20260621 deadline=12s' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase extension-boundary --batch-size 512 --bundle-root "$fixture/n10-b512" --node-count 10 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
grep -Fq 'warmups=10 repetitions=100 blocks=10 sampler=off batches=512 seed=20260621 deadline=12s' "$fixture/stdout"
expect_success "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" \
  --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
grep -Fq 'max_decode_workers=1' "$fixture/stdout"

# Thesis phases: C8i.2xlarge operators with matched 8/8 workers only.
for specification in '4 3' '7 5' '10 7'; do
  read -r nodes threshold <<<"$specification"
  for bmax in 128 512; do
    root="$fixture/thesis-n$nodes-b$bmax"
    mkdir -p "$root"
    printf '{"version":"bloc-campaign-bundle-v1","source_sha":"%s","bloc_image":"%s","mempool_image":"%s","n":%d,"threshold":%d,"bmax":%d,"max_combine_workers":8,"max_decode_workers":8}\n' \
      "$source_sha" "$bloc_image" "$mempool_image" "$nodes" "$threshold" "$bmax" >"$root/bundle-manifest.json"
    printf '%s\n' '{"limits":{"max_combine_workers":8,"max_decode_workers":8,"max_share_workers":8}}' >"$root/cluster-identity.json"
  done
done
thesis_args=(--stream-mode persistent-lanes --max-combine-workers 8 --max-decode-workers 8 --operator-instance-type c8i.2xlarge --validate-only)
for nodes in 4 7 10; do
  thesis_cell=(--node-count "$nodes" "${common_args[@]}" "${thesis_args[@]}")
  expect_success "$runner" --topology three-region --phase thesis-matrix --bundle-root "$fixture/thesis-n$nodes-b128" "${thesis_cell[@]}"
  grep -Fq 'warmups=10 repetitions=100 blocks=10 sampler=off batches=8,32,128 seed=20260621 deadline=12s' "$fixture/stdout"
  grep -Fxq 'fault=none' "$fixture/stdout"
  grep -Fxq 'slot_interval=none' "$fixture/stdout"
  expect_success "$runner" --topology three-region --phase thesis-matrix --batch-size 512 --bundle-root "$fixture/thesis-n$nodes-b512" "${thesis_cell[@]}"
  grep -Fq 'warmups=10 repetitions=100 blocks=10 sampler=off batches=512 seed=20260621 deadline=12s' "$fixture/stdout"
  expect_success "$runner" --topology three-region --phase thesis-tail --bundle-root "$fixture/thesis-n$nodes-b128" "${thesis_cell[@]}"
  grep -Fq 'warmups=10 repetitions=350 blocks=10 sampler=off batches=32,128 seed=20260621 deadline=12s' "$fixture/stdout"
  for batches in 8,32,128 512; do
    interval_batch=() bmax=128
    [[ "$batches" != 512 ]] || { interval_batch=(--batch-size 512); bmax=512; }
    expect_success "$runner" --topology three-region --phase thesis-interval ${interval_batch[@]+"${interval_batch[@]}"} --bundle-root "$fixture/thesis-n$nodes-b$bmax" "${thesis_cell[@]}"
    grep -Fq "warmups=1 repetitions=100 blocks=10 sampler=off batches=$batches seed=20260621 deadline=12s" "$fixture/stdout"
    grep -Fxq 'slot_interval=12s' "$fixture/stdout"
  done
  for topology in same-az wide-region; do
    expect_success "$runner" --topology "$topology" --phase thesis-regions --bundle-root "$fixture/thesis-n$nodes-b128" "${thesis_cell[@]}"
    grep -Fq 'warmups=10 repetitions=100 blocks=10 sampler=off batches=32,128 seed=20260621 deadline=12s' "$fixture/stdout"
  done
  case "$nodes" in 4) faulty=3 ;; 7) faulty=5,6 ;; 10) faulty=7,8,9 ;; esac
  for fault in omit-proposal withhold-share corrupt-share; do
    expect_success "$runner" --topology three-region --phase thesis-faults --fault "$fault" --bundle-root "$fixture/thesis-n$nodes-b128" "${thesis_cell[@]}"
    grep -Fq 'warmups=10 repetitions=100 blocks=10 sampler=off batches=128 seed=20260621 deadline=12s' "$fixture/stdout"
    grep -Fxq "fault=$fault" "$fixture/stdout"
    grep -Fxq "faulty_operators=$faulty" "$fixture/stdout"
    minimum=exact
    [[ "$fault" != omit-proposal ]] || case "$nodes" in 4) minimum=86 ;; 7) minimum=78 ;; 10) minimum=76 ;; esac
    grep -Fxq "min_selected=$minimum" "$fixture/stdout"
  done
done
thesis_n4=(--bundle-root "$fixture/thesis-n4-b128" --node-count 4 "${common_args[@]}" "${thesis_args[@]}")
expect_failure "$runner" --topology same-az --phase thesis-matrix "${thesis_n4[@]}"
grep -Fq 'thesis-matrix requires three-region' "$fixture/stderr"
expect_failure "$runner" --topology three-region --phase thesis-matrix --batch-size 32 "${thesis_n4[@]}"
grep -Fq 'thesis-matrix accepts only batch size 512' "$fixture/stderr"
expect_failure "$runner" --topology three-region --phase thesis-interval --batch-size 32 "${thesis_n4[@]}"
expect_failure "$runner" --topology same-az --phase thesis-interval "${thesis_n4[@]}"
expect_failure "$runner" --topology wide-region --phase thesis-tail "${thesis_n4[@]}"
expect_failure "$runner" --topology three-region --phase thesis-regions "${thesis_n4[@]}"
grep -Fq 'thesis-regions requires same-az or wide-region' "$fixture/stderr"
expect_failure "$runner" --topology wide-region --phase latency "${thesis_n4[@]}"
grep -Fq 'wide-region is restricted to thesis-regions' "$fixture/stderr"
expect_failure "$runner" --topology same-az --phase extension-boundary --batch-size 128 "${thesis_n4[@]}"
expect_failure "$runner" --topology three-region --phase thesis-faults "${thesis_n4[@]}"
grep -Fq 'thesis-faults requires --fault' "$fixture/stderr"
expect_failure "$runner" --topology three-region --phase thesis-faults --fault crash "${thesis_n4[@]}"
grep -Fq 'thesis-faults requires --fault' "$fixture/stderr"
expect_failure "$runner" --topology three-region --phase thesis-matrix --fault omit-proposal "${thesis_n4[@]}"
grep -Fq 'fault injection is restricted to thesis-faults' "$fixture/stderr"
expect_failure "$runner" --topology three-region --phase thesis-matrix --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
grep -Fq 'thesis phases require c8i.2xlarge operators with 8/8 workers' "$fixture/stderr"

cp "$fixture/thesis-n4-b128/cluster-identity.json" "$fixture/thesis-identity.saved"
printf '%s\n' '{"limits":{"max_combine_workers":8,"max_decode_workers":8}}' >"$fixture/thesis-n4-b128/cluster-identity.json"
expect_failure "$runner" --topology three-region --phase thesis-matrix "${thesis_n4[@]}"
grep -Fq 'thesis bundles require 8 share workers' "$fixture/stderr"
mv "$fixture/thesis-identity.saved" "$fixture/thesis-n4-b128/cluster-identity.json"

thesis_plan="$fixture/thesis-plan.json"
"$repo_root/deploy/ec2/plan-final-thesis-matrix.sh" >"$thesis_plan"
"$repo_root/deploy/ec2/plan-final-thesis-matrix.sh" | cmp - "$thesis_plan"
jq -e '
  def slots($phase): [.runs[] | select(.phase == $phase) | .repetitions * (.batches | length)] | add;
  def observations($n; $b): [.runs[] | select(.topology == "three-region" and .fault_mode == "none" and .node_count == $n and (.batches | index($b))) | .repetitions] | add;
  . as $plan |
  .schema_version == "bloc-thesis-plan-v1" and
  (.runs | length) == 39 and ([.runs[].id] | unique | length) == 39 and
  all(.runs[]; (.id | startswith("bloc-ec2-thesis-")) and (.id | length) <= 44) and
  slots("thesis-matrix") == 3600 and slots("thesis-tail") == 4200 and
  slots("thesis-regions") == 1200 and slots("thesis-faults") == 900 and
  all([4,7,10][]; . as $n | ($plan | observations($n; 8)) == 300 and ($plan | observations($n; 512)) == 300 and
    ($plan | observations($n; 32)) == 1000 and ($plan | observations($n; 128)) == 1000) and
  .configuration.max_share_workers == 8 and
  .required_vcpus == {"us-east-1":82,"eu-west-1":24,"eu-central-1":24,"ap-northeast-1":24}
' "$thesis_plan" >/dev/null
interval_plan="$fixture/interval-plan.json"
"$repo_root/deploy/ec2/plan-final-thesis-matrix.sh" --slot-interval >"$interval_plan"
jq -e '
  .schema_version == "bloc-thesis-plan-v1" and .configuration.slot_interval == "12s" and
  (.runs | length) == 6 and ([.runs[].id] | unique | length) == 6 and
  all(.runs[]; .phase == "thesis-interval" and .topology == "three-region" and .warmups == 1 and .repetitions == 100 and (.id | length) <= 44) and
  ([.runs[] | {n:.node_count,b:.batches[]}] | unique | length) == 12
' "$interval_plan" >/dev/null
expect_failure "$repo_root/deploy/ec2/plan-final-thesis-matrix.sh" --unknown
# Every planned launch must satisfy the live runner contract.
while IFS=$'\t' read -r id topology phase nodes bmax batch fault; do
  planned=(--topology "$topology" --phase "$phase" --bundle-root "$fixture/thesis-n$nodes-b$bmax" --node-count "$nodes")
  [[ "$batch" == - ]] || planned+=(--batch-size "$batch")
  [[ "$fault" == none ]] || planned+=(--fault "$fault")
  expect_success "$runner" "${planned[@]}" "${common_args[@]/contract-test/$id}" "${thesis_args[@]}"
done < <(jq -r '.runs[] | [.id,.topology,.phase,.node_count,.bmax,(if .batches == [512] then 512 else "-" end),.fault_mode] | @tsv' "$thesis_plan" "$interval_plan")

expect_success "$same_wrapper" --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --validate-only
grep -Fq 'topology=same-az' "$fixture/stdout"
expect_success "$three_wrapper" --phase latency --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" --validate-only
grep -Fq 'topology=three-region' "$fixture/stdout"
expect_success "$same_wrapper" --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" \
  --acs-trace-schema bloc-acs-trace/v1 --validate-only
expect_success "$three_wrapper" --phase latency --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" \
  --acs-trace-schema bloc-acs-trace/v1 --validate-only

expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]/$source_sha/0000000000000000000000000000000000000000}" --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]/$bloc_image/$mempool_image}" --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 --source-sha "$source_sha" --bloc-image bloc-node:latest --mempool-image "$mempool_image" --experiment-id invalid --admin-cidr 127.0.0.1/32 --aws-profile default --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]/us-east-1/eu-west-1}" --validate-only
expect_failure "$runner" --topology same-az --phase readiness-pilot --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n10" --node-count 10 "${common_args[@]}" --validate-only
expect_failure "$runner" --topology same-az --phase extension-pilot --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
expect_failure "$runner" --topology same-az --phase extension-pilot --batch-size 8 --bundle-root "$fixture/n10" --node-count 10 "${common_args[@]}" --validate-only
grep -Fq 'extension phases require trace-off persistent-lanes' "$fixture/stderr"
expect_failure "$runner" --topology same-az --phase extension-pilot --batch-size 128 --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
expect_failure "$runner" --topology same-az --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
expect_failure "$runner" --topology same-az --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 10 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 1 --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 0 --validate-only
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 65 --validate-only
cp "$fixture/n7-b512/bundle-manifest.json" "$fixture/n7-b512/bundle-manifest.json.decode.saved"
jq '.max_decode_workers = null' "$fixture/n7-b512/bundle-manifest.json" >"$fixture/n7-b512/bundle-manifest.json.tmp"
mv "$fixture/n7-b512/bundle-manifest.json.tmp" "$fixture/n7-b512/bundle-manifest.json"
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
mv "$fixture/n7-b512/bundle-manifest.json.decode.saved" "$fixture/n7-b512/bundle-manifest.json"
cp "$fixture/n7-b512/cluster-identity.json" "$fixture/n7-b512/cluster-identity.json.decode.saved"
printf '%s\n' '{"limits":{"max_combine_workers":2,"max_decode_workers":false}}' >"$fixture/n7-b512/cluster-identity.json"
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n7-b512" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
mv "$fixture/n7-b512/cluster-identity.json.decode.saved" "$fixture/n7-b512/cluster-identity.json"
cp "$fixture/n4-b512/cluster-identity.json" "$fixture/n4-b512/cluster-identity.json.decode.saved"
printf '%s\n' '{"limits":{"max_combine_workers":2,"max_decode_workers":1}}' >"$fixture/n4-b512/cluster-identity.json"
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --max-decode-workers 2 --validate-only
mv "$fixture/n4-b512/cluster-identity.json.decode.saved" "$fixture/n4-b512/cluster-identity.json"
cp "$fixture/n4-b512/cluster-identity.json" "$fixture/n4-b512/cluster-identity.json.saved"
printf '%s\n' '{"limits":{"max_combine_workers":1}}' >"$fixture/n4-b512/cluster-identity.json"
expect_failure "$runner" --topology three-region --phase extension-pilot --batch-size 512 --bundle-root "$fixture/n4-b512" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --max-combine-workers 2 --validate-only
mv "$fixture/n4-b512/cluster-identity.json.saved" "$fixture/n4-b512/cluster-identity.json"
expect_failure "$runner" --topology same-az --phase extension-full --batch-size 32 --bundle-root "$fixture/n10" --node-count 10 "${common_args[@]}" --stream-mode persistent-lanes --acs-trace-schema bloc-acs-trace/v3 --validate-only
expect_failure "$runner" --topology same-az --phase latency --batch-size 8 --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --warmups 1 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}"
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --validate-only --execute-live
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --unknown value --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --acs-trace-schema bloc-acs-trace/v999 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode reuse --acs-trace-schema bloc-acs-trace/v2 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent --acs-trace-schema bloc-acs-trace/v1 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --acs-trace-schema bloc-acs-trace/v2 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent --acs-trace-schema bloc-acs-trace/v3 --validate-only
expect_failure "$runner" --topology three-region --phase latency --bundle-root "$fixture/n7" --node-count 7 "${common_args[@]}" --stream-mode persistent-lanes --acs-trace-schema bloc-acs-trace/v3 --validate-only
expect_failure "$runner" --topology three-region --phase readiness-pilot --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode persistent-lanes --acs-trace-schema bloc-acs-trace/v3 --validate-only
expect_failure "$runner" --topology three-region --phase latency --bundle-root "$fixture/n4" --node-count 4 "${common_args[@]}" --stream-mode fresh --acs-trace-schema bloc-acs-trace/v3 --validate-only
expect_failure "$runner" --topology same-az --phase latency --bundle-root

[[ ! -s "$call_log" ]] || { echo "validate-only invoked lifecycle tools" >&2; cat "$call_log" >&2; exit 1; }
echo "final campaign contract tests passed"
