#!/usr/bin/env bash
set -Eeuo pipefail

# Keep this runner compatible with the Bash 3.2 shipped by macOS.

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
# shellcheck source=../../scripts/lib/campaign-common.sh
source "$repo_root/scripts/lib/campaign-common.sh"

usage() {
  cat <<'EOF'
Usage: bash bloc-node/scripts/run-parallel-decode-campaign.sh --campaign-id ID [options]

Options:
  --resume         Continue a retained campaign without rerunning completed stages
  --report-only    Rebuild summaries and the candidate decision from retained artifacts
  --validate-only  Validate arguments and dependencies without writing or running
EOF
}

campaign_id=""
resume=0
report_only=0
validate_only=0

bloc_validate_flag_values "$@"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --campaign-id) campaign_id="$2"; shift 2 ;;
    --resume) resume=1; shift ;;
    --report-only) report_only=1; shift ;;
    --validate-only) validate_only=1; shift ;;
    *) usage; bloc_usage_error "unknown argument: $1" ;;
  esac
done

[[ -n "$campaign_id" ]] || bloc_usage_error "--campaign-id is required"
bloc_validate_id "$campaign_id" CampaignId
[[ "$report_only" -eq 0 || "$resume" -eq 1 ]] || bloc_usage_error "--report-only requires --resume"
for command in go git python3; do bloc_require_cmd "$command"; done
bloc_require_dir "$repo_root/bte/btd-impl-main"
bloc_require_dir "$repo_root/bloc-node"

if [[ "$validate_only" -eq 1 ]]; then
  bloc_validate_only_message "run-parallel-decode-campaign.sh"
  exit 0
fi

campaign_root="$repo_root/results/local/parallel-decode/$campaign_id"
bte_root="$repo_root/bte/btd-impl-main"
node_root="$repo_root/bloc-node"
benchmark_log="$campaign_root/benchmark/decode-b512.txt"
control_root="$campaign_root/smoke/control"
candidate_root="$campaign_root/smoke/candidate"
commands_file="$campaign_root/commands.txt"

if [[ -e "$campaign_root" && "$resume" -ne 1 ]]; then
  bloc_die "campaign already exists; use --resume: $campaign_root"
fi
if [[ ! -d "$campaign_root" && "$resume" -eq 1 ]]; then
  bloc_die "cannot resume missing campaign: $campaign_root"
fi
mkdir -p "$campaign_root/benchmark" "$campaign_root/smoke"
[[ "$resume" -eq 1 && -f "$commands_file" ]] || : >"$commands_file"

run_logged() {
  local working_dir="$1" log_file="$2"; shift 2
  bloc_run_logged "$commands_file" "$log_file" "$working_dir" "$@"
}

benchmark_complete() {
  python3 - "$benchmark_log" <<'PY'
import re
import sys
from collections import Counter
from pathlib import Path

path = Path(sys.argv[1])
if not path.is_file():
    raise SystemExit(1)
pattern = re.compile(r"^BenchmarkDecodeBatchBoundedB512/n(?P<n>4|7|10)-t(?P<t>3|5|7)/workers-(?P<w>1|2|4|8)(?:-\d+)?\s+\d+\s+[0-9.]+\s+ns/op(?:\s+[0-9.]+\s+ciphertexts)?(?P<metrics>.*?)\s+\d+\s+B/op\s+\d+\s+allocs/op$")
samples = Counter()
for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
    match = pattern.match(line)
    if not match:
        continue
    workers = int(match.group("w"))
    metrics = match.group("metrics")
    configured = re.search(r"\s([0-9.]+)\s+configured_workers\b", metrics)
    effective = re.search(r"\s([0-9.]+)\s+effective_workers\b", metrics)
    if not configured or not effective or int(float(configured.group(1))) != workers or int(float(effective.group(1))) != workers:
        raise SystemExit(1)
    samples[(int(match.group("n")), int(match.group("t")), workers)] += 1
expected = {(n, t, workers) for n, t in ((4, 3), (7, 5), (10, 7)) for workers in (1, 2, 4, 8)}
raise SystemExit(0 if set(samples) == expected and all(samples[key] == 30 for key in expected) else 1)
PY
}

