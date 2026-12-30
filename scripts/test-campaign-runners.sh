#!/usr/bin/env bash
set -Eeuo pipefail
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

scripts=(
  scripts/lib/campaign-common.sh scripts/lib/m3-matrix.sh
  bloc-node/scripts/demo-local.sh bloc-node/scripts/run-acs-safety-campaign.sh
  bloc-node/scripts/run-merge-plan-campaign.sh bloc-node/scripts/run-parallel-decode-campaign.sh deploy/ec2/run-a1-pilot.sh
  deploy/ec2/rerun-a1-pilot-existing.sh deploy/ec2/run-m3-same-az.sh
  deploy/ec2/run-m3-cross-az.sh deploy/ec2/run-m3-three-region.sh
  deploy/ec2/run-final-campaign.sh deploy/ec2/run-same-az-campaign.sh
  deploy/ec2/run-three-region-campaign.sh scripts/lib/final-campaign-contract.sh
  scripts/lib/final-campaign-lifecycle.sh deploy/ec2/final-topology-same-az.sh
  deploy/ec2/final-topology-three-region.sh deploy/ec2/final-topology-wide-region.sh
  deploy/ec2/plan-final-thesis-matrix.sh
  scripts/lib/final-remote-job.sh deploy/ec2/run-merge-plan-attribution.sh
  deploy/ec2/sample-container-resources.sh
)
for script in "${scripts[@]}"; do bash -n "$script"; done

PYTHONPYCACHEPREFIX="${TMPDIR:-/tmp}/bloc-runner-pycache" python3 -m unittest scripts.tests.test_campaign_artifacts

grep -Fqx '!mempool-il/' .dockerignore || { echo "Docker build context excludes the mempool-il module" >&2; exit 1; }
grep -Fqx '!mempool-il/**' .dockerignore || { echo "Docker build context excludes mempool-il source files" >&2; exit 1; }
bash scripts/tests/test-final-campaign-contract.sh
bash scripts/tests/test-final-campaign-three-region-apply.sh
bash scripts/tests/test-final-remote-job.sh

bash bloc-node/scripts/run-acs-safety-campaign.sh --validate-only
grep -Fq '"sbc/hbbft/rbc.go":$r' bloc-node/scripts/run-acs-safety-campaign.sh || { echo "ACS safety manifest does not bind the RBC implementation" >&2; exit 1; }
grep -Fq '"sbc/hbbft/rbc_test.go":$rt' bloc-node/scripts/run-acs-safety-campaign.sh || { echo "ACS safety manifest does not bind the RBC regression tests" >&2; exit 1; }
grep -Fq "Test(RBC|ACS|BBA|SlotACS)" bloc-node/scripts/run-acs-safety-campaign.sh || { echo "ACS safety race stage does not cover RBC tests" >&2; exit 1; }
grep -Fq -- '--acs-trace' bloc-node/scripts/run-acs-safety-campaign.sh || { echo "ACS safety evaluator stages do not enable diagnostic traces" >&2; exit 1; }
bash bloc-node/scripts/run-merge-plan-campaign.sh --phase baseline --campaign-id validate-only --validate-only

parallel_decode_validate_path="$repo_root/results/local/parallel-decode/validate-only"
[[ ! -e "$parallel_decode_validate_path" ]] || { echo "parallel decode validate-only path already exists: $parallel_decode_validate_path" >&2; exit 1; }
bash bloc-node/scripts/run-parallel-decode-campaign.sh --campaign-id validate-only --validate-only
[[ ! -e "$parallel_decode_validate_path" ]] || { echo "parallel decode validate-only created a result path" >&2; exit 1; }
set +e
bash bloc-node/scripts/run-parallel-decode-campaign.sh --campaign-id 'bad/id' --validate-only >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "parallel decode invalid campaign ID returned $status, expected 2" >&2; exit 1; }
set +e
bash bloc-node/scripts/run-parallel-decode-campaign.sh --campaign-id validate-only --unknown >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "parallel decode unknown argument returned $status, expected 2" >&2; exit 1; }
bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --validate-only
bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --node-count 10 \
  --batch-sizes 8,32,128,512 --repetitions 1000 --repetition-blocks 10 --seed 77 --validate-only
