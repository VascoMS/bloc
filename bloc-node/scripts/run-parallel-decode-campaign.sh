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
contract_file="$campaign_root/campaign-contract.json"
accepted_inputs_file="$campaign_root/accepted-inputs.json"
benchmark_log="$campaign_root/accepted/benchmark/decode-b512.txt"
control_root="$campaign_root/accepted/smoke/control"
candidate_root="$campaign_root/accepted/smoke/candidate"
commands_file="$campaign_root/commands.txt"

if [[ -e "$campaign_root" && "$resume" -ne 1 ]]; then
  bloc_die "campaign already exists; use --resume: $campaign_root"
fi
if [[ ! -d "$campaign_root" && "$resume" -eq 1 ]]; then
  bloc_die "cannot resume missing campaign: $campaign_root"
fi
mkdir -p "$campaign_root/attempts/benchmark" "$campaign_root/attempts/control" "$campaign_root/attempts/candidate" "$campaign_root/accepted/smoke" "$campaign_root/diagnostic-attempts"
[[ "$resume" -eq 1 && -f "$commands_file" ]] || : >"$commands_file"

create_contract() {
  [[ -z "$(git -C "$repo_root" status --porcelain)" ]] || bloc_die "campaign source must be clean before creating its contract"
  python3 - "$contract_file" "$campaign_id" "$repo_root" <<'PY'
import json, platform, subprocess, sys
from datetime import datetime, timezone
from pathlib import Path
path, campaign_id, repo = map(Path, sys.argv[1:])
contract = {
  "schema_version": 1, "campaign_id": str(campaign_id),
  "created_at": datetime.now(timezone.utc).isoformat(),
  "source_sha": subprocess.check_output(["git", "-C", str(repo), "rev-parse", "HEAD"], text=True).strip(),
  "runner": "bloc-node/scripts/run-parallel-decode-campaign.sh",
  "platform": {"go_version": subprocess.check_output(["go", "version"], text=True).strip(), "goos": subprocess.check_output(["go", "env", "GOOS"], text=True).strip(), "goarch": subprocess.check_output(["go", "env", "GOARCH"], text=True).strip(), "os": platform.platform(), "machine": platform.machine()},
  "benchmark": {"name": "BenchmarkDecodeBatchBoundedB512", "samples_per_leaf": 30, "committees": [[4,3],[7,5],[10,7]], "workers": [1,2,4,8], "gomaxprocs": 8, "go_timeout": "90m"},
  "smokes": {"node_counts": [4,7,10], "batch_size": 512, "bmax": 512, "max_combine_workers": 2, "control_max_decode_workers": 1, "candidate_max_decode_workers": 2, "warmups": 1, "repetitions": 3, "repetition_blocks": 1, "stream_mode": "persistent-lanes", "execution_mode": "persistent", "harness_timeout": "90s", "deadline": "12s", "seed": 20260621, "gomaxprocs": 2},
}
path.write_text(json.dumps(contract, indent=2) + "\n", encoding="utf-8")
PY
}

validate_contract() {
  [[ -f "$contract_file" ]] || bloc_die "campaign has no immutable contract and cannot be resumed or re-attested"
  if [[ -n "$(git -C "$repo_root" status --porcelain)" ]]; then
    bloc_die "campaign checkout is dirty; contract validation requires the original clean source"
  fi
  python3 - "$contract_file" "$campaign_id" "$repo_root" <<'PY'
import json, platform, subprocess, sys
from pathlib import Path
path, campaign_id, repo = map(Path, sys.argv[1:])
try: contract = json.loads(path.read_text(encoding="utf-8"))
except (OSError, ValueError): raise SystemExit("invalid campaign contract")
source_sha = subprocess.check_output(["git", "-C", str(repo), "rev-parse", "HEAD"], text=True).strip()
current = {"go_version": subprocess.check_output(["go", "version"], text=True).strip(), "goos": subprocess.check_output(["go", "env", "GOOS"], text=True).strip(), "goarch": subprocess.check_output(["go", "env", "GOARCH"], text=True).strip(), "os": platform.platform(), "machine": platform.machine()}
want_smokes = {"node_counts":[4,7,10],"batch_size":512,"bmax":512,"max_combine_workers":2,"control_max_decode_workers":1,"candidate_max_decode_workers":2,"warmups":1,"repetitions":3,"repetition_blocks":1,"stream_mode":"persistent-lanes","execution_mode":"persistent","harness_timeout":"90s","deadline":"12s","seed":20260621,"gomaxprocs":2}
want_benchmark = {"name":"BenchmarkDecodeBatchBoundedB512","samples_per_leaf":30,"committees":[[4,3],[7,5],[10,7]],"workers":[1,2,4,8],"gomaxprocs":8,"go_timeout":"90m"}
if contract.get("schema_version") != 1 or contract.get("campaign_id") != str(campaign_id) or not contract.get("created_at") or contract.get("source_sha") != source_sha or contract.get("runner") != "bloc-node/scripts/run-parallel-decode-campaign.sh" or contract.get("platform") != current or contract.get("benchmark") != want_benchmark or contract.get("smokes") != want_smokes:
    raise SystemExit("campaign contract does not match this checkout and exact campaign settings")
PY
}