smoke_complete() {
  local root="$1" workers="$2" experiment="$3"
  python3 - "$root" "$workers" "$experiment" <<'PY'
import csv
import json
import sys
from collections import defaultdict
from pathlib import Path

root = Path(sys.argv[1])
workers = int(sys.argv[2])
experiment = sys.argv[3]
manifest_path = root / "manifest.json"
rows_path = root / "run_measurements.csv"
if not manifest_path.is_file() or not rows_path.is_file():
    raise SystemExit(1)
try:
    manifest = json.loads(manifest_path.read_text(encoding="utf-8-sig"))
except (OSError, ValueError):
    raise SystemExit(1)
expected = {
    "schema_version": "bloc-eval-suite/v3", "stream_mode": "persistent-lanes",
    "experiment_id": experiment, "status": "complete", "valid": True,
    "seed": 20260621, "warmups": 1, "repetitions": 3, "repetition_blocks": 1,
    "planned_runs": 12, "bmax": 512, "max_combine_workers": 2,
    "max_decode_workers": workers, "timeout": "1m30s", "deadline": "12s",
    "execution_mode": "persistent",
}
if any(manifest.get(key) != value for key, value in expected.items()):
    raise SystemExit(1)
if manifest.get("invalid_reason") not in (None, ""):
    raise SystemExit(1)
if manifest.get("planned_scenario_runs") != {"n4-b512-libp2p": 3, "n7-b512-libp2p": 3, "n10-b512-libp2p": 3}:
    raise SystemExit(1)
scenarios = {(item.get("id"), item.get("nodes"), item.get("threshold"), item.get("batch_size"), item.get("network")) for item in manifest.get("scenarios", [])}
if scenarios != {("n4-b512-libp2p", 4, 3, 512, "libp2p"), ("n7-b512-libp2p", 7, 5, 512, "libp2p"), ("n10-b512-libp2p", 10, 7, 512, "libp2p")}:
    raise SystemExit(1)
try:
    rows = list(csv.DictReader(rows_path.open(newline="", encoding="utf-8-sig")))
except OSError:
    raise SystemExit(1)
measured_groups = defaultdict(list)
warmups = {}
expected_scenarios = {4: ("n4-b512-libp2p", 3, 1), 7: ("n7-b512-libp2p", 5, 5), 10: ("n10-b512-libp2p", 7, 9)}
for row in rows:
    try:
        nodes = int(row["nodes"])
    except (KeyError, ValueError):
        raise SystemExit(1)
    if nodes not in expected_scenarios:
        raise SystemExit(1)
    scenario, threshold, first_order = expected_scenarios[nodes]
    required = {"scenario_id": scenario, "threshold": str(threshold), "batch_size": "512", "network": "libp2p", "stream_mode": "persistent-lanes", "bmax": "512", "max_combine_workers": "2", "effective_combine_workers": "2", "max_decode_workers": str(workers), "effective_decode_workers": str(workers), "success": "true", "consistent": "true", "outcome": "completed", "deadline_met": "true", "timed_out": "false", "schedule_seed": "20260621", "planned_scenario_runs": "3"}
    if any(row.get(key, "").lower() != value for key, value in required.items()):
        raise SystemExit(1)
    if row.get("phase") == "warmup":
        if nodes in warmups or row.get("iteration") != "1" or row.get("order_index") != str(first_order) or row.get("measurement_block") != "0" or row.get("block_iteration") != "1":
            raise SystemExit(1)
        warmups[nodes] = row
    elif row.get("phase") == "measured":
        measured_groups[nodes].append(row)
    else:
        raise SystemExit(1)
if set(warmups) != {4, 7, 10} or set(measured_groups) != {4, 7, 10} or len(rows) != 12 or any(len(measured_groups[nodes]) != 3 for nodes in measured_groups):
    raise SystemExit(1)
for nodes, group in measured_groups.items():
    _, _, first_order = expected_scenarios[nodes]
    for iteration, row in enumerate(sorted(group, key=lambda item: int(item["iteration"])), start=1):
        if row.get("iteration") != str(iteration) or row.get("order_index") != str(first_order + iteration) or row.get("measurement_block") != "1" or row.get("block_iteration") != str(iteration):
            raise SystemExit(1)
PY
}