bash deploy/ec2/run-m3-same-az.sh --admin-cidr 127.0.0.1/32 --validate-only
bash deploy/ec2/run-m3-same-az.sh --admin-cidr 127.0.0.1/32 --node-counts 4,7,10 \
  --batch-sizes 8,32,128,512 --repetitions 1000 --repetition-blocks 10 --seed 77 --validate-only
bash deploy/ec2/run-m3-cross-az.sh --admin-cidr 127.0.0.1/32 --validate-only
bash deploy/ec2/run-m3-three-region.sh --admin-cidr 127.0.0.1/32 --validate-only
bash deploy/ec2/run-m3-three-region.sh --admin-cidr 127.0.0.1/32 --node-counts 4,7,10 \
  --batch-sizes 8,32,128,512 --repetitions 1000 --repetition-blocks 10 --seed 77 --validate-only
! grep -Eq '\bssh -i\b' deploy/ec2/run-m3-three-region.sh || { echo "three-region runner SSH can consume loop input" >&2; exit 1; }
grep -Fq 'sudo chown 10001:10001 /etc/bloc/operator.json && sudo chmod 600 /etc/bloc/operator.json' deploy/ec2/run-m3-three-region.sh || { echo "three-region runner does not secure the operator secret for the container UID" >&2; exit 1; }
grep -Fq 'cleanup exit $cleanup_status' deploy/ec2/run-m3-three-region.sh || { echo "three-region runner does not report cleanup status separately" >&2; exit 1; }
bash deploy/ec2/run-merge-plan-attribution.sh --admin-cidr 127.0.0.1/32 --validate-only

fixture="$(mktemp -d "${TMPDIR:-/tmp}/bloc runner fixture.XXXXXX")"
parallel_decode_root=""
trap 'rm -rf "$fixture"; [[ -z "$parallel_decode_root" ]] || rm -rf "$parallel_decode_root"' EXIT
mkdir -p "$fixture/generated"
printf '%s\n' '{"aws_region":"us-east-1","experiment_id":"bloc-ec2-fixture","terraform":{"ecr_repository_url":"example.invalid/bloc"},"docker_image":"example.invalid/bloc:test"}' >"$fixture/manifest.json"
printf '%s\n' '{"controller":{"public_ip":"127.0.0.1"},"nodes":[]}' >"$fixture/inventory.json"
printf '%s\n' fixture >"$fixture/generated/fixture.pem"; chmod 600 "$fixture/generated/fixture.pem"
bash deploy/ec2/rerun-a1-pilot-existing.sh --artifact-root "$fixture" --batch-sizes 8,32,128,512 --validate-only

fake_bin="$fixture/fake bin"; fake_calls="$fixture/fake-calls.txt"; mkdir -p "$fake_bin"; : >"$fake_calls"
for command in aws terraform docker ssh scp rsync; do
  printf '#!/bin/sh\nprintf "%%s\\n" "$0 $*" >>"%s"\nexit 99\n' "$fake_calls" >"$fake_bin/$command"
  chmod +x "$fake_bin/$command"
done
PATH="$fake_bin:$PATH" bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --validate-only
[[ ! -s "$fake_calls" ]] || { echo "validation-only invoked an external lifecycle command" >&2; exit 1; }

set +e
bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --node-count 0 --validate-only >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "invalid CLI returned $status, expected 2" >&2; exit 1; }
set +e
bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --node-count 5 --validate-only >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "unsupported evidence node count returned $status, expected 2" >&2; exit 1; }
set +e
bash deploy/ec2/run-a1-pilot.sh --admin-cidr 127.0.0.1/32 --batch-sizes 16 --validate-only >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "unsupported evidence batch returned $status, expected 2" >&2; exit 1; }
set +e
bash deploy/ec2/run-a1-pilot.sh --admin-cidr >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "missing option value returned $status, expected 2" >&2; exit 1; }
set +e
bash deploy/ec2/run-m3-three-region.sh --admin-cidr 127.0.0.1/32 --keep-resources-on-failure --validate-only >/dev/null 2>&1
status=$?
set -e
[[ "$status" -eq 2 ]] || { echo "three-region preserve-on-failure option returned $status, expected 2" >&2; exit 1; }