if [[ "$resume" -eq 1 ]]; then validate_contract; else create_contract; fi

write_receipt() {
  local attempt="$1" stage="$2" started="$3" ended="$4" exit_code="$5" command_file="$6"
  python3 - "$attempt/receipt.json" "$stage" "$started" "$ended" "$exit_code" "$command_file" <<'PY'
import json, sys
from pathlib import Path
path, stage, started, ended, code, command = sys.argv[1:]
Path(path).write_text(json.dumps({"schema_version":1,"stage":stage,"started_at":started,"ended_at":ended,"exit_code":int(code),"command":Path(command).read_text(encoding="utf-8").rstrip("\n")}, indent=2) + "\n", encoding="utf-8")
PY
}

run_attempt() {
  local stage="$1" working_dir="$2"; shift 2
  local attempt command_file started ended status arg
  local -a command_args
  attempt="$(mktemp -d "$campaign_root/attempts/$stage/attempt.XXXXXX")"
  mkdir -p "$attempt/output"
  command_args=()
  for arg in "$@"; do
    if [[ "$arg" == "__ATTEMPT_OUTPUT__" ]]; then command_args+=("$attempt/output"); else command_args+=("$arg"); fi
  done
  command_file="$attempt/command.txt"
  printf '%q ' "${command_args[@]}" >"$command_file"; printf '\n' >>"$command_file"
  printf '%s\n' "$(cat "$command_file")" >>"$commands_file"
  started="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  set +e
  (cd "$working_dir" && "${command_args[@]}") >"$attempt/log.txt" 2>&1
  status=$?
  set -e
  ended="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  write_receipt "$attempt" "$stage" "$started" "$ended" "$status" "$command_file"
  printf '%s\n' "$attempt"
  return "$status"
}

benchmark_complete() {
  local path="$1" receipt="$2"
  python3 - "$path" "$receipt" <<'PY'
import re
import sys
from collections import Counter
from pathlib import Path

path = Path(sys.argv[1])
receipt = Path(sys.argv[2])
if not path.is_file() or not receipt.is_file():
    raise SystemExit(1)
try:
    import json
    if json.loads(receipt.read_text(encoding="utf-8")).get("exit_code") != 0:
        raise SystemExit(1)
except (OSError, ValueError):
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
lines = path.read_text(encoding="utf-8", errors="replace").splitlines()
raise SystemExit(0 if any(line.strip() == "PASS" for line in lines) and set(samples) == expected and all(samples[key] == 30 for key in expected) else 1)
PY
}

