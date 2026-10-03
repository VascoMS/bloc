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