write_parallel_decode_smoke() {
  local root="$1" workers="$2" experiment="$3" timeout="$4" node threshold iteration scenario order_start
  mkdir -p "$root"
  printf '{"schema_version":"bloc-eval-suite/v3","stream_mode":"persistent-lanes","experiment_id":"%s","status":"complete","valid":true,"invalid_reason":null,"seed":20260621,"warmups":1,"repetitions":3,"repetition_blocks":1,"planned_runs":12,"planned_scenario_runs":{"n4-b512-libp2p":3,"n7-b512-libp2p":3,"n10-b512-libp2p":3},"bmax":512,"max_combine_workers":2,"max_decode_workers":%s,"timeout":"%s","deadline":"12s","execution_mode":"persistent","scenarios":[{"id":"n4-b512-libp2p","nodes":4,"threshold":3,"batch_size":512,"network":"libp2p"},{"id":"n7-b512-libp2p","nodes":7,"threshold":5,"batch_size":512,"network":"libp2p"},{"id":"n10-b512-libp2p","nodes":10,"threshold":7,"batch_size":512,"network":"libp2p"}]}' "$experiment" "$workers" "$timeout" >"$root/manifest.json"
  printf '%s\n' 'run_id,scenario_id,phase,iteration,order_index,measurement_block,block_iteration,schedule_seed,planned_scenario_runs,nodes,threshold,batch_size,network,stream_mode,bmax,max_combine_workers,max_decode_workers,effective_combine_workers,effective_decode_workers,success,consistent,outcome,deadline_met,timed_out,total_slot_us,ciphertext_decode_us' >"$root/run_measurements.csv"
  for node in 4 7 10; do
    case "$node" in 4) threshold=3; order_start=1 ;; 7) threshold=5; order_start=5 ;; 10) threshold=7; order_start=9 ;; esac
    scenario="n${node}-b512-libp2p"
    printf 'warmup-r001-%s,%s,warmup,1,%s,0,1,20260621,3,%s,%s,512,libp2p,persistent-lanes,512,2,%s,2,%s,true,true,completed,true,false,%s,%s\n' "$scenario" "$scenario" "$order_start" "$node" "$threshold" "$workers" "$workers" "$((1000 + node))" "$((100 + node))" >>"$root/run_measurements.csv"
    for iteration in 1 2 3; do
      printf 'measured-r%03d-%s,%s,measured,%s,%s,1,%s,20260621,3,%s,%s,512,libp2p,persistent-lanes,512,2,%s,2,%s,true,true,completed,true,false,%s,%s\n' "$iteration" "$scenario" "$scenario" "$iteration" "$((order_start + iteration))" "$iteration" "$node" "$threshold" "$workers" "$workers" "$((1000 + node + iteration))" "$((100 + node + iteration))" >>"$root/run_measurements.csv"
    done
  done
  ROOT="$root" python3 - <<'PY'
import csv, json, os
from pathlib import Path
root=Path(os.environ["ROOT"]); rows=list(csv.DictReader((root/"run_measurements.csv").open()))
node_keys=["scenario_id","phase","iteration","order_index","measurement_block","block_iteration","schedule_seed","planned_scenario_runs","stream_mode","max_combine_workers","max_decode_workers","effective_combine_workers","effective_decode_workers","success","consistent","outcome","deadline_met","timed_out"]
with (root/"node_measurements.csv").open("w",newline="") as f:
 w=csv.DictWriter(f,fieldnames=["run_id","node_id",*node_keys,"metrics_finalized"]); w.writeheader()
 for r in rows:
  d=root/"runs"/r["run_id"]; d.mkdir(parents=True,exist_ok=True)
  for i in range(int(r["nodes"])): w.writerow({"run_id":r["run_id"],"node_id":i,**{k:r[k] for k in node_keys},"metrics_finalized":"true"})