smoke_complete() {
  local root="$1" workers="$2" experiment="$3" receipt="$4"
  python3 - "$root" "$workers" "$experiment" "$receipt" <<'PY'
import csv
import json
import sys
from collections import defaultdict
from pathlib import Path

root = Path(sys.argv[1]); workers = int(sys.argv[2]); experiment = sys.argv[3]; receipt_path = Path(sys.argv[4])
manifest_path = root / "manifest.json"
rows_path = root / "run_measurements.csv"
required_files = ("manifest.json", "run_measurements.csv", "node_measurements.csv", "cluster_measurements.csv", "runs.jsonl", "scenario_summary.csv", "scenario_summary.json")
if not receipt_path.is_file() or any(not (root / item).is_file() or not (root / item).stat().st_size for item in required_files):
    raise SystemExit(1)
try:
    if json.loads(receipt_path.read_text(encoding="utf-8")).get("exit_code") != 0: raise SystemExit(1)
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
# The summary files are not sufficient evidence: bind every scheduled run to
# its node rows, JSONL record, and per-node retained result.
try:
    node_rows = list(csv.DictReader((root / "node_measurements.csv").open(newline="", encoding="utf-8-sig")))
    cluster_rows = list(csv.DictReader((root / "cluster_measurements.csv").open(newline="", encoding="utf-8-sig")))
    json_runs = [json.loads(line) for line in (root / "runs.jsonl").read_text(encoding="utf-8").splitlines() if line]
except (OSError, ValueError):
    raise SystemExit(1)
run_ids = {row.get("run_id") for row in rows}
if len(run_ids) != 12 or len(node_rows) != 84 or len(json_runs) != 12 or {row.get("run_id") for row in node_rows} != run_ids or {row.get("run_id") for row in json_runs} != run_ids:
    raise SystemExit(1)
json_by_id = {item["run_id"]: item for item in json_runs}
for row in rows:
    run_id, nodes = row.get("run_id"), int(row["nodes"])
    matching = [item for item in node_rows if item.get("run_id") == run_id]
    if len(matching) != nodes or {item.get("node_id") for item in matching} != {str(i) for i in range(nodes)}:
        raise SystemExit(1)
    node_fields = ("scenario_id", "phase", "iteration", "order_index", "measurement_block", "block_iteration", "schedule_seed", "planned_scenario_runs", "stream_mode", "max_combine_workers", "max_decode_workers", "effective_combine_workers", "effective_decode_workers", "success", "consistent", "outcome", "deadline_met", "timed_out")
    if any(item.get("metrics_finalized") != "true" or any(item.get(key) != row.get(key) for key in node_fields) for item in matching):
        raise SystemExit(1)
    run_dir = root / "runs" / run_id
    if not run_dir.is_dir() or {p.name for p in run_dir.glob("node-*-result.json")} != {"node-%d-result.json" % i for i in range(nodes)}:
        raise SystemExit(1)
    record = json_by_id[run_id]
    results = record.get("results")
    if record.get("nodes") != nodes or not isinstance(results, list) or len(results) != nodes or {item.get("node_id") for item in results if isinstance(item, dict)} != set(range(nodes)):
        raise SystemExit(1)
    text_fields = ("scenario_id", "phase", "network", "stream_mode", "outcome")
    number_fields = ("iteration", "order_index", "block_iteration", "schedule_seed", "planned_scenario_runs", "nodes", "threshold", "batch_size", "bmax", "max_combine_workers", "max_decode_workers")
    boolean_fields = ("success", "consistent", "deadline_met", "timed_out")
    if any(record.get(key) != row.get(key) for key in text_fields) or any(type(record.get(key)) is not int or record[key] != int(row[key]) for key in number_fields) or any(record.get(key) is not (row.get(key) == "true") for key in boolean_fields):
        raise SystemExit(1)
    for result in results:
        try:
            retained = json.loads((run_dir / ("node-%d-result.json" % result["node_id"])).read_text(encoding="utf-8"))
        except (OSError, ValueError, KeyError, TypeError):
            raise SystemExit(1)
        if retained != result or result.get("ciphertexts") != 512 or not isinstance(result.get("plaintexts_hex"), list) or len(result["plaintexts_hex"]) != 512:
            raise SystemExit(1)
if len(cluster_rows) != 3 or {(row.get("nodes"), row.get("threshold"), row.get("success")) for row in cluster_rows} != {("4", "3", "true"), ("7", "5", "true"), ("10", "7", "true")}:
    raise SystemExit(1)
PY
}

promote_attempt() {
  local stage="$1" attempt="$2" destination="$3" source="$4" temporary
  temporary="${destination}.promoting-$(bloc_utc_stamp)"
  mkdir -p "$(dirname "$destination")"
  if [[ -e "$destination" ]]; then mv "$destination" "$campaign_root/diagnostic-attempts/${stage}-accepted-$(bloc_utc_stamp)"; fi
  if [[ -d "$source" ]]; then cp -R "$source" "$temporary"; else cp "$source" "$temporary"; fi
  mv "$temporary" "$destination"
  cp "$attempt/receipt.json" "${destination}.receipt.json"
}

accepted_complete() {
  benchmark_complete "$benchmark_log" "${benchmark_log}.receipt.json" && \
    smoke_complete "$control_root" 1 parallel-decode-control "${control_root}.receipt.json" && \
    smoke_complete "$candidate_root" 2 parallel-decode-candidate "${candidate_root}.receipt.json"
}

write_accepted_inputs() {
  [[ -f "$accepted_inputs_file" ]] && return 0
  python3 - "$campaign_root" "$accepted_inputs_file" <<'PY'
import hashlib, json, sys
from pathlib import Path
root, output = map(Path, sys.argv[1:])
paths = [p for p in sorted((root / "accepted").rglob("*")) if p.is_file()]
payload = {"schema_version": 1, "files": {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in paths}}
output.write_text(json.dumps(payload, indent=2) + "\n", encoding="utf-8")
PY
}

validate_accepted_inputs() {
  accepted_complete || bloc_die "accepted raw campaign inputs are incomplete"
  [[ -f "$accepted_inputs_file" ]] || bloc_die "accepted raw input hash manifest is missing"
  python3 - "$campaign_root" "$accepted_inputs_file" <<'PY'
import hashlib, json, sys
from pathlib import Path
root, path = map(Path, sys.argv[1:])
try: recorded = json.loads(path.read_text(encoding="utf-8"))
except (OSError, ValueError): raise SystemExit("invalid accepted raw input hash manifest")
actual = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted((root / "accepted").rglob("*")) if p.is_file()}
if recorded.get("schema_version") != 1 or recorded.get("files") != actual: raise SystemExit("accepted raw input hashes changed")
PY
}

