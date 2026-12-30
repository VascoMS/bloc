#!/usr/bin/env bash
# Prints the exact AWS launches behind the thesis latency chapter. Launches of
# the same cell are spread over rounds, so one bad hour cannot shape a cell.
# With --slot-interval, prints the separate set whose slots start 12 s apart.
set -Eeuo pipefail

command -v jq >/dev/null || { echo "jq is required" >&2; exit 1; }

spaced=false
case "${1:-}" in
  "") ;;
  --slot-interval) spaced=true ;;
  *) echo "usage: plan-final-thesis-matrix.sh [--slot-interval]" >&2; exit 2 ;;
esac

jq -n --argjson spaced "$spaced" '
  def region_layout($topology):
    if $topology == "same-az" then ["us-east-1","us-east-1","us-east-1"]
    elif $topology == "wide-region" then ["us-east-1","eu-central-1","ap-northeast-1"]
    else ["us-east-1","eu-west-1","eu-central-1"] end;
  def vcpus($topology; $n):
    reduce (range($n) | region_layout($topology)[. % 3]) as $region ({"us-east-1":2}; .[$region] += 8);
  def launch($suffix; $phase; $topology; $n; $batches; $repetitions; $fault):
    {id:"bloc-ec2-thesis-n\($n)-\($suffix)",phase:$phase,topology:$topology,node_count:$n,
     bmax:(if $batches == [512] then 512 else 128 end),batches:$batches,
     warmups:10,repetitions:$repetitions,blocks:10,fault_mode:$fault,
     vcpus_by_region:vcpus($topology; $n)};
  def matrix($round):
    [4,7,10][] as $n |
    launch("small-\($round)"; "thesis-matrix"; "three-region"; $n; [8,32,128]; 100; "none"),
    launch("b512-\($round)"; "thesis-matrix"; "three-region"; $n; [512]; 100; "none");
  def tail($round):
    [4,7,10][] as $n | launch("tail-\($round)"; "thesis-tail"; "three-region"; $n; [32,128]; 350; "none");
  def interval:
    [4,7,10][] as $n |
    launch("interval-small"; "thesis-interval"; "three-region"; $n; [8,32,128]; 100; "none"),
    launch("interval-b512"; "thesis-interval"; "three-region"; $n; [512]; 100; "none")
    | .warmups = 1;
  def regions($topology; $suffix):
    [4,7,10][] as $n | launch($suffix; "thesis-regions"; $topology; $n; [32,128]; 100; "none");
  def faults($fault):
    [4,7,10][] as $n | launch($fault; "thesis-faults"; "three-region"; $n; [128]; 100; $fault);
  (if $spaced then [interval] else [
    matrix(1), tail(1), regions("same-az"; "one-region"),
    matrix(2), faults("omit-proposal"), faults("withhold-share"), faults("corrupt-share"),
    matrix(3), tail(2), regions("wide-region"; "wide-region")
  ] end) as $runs |
  {
    schema_version:"bloc-thesis-plan-v1",
    configuration:({
      operator_instance_type:"c8i.2xlarge",controller_instance_type:"t3.small",
      max_combine_workers:8,max_decode_workers:8,max_share_workers:8,stream_mode:"persistent-lanes",
      echo_mode:"broadcast",acs_trace_enabled:false,seed:20260621,deadline:"12s"
    } + (if $spaced then {slot_interval:"12s"} else {} end)),
    required_vcpus:(reduce $runs[].vcpus_by_region as $use ({};
      reduce ($use | to_entries[]) as $entry (.; .[$entry.key] = ([.[$entry.key] // 0, $entry.value] | max)))),
    runs:$runs
  }
'