(root/"cluster_measurements.csv").write_text("nodes,threshold,success\n4,3,true\n7,5,true\n10,7,true\n")
with (root/"runs.jsonl").open("w") as f:
 for r in rows:
  results=[]
  for i in range(int(r["nodes"])):
   result={"node_id":i,"ciphertexts":512,"plaintexts_hex":["00"]*512}
   (root/"runs"/r["run_id"]/("node-%d-result.json"%i)).write_text(json.dumps(result))
   results.append(result)
  record={"run_id":r["run_id"],"results":results}
  for k in ("scenario_id","phase","network","stream_mode","outcome"): record[k]=r[k]
  for k in ("iteration","order_index","block_iteration","schedule_seed","planned_scenario_runs","nodes","threshold","batch_size","bmax","max_combine_workers","max_decode_workers"): record[k]=int(r[k])
  for k in ("success","consistent","deadline_met","timed_out"): record[k]=r[k]=="true"
  f.write(json.dumps(record)+"\n")
PY
  printf '%s\n' 'scenario evidence' >"$root/scenario_summary.csv"
  printf '%s\n' '{"scenario":"evidence"}' >"$root/scenario_summary.json"
}

write_parallel_decode_contract() {
  local root="$1" campaign="$2"
  python3 - "$root/campaign-contract.json" "$campaign" "$parallel_decode_repo" <<'PY'
import json, platform, subprocess, sys
from datetime import datetime, timezone
from pathlib import Path
path, campaign, repo = map(Path, sys.argv[1:])
contract = {"schema_version":1,"campaign_id":str(campaign),"created_at":datetime.now(timezone.utc).isoformat(),"source_sha":subprocess.check_output(["git","-C",str(repo),"rev-parse","HEAD"],text=True).strip(),"runner":"bloc-node/scripts/run-parallel-decode-campaign.sh","platform":{"go_version":subprocess.check_output(["go","version"],text=True).strip(),"goos":subprocess.check_output(["go","env","GOOS"],text=True).strip(),"goarch":subprocess.check_output(["go","env","GOARCH"],text=True).strip(),"os":platform.platform(),"machine":platform.machine()},"benchmark":{"name":"BenchmarkDecodeBatchBoundedB512","samples_per_leaf":30,"committees":[[4,3],[7,5],[10,7]],"workers":[1,2,4,8],"gomaxprocs":8,"go_timeout":"90m"},"smokes":{"node_counts":[4,7,10],"batch_size":512,"bmax":512,"max_combine_workers":2,"control_max_decode_workers":1,"candidate_max_decode_workers":2,"warmups":1,"repetitions":3,"repetition_blocks":1,"stream_mode":"persistent-lanes","execution_mode":"persistent","harness_timeout":"90s","deadline":"12s","seed":20260621,"gomaxprocs":2}}
path.write_text(json.dumps(contract), encoding="utf-8")
PY
}

write_parallel_decode_receipt() {
  local path="$1" stage="$2"
  printf '{"schema_version":1,"stage":"%s","started_at":"2026-09-27T00:00:00Z","ended_at":"2026-09-27T00:00:01Z","exit_code":0,"command":"fixture"}\n' "$stage" >"$path"
}