verify_final_checksums() {
  [[ -f "$campaign_root/checksums.sha256" ]] || bloc_die "report-only requires existing final checksums"
  python3 - "$campaign_root" <<'PY'
import hashlib, sys
from pathlib import Path
root = Path(sys.argv[1]); listed = {}
try:
    for line in (root / "checksums.sha256").read_text(encoding="utf-8").splitlines():
        digest, relative = line.split("  ", 1)
        if relative in listed or not digest or not relative: raise ValueError(relative)
        listed[relative] = digest
except ValueError: raise SystemExit("invalid final checksum manifest")
actual = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in root.rglob("*") if p.is_file() and p.name != "checksums.sha256"}
if set(listed) != set(actual): raise SystemExit("final checksum coverage drift")
for relative, digest in listed.items():
    if actual[relative] != digest: raise SystemExit("final checksum drift: " + relative)
PY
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
  python3 - "$campaign_root" "$contract_file" "$commands_file" <<'PY'
import hashlib
import json
import sys
from pathlib import Path

root, contract_path, commands = map(Path, sys.argv[1:])
contract = json.loads(contract_path.read_text(encoding="utf-8"))
manifest = {
    "schema_version": 1,
    "campaign_id": contract["campaign_id"],
    "scope": "local-only B=512 bounded ciphertext-decode implementation comparison",
    "aws_allocated": False,
    "contract": {key: contract[key] for key in ("created_at", "source_sha", "runner", "platform", "benchmark", "smokes")},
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

if [[ "$report_only" -eq 1 ]]; then
  verify_final_checksums
elif [[ "$resume" -eq 1 && -f "$campaign_root/checksums.sha256" ]]; then
  verify_final_checksums
fi

if [[ "$report_only" -eq 1 ]]; then
  validate_accepted_inputs
else
  if ! benchmark_complete "$benchmark_log" "${benchmark_log}.receipt.json"; then
    attempt="$(run_attempt benchmark "$bte_root" env GOMAXPROCS=8 go test ./be -run '^$' -bench '^BenchmarkDecodeBatchBoundedB512$' -benchtime=1x -count=30 -benchmem -timeout=90m)" || bloc_die "decode benchmark failed; attempt retained"
    benchmark_complete "$attempt/log.txt" "$attempt/receipt.json" || bloc_die "decode benchmark did not produce a complete PASS artifact; attempt retained"
    promote_attempt benchmark "$attempt" "$benchmark_log" "$attempt/log.txt"
  fi
  if ! smoke_complete "$control_root" 1 parallel-decode-control "${control_root}.receipt.json"; then
    attempt="$(run_attempt control "$node_root" env GOMAXPROCS=2 go run ./cmd/bloc-node eval-suite --execution-mode persistent --node-counts 4,7,10 --batch-sizes 512 --bmax 512 --max-combine-workers 2 --max-decode-workers 1 --warmups 1 --repetitions 3 --repetition-blocks 1 --stream-mode persistent-lanes --timeout 90s --deadline 12s --seed 20260621 --experiment-id parallel-decode-control --out-dir __ATTEMPT_OUTPUT__)" || bloc_die "control smoke failed; attempt retained"
    smoke_complete "$attempt/output" 1 parallel-decode-control "$attempt/receipt.json" || bloc_die "control smoke did not produce a complete artifact; attempt retained"
    promote_attempt control "$attempt" "$control_root" "$attempt/output"
  fi
  if ! smoke_complete "$candidate_root" 2 parallel-decode-candidate "${candidate_root}.receipt.json"; then
    attempt="$(run_attempt candidate "$node_root" env GOMAXPROCS=2 go run ./cmd/bloc-node eval-suite --execution-mode persistent --node-counts 4,7,10 --batch-sizes 512 --bmax 512 --max-combine-workers 2 --max-decode-workers 2 --warmups 1 --repetitions 3 --repetition-blocks 1 --stream-mode persistent-lanes --timeout 90s --deadline 12s --seed 20260621 --experiment-id parallel-decode-candidate --out-dir __ATTEMPT_OUTPUT__)" || bloc_die "candidate smoke failed; attempt retained"
    smoke_complete "$attempt/output" 2 parallel-decode-candidate "$attempt/receipt.json" || bloc_die "candidate smoke did not produce a complete artifact; attempt retained"
    promote_attempt candidate "$attempt" "$candidate_root" "$attempt/output"
  fi
fi

write_accepted_inputs
validate_accepted_inputs
report_campaign
write_manifest_and_checksums
printf 'parallel decode campaign retained: %s\n' "$campaign_root"