preserve_incomplete_smoke() {
  local root="$1" label="$2" diagnostic_root
  [[ -e "$root" ]] || return 0
  diagnostic_root="$campaign_root/smoke/diagnostic-attempts/${label}-$(bloc_utc_stamp)"
  mkdir -p "$(dirname "$diagnostic_root")"
  mv "$root" "$diagnostic_root"
}

report_campaign() {
  python3 - "$campaign_root" "$benchmark_log" "$control_root/run_measurements.csv" "$candidate_root/run_measurements.csv" <<'PY'
import csv
import json
import math
import re
import statistics
import sys
from collections import defaultdict
from pathlib import Path

root, benchmark_path, control_path, candidate_path = map(Path, sys.argv[1:])
benchmark_pattern = re.compile(
    r"^(BenchmarkDecodeBatchBoundedB512/(n(?P<n>4|7|10)-t(?P<t>3|5|7))/workers-(?P<w>1|2|4|8))(?:-\d+)?\s+\d+\s+(?P<ns>[0-9.]+)\s+ns/op(?:\s+[0-9.]+\s+ciphertexts)?(?P<metrics>.*?)\s+(?P<bytes>\d+)\s+B/op\s+(?P<allocs>\d+)\s+allocs/op$"
)

def type7(values, probability):
    values = sorted(values)
    if not values:
        raise ValueError("cannot calculate a quantile of an empty sample")
    if len(values) == 1:
        return values[0]
    position = (len(values) - 1) * probability
    lower = math.floor(position)
    upper = math.ceil(position)
    if lower == upper:
        return values[lower]
    return values[lower] + (position - lower) * (values[upper] - values[lower])

def median(values):
    return statistics.median(values)

benchmarks = defaultdict(list)
for line in benchmark_path.read_text(encoding="utf-8", errors="replace").splitlines():
    match = benchmark_pattern.match(line)
    if not match:
        continue
    metrics = match.group("metrics")
    configured = re.search(r"\s([0-9.]+)\s+configured_workers\b", metrics)
    effective = re.search(r"\s([0-9.]+)\s+effective_workers\b", metrics)
    if not configured or not effective:
        raise ValueError(f"benchmark worker metrics are missing: {line}")
    workers = int(match.group("w"))
    if int(float(configured.group(1))) != workers or int(float(effective.group(1))) != workers:
        raise ValueError(f"benchmark worker metrics do not match {workers}: {line}")
    key = (int(match.group("n")), int(match.group("t")), workers)
    benchmarks[key].append((float(match.group("ns")), int(match.group("bytes")), int(match.group("allocs"))))

expected_benchmarks = {(n, t, workers) for n, t in ((4, 3), (7, 5), (10, 7)) for workers in (1, 2, 4, 8)}
if set(benchmarks) != expected_benchmarks:
    raise ValueError(f"benchmark leaves = {sorted(benchmarks)}, want {sorted(expected_benchmarks)}")

scaling_rows = []
scaling = {}
for key in sorted(benchmarks):
    samples = benchmarks[key]
    if len(samples) != 30:
        raise ValueError(f"benchmark {key} has {len(samples)} samples, want 30")
    ns = [sample[0] for sample in samples]
    byte_values = [sample[1] for sample in samples]
    allocations = [sample[2] for sample in samples]
    n, threshold, workers = key
    row = {
        "nodes": n,
        "threshold": threshold,
        "workers": workers,
        "samples": len(samples),
        "p50_ns_per_op": round(type7(ns, 0.50), 2),
        "p95_ns_per_op": round(type7(ns, 0.95), 2),
        "median_bytes_per_op": round(median(byte_values), 2),
        "median_allocs_per_op": round(median(allocations), 2),
    }
    scaling[key] = row
    scaling_rows.append(row)

with (root / "decode-scaling.csv").open("w", newline="", encoding="utf-8") as handle:
    writer = csv.DictWriter(handle, fieldnames=list(scaling_rows[0]))
    writer.writeheader()
    writer.writerows(scaling_rows)

def read_smoke(path, label, workers):
    groups = defaultdict(list)
    with path.open(newline="", encoding="utf-8-sig") as handle:
        for row in csv.DictReader(handle):
            if row.get("phase") == "measured":
                groups[int(row["nodes"])].append(row)
    if set(groups) != {4, 7, 10}:
        raise ValueError(f"{label} smoke scenarios = {sorted(groups)}, want [4, 7, 10]")
    summaries = {}
    for nodes in (4, 7, 10):
        rows = groups[nodes]
        if len(rows) != 3:
            raise ValueError(f"{label} n{nodes} has {len(rows)} measured rows, want 3")
        for row in rows:
            required = {
                "batch_size": "512", "bmax": "512", "max_combine_workers": "2",
                "effective_combine_workers": "2", "max_decode_workers": str(workers),
                "effective_decode_workers": str(workers), "success": "true", "consistent": "true",
                "deadline_met": "true", "timed_out": "false",
            }
            for field, wanted in required.items():
                if row.get(field, "").lower() != wanted:
                    raise ValueError(f"{label} n{nodes} {field}={row.get(field)!r}, want {wanted!r}")
        summaries[nodes] = {
            "samples": len(rows),
            "total_slot_p50_us": round(type7([float(row["total_slot_us"]) for row in rows], 0.50), 2),
            "ciphertext_decode_p50_us": round(type7([float(row["ciphertext_decode_us"]) for row in rows], 0.50), 2),
        }
    return summaries

control = read_smoke(control_path, "control", 1)
candidate = read_smoke(candidate_path, "candidate", 2)

failed_gates = []
committee_gates = []
for nodes, threshold in ((4, 3), (7, 5), (10, 7)):
    baseline = scaling[(nodes, threshold, 1)]
    worker_two = scaling[(nodes, threshold, 2)]
    gates = {
        "decode_p50_improved": worker_two["p50_ns_per_op"] < baseline["p50_ns_per_op"],
        "bytes_within_10_percent": worker_two["median_bytes_per_op"] <= baseline["median_bytes_per_op"] * 1.10,
        "allocations_within_10_percent": worker_two["median_allocs_per_op"] <= baseline["median_allocs_per_op"] * 1.10,
        "total_slot_p50_regression_within_5_percent": candidate[nodes]["total_slot_p50_us"] <= control[nodes]["total_slot_p50_us"] * 1.05,
    }
    for gate, passed in gates.items():
        if not passed:
            failed_gates.append(f"n{nodes}/{gate}")
    committee_gates.append({
        "nodes": nodes,
        "threshold": threshold,
        "control": control[nodes],
        "candidate": candidate[nodes],
        "worker_one": baseline,
        "worker_two": worker_two,
        "gates": gates,
    })

decision = {
    "schema_version": 1,
    "scope": "local-only B=512 bounded ciphertext-decode implementation comparison",
    "aws_authorized": False,
    "deployment_candidate": not failed_gates,
    "failed_gates": failed_gates,
    "criteria": {
        "decode_p50": "worker two must improve every committee",
        "allocation_growth": "worker-two median bytes/op and allocs/op may grow by at most 10 percent per committee",
        "integrated_total_slot": "worker-two total-slot p50 may regress by at most 5 percent per committee",
    },
    "committees": committee_gates,
}
(root / "decision.json").write_text(json.dumps(decision, indent=2) + "\n", encoding="utf-8")
PY
}