parallel_decode_repo="$fixture/parallel-decode-repo"
mkdir -p "$parallel_decode_repo/bloc-node/scripts" "$parallel_decode_repo/scripts/lib" "$parallel_decode_repo/bte/btd-impl-main"
cp bloc-node/scripts/run-parallel-decode-campaign.sh "$parallel_decode_repo/bloc-node/scripts/"
cp scripts/lib/campaign-common.sh "$parallel_decode_repo/scripts/lib/"
printf 'results/\n' >"$parallel_decode_repo/.gitignore"
git -C "$parallel_decode_repo" init -q
git -C "$parallel_decode_repo" add .
git -C "$parallel_decode_repo" -c user.name=CampaignFixture -c user.email=fixture@example.invalid commit -qm 'fixture: campaign runner'
parallel_decode_runner="$parallel_decode_repo/bloc-node/scripts/run-parallel-decode-campaign.sh"
parallel_decode_id="runner-resume-contract-$$"
parallel_decode_root="$parallel_decode_repo/results/local/parallel-decode/$parallel_decode_id"
mkdir -p "$parallel_decode_root/accepted/benchmark" "$parallel_decode_root/accepted/smoke/control" "$parallel_decode_root/accepted/smoke/candidate"
: >"$parallel_decode_root/commands.txt"
write_parallel_decode_contract "$parallel_decode_root" "$parallel_decode_id"
for node_threshold in '4 3' '7 5' '10 7'; do
  set -- $node_threshold
  for workers in 1 2 4 8; do
    for iteration in $(seq 1 30); do
      printf 'BenchmarkDecodeBatchBoundedB512/n%s-t%s/workers-%s-8\t1\t100 ns/op\t512.0 ciphertexts\t%s.000 configured_workers\t%s.000 effective_workers\t100 B/op\t100 allocs/op\n' "$1" "$2" "$workers" "$workers" "$workers" >>"$parallel_decode_root/accepted/benchmark/decode-b512.txt"
    done
  done
done
printf '%s\n' PASS >>"$parallel_decode_root/accepted/benchmark/decode-b512.txt"
write_parallel_decode_receipt "$parallel_decode_root/accepted/benchmark/decode-b512.txt.receipt.json" benchmark
write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
write_parallel_decode_receipt "$parallel_decode_root/accepted/smoke/candidate.receipt.json" candidate
printf '{"schema_version":"bloc-eval-suite/v3","status":"invalid","valid":false,"planned_runs":12,"max_decode_workers":1}\n' >"$parallel_decode_root/accepted/smoke/control/manifest.json"
printf '%s\n' 'phase,nodes,batch_size,bmax,max_combine_workers,effective_combine_workers,max_decode_workers,effective_decode_workers,success,consistent,deadline_met,timed_out,total_slot_us,ciphertext_decode_us' >"$parallel_decode_root/accepted/smoke/control/run_measurements.csv"

parallel_decode_real_go="$(command -v go)"
parallel_decode_control_template="$fixture/parallel-decode-control-template"
write_parallel_decode_smoke "$parallel_decode_control_template" 1 parallel-decode-control 1m30s
parallel_decode_fake_calls="$fixture/parallel-decode-fake-go-calls.txt"
parallel_decode_fake_bin="$fixture/parallel-decode-fake-bin"
mkdir -p "$parallel_decode_fake_bin"; : >"$parallel_decode_fake_calls"
parallel_decode_real_date="$(command -v date)"
printf '#!/bin/sh\nif [ "$1" = -u ] && [ "$2" = +%%Y-%%m-%%dT%%H:%%M:%%SZ ]; then printf "2026-09-27T00:00:00Z\\n"; else exec "%s" "$@"; fi\n' "$parallel_decode_real_date" >"$parallel_decode_fake_bin/date"
chmod +x "$parallel_decode_fake_bin/date"
printf '%s\n' '#!/usr/bin/env bash' 'set -eu' 'if [[ "$1" != run ]]; then exec "$PARALLEL_DECODE_REAL_GO" "$@"; fi' 'printf "%s\\n" "$*" >>"$PARALLEL_DECODE_FAKE_CALLS"' 'if [[ "${PARALLEL_DECODE_FAKE_FAIL:-}" == 1 ]]; then exit 7; fi' 'out=""; workers=""' 'while [[ "$#" -gt 0 ]]; do case "$1" in --out-dir) out="$2"; shift 2 ;; --max-decode-workers) workers="$2"; shift 2 ;; *) shift ;; esac; done' 'mkdir -p "$out"' 'printf "{\\"schema_version\\":\\"bloc-eval-suite/v3\\",\\"stream_mode\\":\\"persistent-lanes\\",\\"experiment_id\\":\\"parallel-decode-control\\",\\"status\\":\\"complete\\",\\"valid\\":true,\\"invalid_reason\\":null,\\"seed\\":20260621,\\"warmups\\":1,\\"repetitions\\":3,\\"repetition_blocks\\":1,\\"planned_runs\\":12,\\"planned_scenario_runs\\":{\\"n4-b512-libp2p\\":3,\\"n7-b512-libp2p\\":3,\\"n10-b512-libp2p\\":3},\\"bmax\\":512,\\"max_combine_workers\\":2,\\"max_decode_workers\\":%s,\\"timeout\\":\\"90s\\",\\"deadline\\":\\"12s\\",\\"execution_mode\\":\\"persistent\\",\\"scenarios\\":[{\\"id\\":\\"n4-b512-libp2p\\",\\"nodes\\":4,\\"threshold\\":3,\\"batch_size\\":512,\\"network\\":\\"libp2p\\"},{\\"id\\":\\"n7-b512-libp2p\\",\\"nodes\\":7,\\"threshold\\":5,\\"batch_size\\":512,\\"network\\":\\"libp2p\\"},{\\"id\\":\\"n10-b512-libp2p\\",\\"nodes\\":10,\\"threshold\\":7,\\"batch_size\\":512,\\"network\\":\\"libp2p\\"}]}\\n" "$workers" >"$out/manifest.json"' 'printf "%s\\n" "phase,nodes,batch_size,bmax,max_combine_workers,effective_combine_workers,max_decode_workers,effective_decode_workers,success,consistent,deadline_met,timed_out,total_slot_us,ciphertext_decode_us" >"$out/run_measurements.csv"' 'for node in 4 7 10; do for iteration in 1 2 3; do printf "measured,%s,512,512,2,2,%s,%s,true,true,true,false,%s,%s\\n" "$node" "$workers" "$workers" "$((1000 + node + iteration))" "$((100 + node + iteration))" >>"$out/run_measurements.csv"; done; done' >"$parallel_decode_fake_bin/go"
chmod +x "$parallel_decode_fake_bin/go"
printf '%s\n' 'for evidence in manifest.json run_measurements.csv node_measurements.csv cluster_measurements.csv runs.jsonl scenario_summary.csv scenario_summary.json; do cp "$PARALLEL_DECODE_CONTROL_TEMPLATE/$evidence" "$out/$evidence"; done' 'cp -R "$PARALLEL_DECODE_CONTROL_TEMPLATE/runs" "$out/runs"' >>"$parallel_decode_fake_bin/go"
set +e
PATH="$parallel_decode_fake_bin:$PATH" PARALLEL_DECODE_REAL_GO="$parallel_decode_real_go" PARALLEL_DECODE_CONTROL_TEMPLATE="$parallel_decode_control_template" PARALLEL_DECODE_FAKE_CALLS="$parallel_decode_fake_calls" PARALLEL_DECODE_FAKE_FAIL=1 bash "$parallel_decode_runner" --campaign-id "$parallel_decode_id" --resume >/dev/null 2>&1
status=$?
set -e
[[ "$status" -ne 0 ]] || { echo "parallel decode accepted a failed smoke attempt" >&2; exit 1; }
PATH="$parallel_decode_fake_bin:$PATH" PARALLEL_DECODE_REAL_GO="$parallel_decode_real_go" PARALLEL_DECODE_CONTROL_TEMPLATE="$parallel_decode_control_template" PARALLEL_DECODE_FAKE_CALLS="$parallel_decode_fake_calls" bash "$parallel_decode_runner" --campaign-id "$parallel_decode_id" --resume
status=$?
set -e
[[ "$status" -eq 0 ]] || { echo "parallel decode resume did not recover a header-only invalid control smoke" >&2; exit 1; }
[[ "$(wc -l <"$parallel_decode_fake_calls" | tr -d ' ')" -eq 2 ]] || { echo "parallel decode resume did not retain both control attempts" >&2; exit 1; }
python3 - "$parallel_decode_root/attempts/control" <<'PY'
import json, sys
from pathlib import Path
receipts = [json.loads(path.read_text()) for path in Path(sys.argv[1]).glob("*/receipt.json")]
assert len(receipts) == 2 and {item["started_at"] for item in receipts} == {"2026-09-27T00:00:00Z"} and {item["exit_code"] for item in receipts} == {0, 7}, "parallel decode same-second attempts collided"
PY
find "$parallel_decode_root/diagnostic-attempts" -name manifest.json -type f | grep -q . || { echo "parallel decode resume did not preserve the invalid control diagnostic" >&2; exit 1; }
find "$parallel_decode_root/attempts/control" -name receipt.json -type f | grep -q . || { echo "parallel decode retry did not retain its attempt receipt" >&2; exit 1; }
grep -Fq '"status":"complete"' "$parallel_decode_root/accepted/smoke/control/manifest.json" || { echo "parallel decode control was not replaced with a complete artifact" >&2; exit 1; }
[[ -f "$parallel_decode_root/decision.json" ]] || { echo "parallel decode resume did not write a decision" >&2; exit 1; }
python3 -c 'import json, sys; json.load(open(sys.argv[1], encoding="utf-8"))' "$parallel_decode_root/decision.json" || { echo "parallel decode decision is not valid JSON" >&2; exit 1; }
[[ -f "$parallel_decode_root/checksums.sha256" ]] || { echo "parallel decode resume did not write checksums" >&2; exit 1; }
assert_parallel_decode_report_rejected() {
  local label="$1"
  set +e
  bash "$parallel_decode_runner" --campaign-id "$parallel_decode_id" --resume --report-only >/dev/null 2>&1
  status=$?
  set -e
  [[ "$status" -ne 0 ]] || { echo "parallel decode report-only accepted $label" >&2; exit 1; }
}