write_manifest_and_checksums() {
  python3 - "$campaign_root" "$campaign_id" "$repo_root" "$commands_file" <<'PY'
import hashlib
import json
import platform
import subprocess
import sys
from datetime import datetime, timezone
from pathlib import Path

root, campaign_id, repo, commands = map(Path, sys.argv[1:])
campaign_id = str(campaign_id)
repo = str(repo)
manifest = {
    "schema_version": 1,
    "campaign_id": campaign_id,
    "scope": "local-only B=512 bounded ciphertext-decode implementation comparison",
    "aws_allocated": False,
    "source_sha": subprocess.check_output(["git", "-C", repo, "rev-parse", "HEAD"], text=True).strip(),
    "git_status": [line for line in subprocess.check_output(["git", "-C", repo, "status", "--short"], text=True).splitlines() if line],
    "go_version": subprocess.check_output(["go", "version"], text=True).strip(),
    "go_env": {"goos": subprocess.check_output(["go", "env", "GOOS"], text=True).strip(), "goarch": subprocess.check_output(["go", "env", "GOARCH"], text=True).strip()},
    "os": platform.platform(),
    "processor": platform.machine(),
    "gomaxprocs": {"benchmark": 8, "smokes": 2},
    "benchmark": {"name": "BenchmarkDecodeBatchBoundedB512", "samples_per_leaf": 30, "committees": [[4, 3], [7, 5], [10, 7]], "workers": [1, 2, 4, 8]},
    "smokes": {"node_counts": [4, 7, 10], "batch_size": 512, "bmax": 512, "max_combine_workers": 2, "control_max_decode_workers": 1, "candidate_max_decode_workers": 2, "warmups": 1, "repetitions": 3, "repetition_blocks": 1, "stream_mode": "persistent-lanes", "timeout": "90s", "deadline": "12s", "seed": 20260621},
    "created_at": datetime.now(timezone.utc).isoformat(),
    "commands": commands.read_text(encoding="utf-8").splitlines(),
}
(root / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")
entries = []
for path in sorted(item for item in root.rglob("*") if item.is_file() and item.name != "checksums.sha256"):
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    entries.append(f"{digest}  {path.relative_to(root)}")
(root / "checksums.sha256").write_text("\n".join(entries) + "\n", encoding="utf-8")
PY
}

if [[ "$report_only" -eq 0 ]]; then
  if [[ "$resume" -ne 1 ]] || ! benchmark_complete; then
    run_logged "$bte_root" "$benchmark_log" env GOMAXPROCS=8 go test ./be -run '^$' -bench '^BenchmarkDecodeBatchBoundedB512$' -benchtime=1x -count=30 -benchmem -timeout=90m || bloc_die "decode benchmark failed"
  fi
  if [[ "$resume" -ne 1 ]] || ! smoke_complete "$control_root" 1 parallel-decode-control; then
    [[ "$resume" -eq 1 ]] && preserve_incomplete_smoke "$control_root" control
    run_logged "$node_root" "$campaign_root/smoke/control.log" env GOMAXPROCS=2 go run ./cmd/bloc-node eval-suite --execution-mode persistent --node-counts 4,7,10 --batch-sizes 512 --bmax 512 --max-combine-workers 2 --max-decode-workers 1 --warmups 1 --repetitions 3 --repetition-blocks 1 --stream-mode persistent-lanes --timeout 90s --deadline 12s --seed 20260621 --experiment-id parallel-decode-control --out-dir "$control_root" || bloc_die "control smoke failed"
    smoke_complete "$control_root" 1 parallel-decode-control || bloc_die "control smoke did not produce a complete artifact"
  fi
  if [[ "$resume" -ne 1 ]] || ! smoke_complete "$candidate_root" 2 parallel-decode-candidate; then
    [[ "$resume" -eq 1 ]] && preserve_incomplete_smoke "$candidate_root" candidate
    run_logged "$node_root" "$campaign_root/smoke/candidate.log" env GOMAXPROCS=2 go run ./cmd/bloc-node eval-suite --execution-mode persistent --node-counts 4,7,10 --batch-sizes 512 --bmax 512 --max-combine-workers 2 --max-decode-workers 2 --warmups 1 --repetitions 3 --repetition-blocks 1 --stream-mode persistent-lanes --timeout 90s --deadline 12s --seed 20260621 --experiment-id parallel-decode-candidate --out-dir "$candidate_root" || bloc_die "candidate smoke failed"
    smoke_complete "$candidate_root" 2 parallel-decode-candidate || bloc_die "candidate smoke did not produce a complete artifact"
  fi
fi

report_campaign
write_manifest_and_checksums
printf 'parallel decode campaign retained: %s\n' "$campaign_root"