bash "$parallel_decode_runner" --campaign-id "$parallel_decode_id" --resume --report-only >/dev/null
printf 'dirty\n' >>"$parallel_decode_repo/.gitignore"
assert_parallel_decode_report_rejected "a dirty source checkout"
git -C "$parallel_decode_repo" checkout -- .gitignore
printf 'unlisted\n' >"$parallel_decode_root/unlisted.txt"
assert_parallel_decode_report_rejected "an unlisted retained file"
rm "$parallel_decode_root/unlisted.txt"

refresh_parallel_decode_hashes() {
  local refresh_inputs="$1"
  python3 - "$parallel_decode_root" "$refresh_inputs" <<'PY'
import hashlib, json, sys
from pathlib import Path
root, refresh_inputs = Path(sys.argv[1]), sys.argv[2] == "yes"
if refresh_inputs:
    files = {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted((root / "accepted").rglob("*")) if p.is_file()}
    (root / "accepted-inputs.json").write_text(json.dumps({"schema_version":1,"files":files}), encoding="utf-8")
entries = []
for p in sorted(root.rglob("*")):
    if p.is_file() and p.name != "checksums.sha256": entries.append(f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.relative_to(root)}")
(root / "checksums.sha256").write_text("\n".join(entries) + "\n", encoding="utf-8")
PY
}

rm "$parallel_decode_root/checksums.sha256"
assert_parallel_decode_report_rejected "a missing final checksum manifest"
refresh_parallel_decode_hashes no

# Resume/report-only must reject a retained result whose immutable source and
# each fixed execution setting do not match the checkout contract.
for contract_mutation in source_sha seed deadline stream_mode execution_mode; do
  write_parallel_decode_contract "$parallel_decode_root" "$parallel_decode_id"
  python3 - "$parallel_decode_root/campaign-contract.json" "$contract_mutation" <<'PY'
import json, sys
p, key = sys.argv[1:]; x=json.load(open(p))
if key == "source_sha": x[key] = "changed-source"
else: x["smokes"][key] = {"seed":7,"deadline":"13s","stream_mode":"other","execution_mode":"other"}[key]
open(p,"w").write(json.dumps(x))
PY
  assert_parallel_decode_report_rejected "a changed contract $contract_mutation"
done

# Even if an attacker recomputes the retained raw and final hashes, the strict
# smoke provenance/schema checks reject changed configured/effective workers.
write_parallel_decode_contract "$parallel_decode_root" "$parallel_decode_id"
python3 - "$parallel_decode_root/accepted/smoke/candidate/manifest.json" <<'PY'
import json, sys
p=sys.argv[1]; x=json.load(open(p)); x["max_decode_workers"]=1; open(p,"w").write(json.dumps(x))
PY
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "changed smoke manifest provenance"

# Raw input drift is rejected independently of final checksum drift.
write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
refresh_parallel_decode_hashes yes
printf '%s\n' raw-drift >>"$parallel_decode_root/accepted/smoke/candidate/runs.jsonl"
refresh_parallel_decode_hashes no
assert_parallel_decode_report_rejected "raw input hash drift"

# A stale final checksum manifest is rejected before report regeneration.
write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
refresh_parallel_decode_hashes yes
printf '%s\n' checksum-drift >>"$parallel_decode_root/decision.json"
assert_parallel_decode_report_rejected "final checksum drift"

# Exit receipts and complete evaluator evidence are required even when hashes
# have been recomputed around the damaged retained inputs.
write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
write_parallel_decode_receipt "$parallel_decode_root/accepted/smoke/candidate.receipt.json" candidate
python3 - "$parallel_decode_root/accepted/smoke/candidate/runs.jsonl" <<'PY'
import json, sys
p=sys.argv[1]; lines=open(p).read().splitlines(); x=json.loads(lines[0]); x["success"]=False; lines[0]=json.dumps(x); open(p,"w").write("\n".join(lines)+"\n")
PY
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "failed JSONL run evidence"

write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
python3 - "$parallel_decode_root/accepted/smoke/candidate/runs.jsonl" <<'PY'
import json, sys
p=sys.argv[1]; lines=open(p).read().splitlines(); x=json.loads(lines[0]); x["max_decode_workers"]=1; lines[0]=json.dumps(x); open(p,"w").write("\n".join(lines)+"\n")
PY
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "mismatched JSONL worker provenance"

write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
python3 - "$parallel_decode_root/accepted/smoke/candidate/node_measurements.csv" <<'PY'
import csv, sys
p=sys.argv[1]
with open(p,newline="") as f: rows=list(csv.DictReader(f)); fields=list(rows[0])
rows[0]["success"]="false"
with open(p,"w",newline="") as f:
 w=csv.DictWriter(f,fieldnames=fields); w.writeheader(); w.writerows(rows)
PY
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "failed node CSV evidence"

write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
printf '{}\n' >"$parallel_decode_root/accepted/smoke/candidate/runs/measured-r001-n4-b512-libp2p/node-0-result.json"
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "corrupted nested node result evidence"

write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
rm "$parallel_decode_root/accepted/smoke/candidate/runs/measured-r001-n4-b512-libp2p/node-0-result.json"
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "missing nested node result evidence"

write_parallel_decode_smoke "$parallel_decode_root/accepted/smoke/candidate" 2 parallel-decode-candidate 1m30s
python3 - "$parallel_decode_root/accepted/benchmark/decode-b512.txt.receipt.json" <<'PY'
import json, sys
p=sys.argv[1]; x=json.load(open(p)); x["exit_code"]=143; open(p,"w").write(json.dumps(x))
PY
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "a terminated benchmark receipt"

write_parallel_decode_receipt "$parallel_decode_root/accepted/benchmark/decode-b512.txt.receipt.json" benchmark
rm "$parallel_decode_root/accepted/smoke/candidate/node_measurements.csv"
refresh_parallel_decode_hashes yes
assert_parallel_decode_report_rejected "missing smoke node evidence"
printf 'campaign runner portability checks passed\n'
