#!/usr/bin/env bash
set -Eeuo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$repo_root/scripts/lib/final-campaign-lifecycle.sh"

task6_case="${TASK6_CASE:-all}"
task6_selected() { [[ "$task6_case" == all || "$task6_case" == "$1" ]]; }

fixture="$(mktemp -d "${TMPDIR:-/tmp}/bloc-final-lifecycle.XXXXXX")"
trap 'rm -rf "$fixture"' EXIT

ssh_log="$fixture/ssh.log"
ssh() { printf '%s\n' "$*" >"$ssh_log"; }
final_ssh test-key.pem 192.0.2.10 true
grep -Fq -- '-o ConnectTimeout=10' "$ssh_log" || { echo "SSH lacks a connection timeout" >&2; exit 1; }
grep -Fq -- '-o ConnectionAttempts=1' "$ssh_log" || { echo "SSH permits unbounded connection retries" >&2; exit 1; }
grep -Fq -- '-o ServerAliveInterval=10' "$ssh_log" || { echo "SSH lacks a server-alive interval" >&2; exit 1; }
grep -Fq -- '-o ServerAliveCountMax=2' "$ssh_log" || { echo "SSH lacks a bounded server-alive count" >&2; exit 1; }
unset -f ssh

scp_log="$fixture/scp.log"
scp_attempts=0
scp_fail_until=2
scp_sleeps=0
scp() {
  scp_attempts=$((scp_attempts + 1))
  printf '%s\n' "$*" >>"$scp_log"
  [[ "$scp_attempts" -gt "$scp_fail_until" ]]
}
sleep() { scp_sleeps=$((scp_sleeps + 1)); }

if ! final_scp test-key.pem source.tar 192.0.2.10 /tmp/source.tar; then
  echo "SCP did not recover on its third bounded attempt" >&2
  exit 1
fi
[[ "$scp_attempts" -eq 3 && "$scp_sleeps" -eq 2 ]] || {
  echo "SCP used an unexpected recovery retry schedule" >&2
  exit 1
}
grep -Fq -- '-o ConnectTimeout=10' "$scp_log" || { echo "SCP lacks a connection timeout" >&2; exit 1; }
grep -Fq -- '-o ConnectionAttempts=1' "$scp_log" || { echo "SCP permits unbounded connection retries" >&2; exit 1; }
grep -Fq -- '-o ServerAliveInterval=10' "$scp_log" || { echo "SCP lacks a server-alive interval" >&2; exit 1; }
grep -Fq -- '-o ServerAliveCountMax=2' "$scp_log" || { echo "SCP lacks a bounded server-alive count" >&2; exit 1; }

: >"$scp_log"
scp_attempts=0
scp_fail_until=99
scp_sleeps=0
if final_scp test-key.pem source.tar 192.0.2.10 /tmp/source.tar; then
  echo "SCP accepted a transfer that exhausted every attempt" >&2
  exit 1
fi
[[ "$scp_attempts" -eq 3 && "$scp_sleeps" -eq 2 ]] || {
  echo "SCP did not stop at the bounded attempt limit" >&2
  exit 1
}
unset -f scp sleep

if task6_selected image-pull-retry; then
  image_pull_log="$fixture/image-pull.log"
  image_pull_attempts=0
  image_pull_fail_until=2
  image_pull_sleeps=0
  final_ssh() {
    image_pull_attempts=$((image_pull_attempts + 1))
    printf '%s\n' "$*" >>"$image_pull_log"
    [[ "$image_pull_attempts" -gt "$image_pull_fail_until" ]]
  }
  sleep() { image_pull_sleeps=$((image_pull_sleeps + 1)); }
  test_image='123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'

  final_pull_one_image test-key.pem 192.0.2.10 "$test_image" || {
    echo "image pull did not recover on its third bounded attempt" >&2
    exit 1
  }
  [[ "$image_pull_attempts" -eq 3 && "$image_pull_sleeps" -eq 2 ]] || {
    echo "image pull used an unexpected recovery retry schedule" >&2
    exit 1
  }
  grep -Fq "docker pull '$test_image'" "$image_pull_log" || {
    echo "image pull no longer uses the exact digest reference" >&2
    exit 1
  }
  grep -Fq "Architecture}}')\" = amd64" "$image_pull_log" || {
    echo "image pull no longer verifies amd64 architecture" >&2
    exit 1
  }
  grep -Fq "grep -F '@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'" "$image_pull_log" || {
    echo "image pull no longer verifies the requested RepoDigest" >&2
    exit 1
  }

  : >"$image_pull_log"
  image_pull_attempts=0
  image_pull_fail_until=99
  image_pull_sleeps=0
  if final_pull_one_image test-key.pem 192.0.2.10 "$test_image"; then
    echo "image pull accepted an operation that exhausted every attempt" >&2
    exit 1
  fi
  [[ "$image_pull_attempts" -eq 3 && "$image_pull_sleeps" -eq 2 ]] || {
    echo "image pull did not stop at the bounded attempt limit" >&2
    exit 1
  }

  image_inventory_root="$fixture/image-inventory"
  mkdir -p "$image_inventory_root"
  printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"},"nodes":[{"id":0,"public_ip":"192.0.2.10"},{"id":1,"public_ip":"192.0.2.11"}]}' >"$image_inventory_root/inventory.json"
  FINAL_BLOC_IMAGE="$test_image"
  FINAL_MEMPOOL_IMAGE='123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
  image_verify_log="$image_inventory_root/verify.log"
  : >"$image_verify_log"
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  final_pull_one_image() {
    printf '%s|%s\n' "$2" "$3" >>"$image_verify_log"
    [[ "$2" != 192.0.2.10 || "$3" != "$FINAL_BLOC_IMAGE" ]]
  }
  if final_pull_verify_images "$image_inventory_root"; then
    echo "image verification masked the first operator failure" >&2
    exit 1
  fi
  [[ "$(grep -c '^192.0.2.10|' "$image_verify_log")" -eq 1 ]] || {
    echo "image verification continued on an operator that had already failed" >&2
    exit 1
  }
  [[ "$(grep -c '^192.0.2.11|' "$image_verify_log")" -eq 2 && "$(grep -c '^192.0.2.1|' "$image_verify_log")" -eq 1 ]] || {
    echo "image verification did not cover every host" >&2
    exit 1
  }
  unset -f final_topology_key_for_host final_pull_one_image
  unset -f final_ssh sleep
fi

if task6_selected host-loop-fail-closed; then
  host_loop_root="$fixture/host-loop-fail-closed"
  mkdir -p "$host_loop_root"
  printf '%s\n' '{"nodes":[{"id":0,"public_ip":"192.0.2.10","region":"us-east-1"},{"id":1,"public_ip":"192.0.2.11","region":"us-east-1"},{"id":2,"public_ip":"192.0.2.12","region":"us-east-1"}]}' >"$host_loop_root/inventory.json"
  FINAL_BLOC_IMAGE='bloc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
  FINAL_MEMPOOL_IMAGE='mempool@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
  FINAL_BMAX=512
  FINAL_EXPERIMENT_ID=test-campaign
  FINAL_NODE_COUNT=3
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  host_loop_log="$host_loop_root/ssh.log"
  : >"$host_loop_log"
  final_ssh() {
    printf '%s|%s\n' "$2" "$3" >>"$host_loop_log"
    [[ "$2" != 192.0.2.10 ]] || return 1
    [[ "$3" != *'docker inspect'* ]] || printf '%s\n' '--fault='
  }

  if final_start_services "$host_loop_root"; then
    echo "service startup masked the first operator failure" >&2
    exit 1
  fi
  [[ "$(grep -c '^192.0.2.10|' "$host_loop_log")" -eq 1 && ! -e "$host_loop_root/fault-evidence.json" ]] || {
    echo "service startup continued on an operator that had already failed" >&2
    exit 1
  }
  [[ "$(grep -c "MEMPOOL_MAX_ITEMS='512'" "$host_loop_log")" -eq 3 ]] || {
    echo "service startup omitted the validated bundle BMax" >&2
    exit 1
  }

  host_loop_calls=()
  final_ssh() {
    host_loop_calls+=("$2|$3")
    [[ "$2" != 192.0.2.10 ]]
  }
  if final_sampler_start "$host_loop_root" 1 8; then
    echo "sampler startup masked the first operator failure" >&2
    exit 1
  fi
  [[ "$(printf '%s\n' "${host_loop_calls[@]}" | grep -c 'nohup .*sample-container-resources.sh')" -eq 1 ]] || {
    echo "sampler startup launched another operator after the first failure" >&2
    exit 1
  }
  [[ "$(printf '%s\n' "${host_loop_calls[@]}" | grep -c 'touch .*bloc-resource')" -eq 3 ]] || {
    echo "sampler startup failure did not stop every potentially launched operator" >&2
    exit 1
  }

  host_loop_calls=()
  if final_sampler_stop "$host_loop_root" 1 8; then
    echo "sampler shutdown masked the first operator failure" >&2
    exit 1
  fi
  [[ "${#host_loop_calls[@]}" -eq 3 ]] || {
    echo "sampler shutdown did not attempt every operator after a failure" >&2
    exit 1
  }
  unset -f final_topology_key_for_host final_ssh
fi

if task6_selected resource-sampler-cell; then
  sampler_cell_root="$fixture/resource-sampler-cell"
  mkdir -p "$sampler_cell_root"
  printf '%s\n' '{"nodes":[{"id":0,"public_ip":"192.0.2.10","region":"us-east-1"},{"id":1,"public_ip":"192.0.2.11","region":"us-east-1"}]}' >"$sampler_cell_root/inventory.json"
  FINAL_EXPERIMENT_ID=test-campaign FINAL_NODE_COUNT=2
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  sampler_cell_log="$sampler_cell_root/ssh.log"
  final_ssh() { printf '%s|%s\n' "$2" "$3" >>"$sampler_cell_log"; }

  final_sampler_start "$sampler_cell_root" 2 32 || {
    echo "per-cell sampler did not pass its live/minimum-row startup gate" >&2
    exit 1
  }
  grep -Fq -- "--region 'us-east-1'" "$sampler_cell_log" || {
    echo "per-cell sampler omitted the operator region" >&2
    exit 1
  }
  grep -Fq -- "--scenario 'n2-b32-block-2'" "$sampler_cell_log" || {
    echo "per-cell sampler omitted the n/batch/block scenario identity" >&2
    exit 1
  }
  grep -Fq '/opt/bloc/ec2/resources/node-0-block-2-batch-32.csv' "$sampler_cell_log" || {
    echo "per-cell sampler output is not uniquely segmented" >&2
    exit 1
  }
  grep -Fq 'kill -0' "$sampler_cell_log" || {
    echo "per-cell sampler startup does not require a live PID" >&2
    exit 1
  }
  grep -Fq 'wc -l' "$sampler_cell_log" || {
    echo "per-cell sampler startup does not require minimum rows" >&2
    exit 1
  }

  : >"$sampler_cell_log"
  final_sampler_stop "$sampler_cell_root" 2 32 || {
    echo "per-cell sampler did not stop cleanly with valid output" >&2
    exit 1
  }
  grep -Fq "touch '/tmp/bloc-resource-node-0-block-2-batch-32.stop'" "$sampler_cell_log" || {
    echo "per-cell sampler shutdown omitted its unique stop file" >&2
    exit 1
  }
  grep -Fq 'kill -0' "$sampler_cell_log" || {
    echo "per-cell sampler shutdown does not wait for process exit" >&2
    exit 1
  }
  grep -Fq 'wc -l' "$sampler_cell_log" || {
    echo "per-cell sampler shutdown does not validate retained rows" >&2
    exit 1
  }
  grep -Fq 'timestamp,sample_index,node,region,scenario,phase,cpu_usage_us,memory_current_bytes,memory_peak_bytes,network_receive_bytes,network_transmit_bytes,restart_count,oom_killed' "$sampler_cell_log" || {
    echo "per-cell sampler shutdown does not validate the CSV schema" >&2
    exit 1
  }
  unset -f final_topology_key_for_host final_ssh
fi

if task6_selected fault-services; then
  fault_root="$fixture/fault-services"
  mkdir -p "$fault_root"
  printf '%s\n' '{"nodes":[{"id":0,"public_ip":"192.0.2.10"},{"id":1,"public_ip":"192.0.2.11"},{"id":2,"public_ip":"192.0.2.12"},{"id":3,"public_ip":"192.0.2.13"}]}' >"$fault_root/inventory.json"
  FINAL_BLOC_IMAGE=bloc FINAL_MEMPOOL_IMAGE=mempool FINAL_BMAX=128
  FINAL_FAULT=omit-proposal FINAL_FAULTY_OPERATORS=3 fault_ignored=0
  fault_log="$fault_root/ssh.log"
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  final_ssh() {
    printf '%s|%s\n' "$2" "$3" >>"$fault_log"
    [[ "$3" == *'docker inspect'* ]] || return 0
    if [[ "$2" == 192.0.2.13 && "$fault_ignored" -eq 0 ]]; then
      printf '%s\n' '--fault=omit-proposal'
    else
      printf '%s\n' '--fault='
    fi
  }
  final_start_services "$fault_root" || { echo "fault services did not start" >&2; exit 1; }
  grep -F '192.0.2.13|' "$fault_log" | grep -Fq "BLOC_FAULT='omit-proposal'" || {
    echo "faulty operator did not receive its fault" >&2
    exit 1
  }
  [[ "$(grep -c "BLOC_FAULT=''" "$fault_log")" -eq 3 ]] || {
    echo "honest operators were not started without a fault" >&2
    exit 1
  }
  jq -e '[.nodes[].fault_argument] == ["--fault=","--fault=","--fault=","--fault=omit-proposal"]' "$fault_root/fault-evidence.json" >/dev/null || {
    echo "fault evidence does not record each running container argument" >&2
    exit 1
  }
  fault_ignored=1
  if final_start_services "$fault_root" 2>/dev/null; then
    echo "service startup accepted an operator that ignored its fault" >&2
    exit 1
  fi
  unset -f final_topology_key_for_host final_ssh
  unset FINAL_FAULT FINAL_FAULTY_OPERATORS fault_ignored
fi

remote_job_root="$fixture/remote-jobs"
remote_job_count="$fixture/remote-job-count"
remote_status_counter="$fixture/remote-status-counter"
remote_start_calls=0
remote_status_failures=2
printf '%s\n' 0 >"$remote_status_counter"
final_ssh() {
  local key="$1" host="$2" command status_calls
  shift 2
  command="$*"
  if [[ "$command" == *' start '* ]]; then
    remote_start_calls=$((remote_start_calls + 1))
    BLOC_REMOTE_JOB_ROOT="$remote_job_root" bash -c "$command" >/dev/null
    [[ "$remote_start_calls" -ne 1 ]]
    return
  fi
  status_calls=$(($(cat "$remote_status_counter") + 1))
  printf '%s\n' "$status_calls" >"$remote_status_counter"
  if [[ "$status_calls" -le "$remote_status_failures" ]]; then
    return 255
  fi
  BLOC_REMOTE_JOB_ROOT="$remote_job_root" bash -c "$command"
}
sleep() { /bin/sleep 0.01; }
FINAL_REMOTE_JOB_COMMAND="$repo_root/scripts/lib/final-remote-job.sh"
FINAL_REMOTE_JOB_MAX_POLLS=100
FINAL_REMOTE_JOB_POLL_INTERVAL=0.01

final_run_remote_job test-key.pem 192.0.2.10 reconnect-job \
  bash -c 'printf "run\n" >>"$1"' _ "$remote_job_count" || {
    echo "remote evaluator job did not reconnect after lost SSH responses" >&2
    exit 1
  }
[[ "$remote_start_calls" -eq 2 && "$(cat "$remote_status_counter")" -ge 3 ]] || {
  echo "remote evaluator job used an unexpected reconnect schedule" >&2
  exit 1
}
[[ "$(wc -l <"$remote_job_count" | tr -d ' ')" -eq 1 ]] || {
  echo "remote evaluator job was re-executed after a lost start response" >&2
  exit 1
}

remote_status_failures=999
printf '%s\n' 0 >"$remote_status_counter"
remote_start_calls=0
FINAL_REMOTE_JOB_MAX_POLLS=3
if final_run_remote_job test-key.pem 192.0.2.10 reconnect-job \
  bash -c 'printf "duplicate\n" >>"$1"' _ "$remote_job_count"; then
  echo "remote evaluator polling accepted status exhaustion" >&2
  exit 1
fi
remote_status_failures=0
printf '%s\n' 0 >"$remote_status_counter"
FINAL_REMOTE_JOB_MAX_POLLS=100
final_run_remote_job test-key.pem 192.0.2.10 reconnect-job \
  bash -c 'printf "duplicate\n" >>"$1"' _ "$remote_job_count" || {
    echo "completed remote evaluator job could not be reattached" >&2
    exit 1
  }
[[ "$(wc -l <"$remote_job_count" | tr -d ' ')" -eq 1 ]] || {
  echo "reattaching a completed remote evaluator job re-executed it" >&2
  exit 1
}

remote_status_failures=0
printf '%s\n' 0 >"$remote_status_counter"
remote_start_calls=0
if final_run_remote_job test-key.pem 192.0.2.10 failed-job bash -c 'exit 23' 2>/dev/null; then
  echo "remote evaluator accepted a nonzero job exit status" >&2
  exit 1
fi
[[ "$(BLOC_REMOTE_JOB_ROOT="$remote_job_root" bash "$repo_root/scripts/lib/final-remote-job.sh" status failed-job)" == EXIT:23 ]] || {
  echo "remote evaluator failure status was not durable" >&2
  exit 1
}
unset -f final_ssh sleep
unset FINAL_REMOTE_JOB_COMMAND FINAL_REMOTE_JOB_MAX_POLLS FINAL_REMOTE_JOB_POLL_INTERVAL

# Every host step must overlap across hosts: each fake remote command waits
# until all four operators have reached the same step, and fails otherwise.
parallel_root="$fixture/parallel-hosts"
mkdir -p "$parallel_root/bundle/secrets" "$parallel_root/generated-public" "$parallel_root/logs"
printf '%s\n' '{"file_sha256":{"encrypted-corpus.json":"corpus-hash"}}' >"$parallel_root/bundle/bundle-manifest.json"
printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"},"nodes":[{"id":0,"public_ip":"192.0.2.10"},{"id":1,"public_ip":"192.0.2.11"},{"id":2,"public_ip":"192.0.2.12"},{"id":3,"public_ip":"192.0.2.13"}]}' >"$parallel_root/inventory.json"
(
  # Earlier cases replaced and removed some of these functions.
  source "$repo_root/scripts/lib/final-campaign-lifecycle.sh"
  FINAL_BUNDLE_ROOT="$parallel_root/bundle" FINAL_REPO_ROOT="$repo_root"
  FINAL_BLOC_IMAGE='123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:aa'
  FINAL_MEMPOOL_IMAGE='123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:bb'
  FINAL_BMAX=128 FINAL_SAMPLER=off
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  final_scp() { :; }
  final_rsync() { :; }
  final_ssh() {
    local waited=0
    if [[ "$2" != 192.0.2.1 ]]; then
      : >"$parallel_barrier/$2"
      while [[ "$(find "$parallel_barrier" -type f | wc -l)" -lt 4 ]]; do
        waited=$((waited + 1))
        if [[ "$waited" -gt 40 || -e "$parallel_barrier.serial" ]]; then
          : >"$parallel_barrier.serial"
          return 1
        fi
        /bin/sleep 0.05
      done
    fi
    [[ "$3" != *'docker inspect bloc'* ]] || printf '%s\n' '--fault='
  }
  sleep() { :; }
  for step in final_stage_hosts final_pull_verify_images final_start_services final_health_gate final_recover_artifacts; do
    parallel_barrier="$parallel_root/$step"
    mkdir -p "$parallel_barrier"
    if ! "$step" "$parallel_root" >/dev/null 2>&1 || [[ -e "$parallel_barrier.serial" ]]; then
      echo "$step handled operators one at a time" >&2
      exit 1
    fi
  done
  jq -e '[.nodes[].id] == [0,1,2,3]' "$parallel_root/fault-evidence.json" >/dev/null || {
    echo "parallel startup lost or reordered operator fault evidence" >&2
    exit 1
  }
)

empty_cleanup="$fixture/empty-cleanup.json"
nonempty_cleanup="$fixture/nonempty-cleanup.json"
printf '%s\n' '{"regions":{"us-east-1":{"query_succeeded":true,"instances":[],"volumes":[],"vpcs":[],"subnets":[],"security_groups":[],"route_tables":[],"key_pairs":[],"peering_connections":[]}},"iam":{"query_succeeded":true,"roles":[],"instance_profiles":[]},"terraform_state":[]}' >"$empty_cleanup"
printf '%s\n' '{"regions":{"us-east-1":{"query_succeeded":true,"instances":["i-leftover"],"volumes":[],"vpcs":[],"subnets":[],"security_groups":[],"route_tables":[],"key_pairs":[],"peering_connections":[]}},"iam":{"query_succeeded":true,"roles":[],"instance_profiles":[]},"terraform_state":[]}' >"$nonempty_cleanup"
final_assert_cleanup_empty "$empty_cleanup"
if final_assert_cleanup_empty "$nonempty_cleanup"; then
  echo "cleanup assertion accepted a retained instance" >&2
  exit 1
fi

materialize_root="$fixture/materialize-diagnostics"
materialize_bin="$materialize_root/bin"
materialize_log="$materialize_root/go.log"
mkdir -p "$materialize_root/generated-public" "$materialize_root/bundle" "$materialize_bin"
printf '{}\n' >"$materialize_root/inventory.json"
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >"$MATERIALIZE_LOG"\n' >"$materialize_bin/go"
chmod +x "$materialize_bin/go"
FINAL_REPO_ROOT="$repo_root" FINAL_BUNDLE_ROOT="$materialize_root/bundle"
FINAL_TOPOLOGY=same-az MATERIALIZE_LOG="$materialize_log"
export MATERIALIZE_LOG
FINAL_ACS_TRACE_SCHEMA=""
PATH="$materialize_bin:$PATH" final_materialize_public "$materialize_root"
if grep -Fq -- '--acs-trace' "$materialize_log"; then
  echo "legacy campaign materialization enabled ACS tracing" >&2
  exit 1
fi
FINAL_ACS_TRACE_SCHEMA=bloc-acs-trace/v1
PATH="$materialize_bin:$PATH" final_materialize_public "$materialize_root"
grep -Fq -- '--acs-trace' "$materialize_log" || {
  echo "diagnostic campaign materialization omitted ACS tracing" >&2
  exit 1
}
for mapping in same-az:T0-same-az three-region:T2-three-region wide-region:T3-wide-region; do
  FINAL_TOPOLOGY="${mapping%%:*}"
  PATH="$materialize_bin:$PATH" final_materialize_public "$materialize_root"
  grep -Fq -- "--topology ${mapping##*:} " "$materialize_log" || {
    echo "campaign materialization used the wrong topology for $FINAL_TOPOLOGY" >&2
    exit 1
  }
done
FINAL_TOPOLOGY=same-az
FINAL_STREAM_MODE=persistent FINAL_ACS_TRACE_SCHEMA=bloc-acs-trace/v2
PATH="$materialize_bin:$PATH" final_materialize_public "$materialize_root"
grep -Fq -- '--stream-mode persistent' "$materialize_log" || {
  echo "persistent campaign materialization omitted its stream mode" >&2
  exit 1
}

stage_root="$fixture/stage"
mkdir -p "$stage_root/bundle/secrets" "$stage_root/generated-public"
printf '%s\n' '{"file_sha256":{"encrypted-corpus.json":"corpus-hash"}}' >"$stage_root/bundle/bundle-manifest.json"
printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"},"nodes":[{"id":0,"public_ip":"192.0.2.10"}]}' >"$stage_root/inventory.json"
stage_log="$stage_root/stage.log"
FINAL_BUNDLE_ROOT="$stage_root/bundle"
FINAL_REPO_ROOT="$repo_root"
final_topology_key_for_host() { printf 'test-key.pem\n'; }
final_ssh() { printf 'ssh|%s|%s\n' "$2" "$3" >>"$stage_log"; }
final_scp() {
  printf 'scp|%s|%s\n' "$3" "$4" >>"$stage_log"
  [[ "${FINAL_STAGE_FAIL_COPY:-0}" -eq 0 ]]
}
sleep() { :; }

FINAL_STAGE_FAIL_COPY=0
final_stage_hosts "$stage_root"
[[ "$(grep -c 'cloud-init status --wait' "$stage_log")" -eq 2 ]] || { echo "staging did not wait for every host" >&2; exit 1; }
grep -Fq 'sudo mkdir -p /opt/bloc/ec2/results' "$stage_log" || { echo "controller staging did not create its directory with sudo" >&2; exit 1; }
grep -Fq 'chmod 644 /etc/bloc/cluster.json /etc/bloc/cluster.crs /etc/bloc/encrypted-corpus.json' "$stage_log" || {
  echo "staging did not make public container inputs readable" >&2
  exit 1
}
grep -Fq 'chmod 600 /etc/bloc/operator.json' "$stage_log" || { echo "staging did not keep the operator secret private" >&2; exit 1; }
grep -Fq 'sudo chown 10001:10001 /etc/bloc/operator.json' "$stage_log" || {
  echo "staging did not assign the operator secret to the frozen runtime identity" >&2
  exit 1
}
grep -Fq 'run-final-remote-job.sh' "$stage_log" || {
  echo "controller staging omitted the reconnectable remote-job helper" >&2
  exit 1
}
if task6_selected controller-output; then
  grep -Fq 'sudo chown 10001:10001 /opt/bloc/ec2/results' "$stage_log" || {
    echo "controller results are not writable by the frozen runtime identity" >&2
    exit 1
  }
fi

: >"$stage_log"
FINAL_STAGE_FAIL_COPY=1
if final_stage_hosts "$stage_root"; then
  echo "staging ignored a failed copy" >&2
  exit 1
fi
[[ "$(grep -c '^scp|192.0.2.10|' "$stage_log")" -eq 1 && "$(grep -c '^scp|192.0.2.1|' "$stage_log")" -eq 1 ]] || { echo "staging continued after a failed copy" >&2; exit 1; }
unset -f final_topology_key_for_host final_ssh final_scp sleep

health_root="$fixture/health"
mkdir -p "$health_root"
printf '%s\n' '{"nodes":[{"id":0,"public_ip":"192.0.2.10"}]}' >"$health_root/inventory.json"
health_attempts=0
health_sleeps=0
health_always_fail=0
health_commands=()
FINAL_BMAX=512
final_topology_key_for_host() { printf 'test-key.pem\n'; }
final_ssh() {
  health_attempts=$((health_attempts + 1))
  health_commands+=("$3")
  if [[ "$health_always_fail" -eq 1 ]]; then
    return 1
  fi
  [[ "$health_attempts" -ge 3 ]]
}
sleep() { health_sleeps=$((health_sleeps + 1)); }

final_wait_node_healthy test-key.pem 192.0.2.10 || { echo "health gate did not retry until readiness" >&2; exit 1; }
[[ "$health_attempts" -eq 3 && "$health_sleeps" -eq 2 ]] || {
  echo "health gate used an unexpected retry schedule" >&2
  exit 1
}
grep -Fq 'limit=512' <<<"${health_commands[*]}" || {
  echo "health gate did not request the complete BMax-512 corpus" >&2
  exit 1
}
grep -Fq '= 512' <<<"${health_commands[*]}" || {
  echo "health gate did not require exactly 512 returned items" >&2
  exit 1
}

health_attempts=0
health_sleeps=0
health_always_fail=1
if final_wait_node_healthy test-key.pem 192.0.2.10 2>/dev/null; then
  echo "health gate accepted a node that never became ready" >&2
  exit 1
fi
[[ "$health_attempts" -eq 60 && "$health_sleeps" -eq 59 ]] || {
  echo "health gate did not stop at the bounded attempt limit" >&2
  exit 1
}
if final_health_gate "$health_root" 2>/dev/null; then
  echo "health gate masked a node that never became ready" >&2
  exit 1
fi
unset -f final_topology_key_for_host final_ssh sleep

if task6_selected measurement-failure; then
  measurement_root="$fixture/measurement-failure"
  mkdir -p "$measurement_root"
  printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"}}' >"$measurement_root/inventory.json"
  FINAL_EXPERIMENT_ID=measurement-failure FINAL_BLOCKS=1 FINAL_REPETITIONS=3 FINAL_BATCHES=8,32,128
  FINAL_WARMUPS=1 FINAL_SEED=20260621 FINAL_DEADLINE=12s
  FINAL_BLOC_IMAGE='bloc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
  FINAL_SOURCE_SHA=cccccccccccccccccccccccccccccccccccccccc
  measurement_attempts=0
  final_topology_key_for_host() { printf 'test-key.pem\n'; }
  final_ssh() { return 1; }
  final_run_remote_job() { measurement_attempts=$((measurement_attempts + 1)); return 1; }
  if final_execute_measurement "$measurement_root"; then
    echo "measurement accepted failed evaluator SSH commands" >&2
    exit 1
  fi
  [[ "$measurement_attempts" -eq 1 ]] || {
    echo "measurement continued after the first evaluator SSH failure" >&2
    exit 1
  }
  unset -f final_topology_key_for_host final_ssh final_run_remote_job
fi

measurement_slots_root="$fixture/measurement-slots"
mkdir -p "$measurement_slots_root"
printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"}}' >"$measurement_slots_root/inventory.json"
measurement_commands="$measurement_slots_root/commands.log"
FINAL_EXPERIMENT_ID=measurement-slots FINAL_SEED=20260621 FINAL_DEADLINE=12s
FINAL_BLOC_IMAGE='bloc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
FINAL_SOURCE_SHA=cccccccccccccccccccccccccccccccccccccccc
FINAL_SAMPLER=off FINAL_BATCHES=8,32,128
final_topology_key_for_host() { printf 'test-key.pem\n'; }
final_ssh() { echo "measurement used foreground SSH" >&2; return 1; }
final_run_remote_job() { printf '%s\n' "$*" >>"$measurement_commands"; }

FINAL_BLOCKS=1 FINAL_REPETITIONS=3 FINAL_WARMUPS=1
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
readiness_slots="$(sed -n "s/.*--first-slot \([0-9][0-9]*\).*/\1/p" "$measurement_commands")"
[[ "$readiness_slots" == $'1\n5\n9' ]] || {
  echo "readiness measurement reused or skipped slots: ${readiness_slots:-missing --first-slot}" >&2
  exit 1
}
FINAL_MAX_DECODE_WORKERS=2
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
if grep -Fq -- '--max-decode-workers' "$measurement_commands"; then
  echo "measurement passed a node-configuration flag unsupported by eval-remote" >&2
  exit 1
fi
FINAL_MAX_DECODE_WORKERS=1

FINAL_BLOCKS=10 FINAL_REPETITIONS=1000 FINAL_WARMUPS=10
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
primary_slots="$(sed -n "s/.*--first-slot \([0-9][0-9]*\).*/\1/p" "$measurement_commands")"
expected_primary_slots=$'1\n111\n221\n331\n431\n531\n631\n731\n831\n931\n1031\n1131\n1231\n1331\n1431\n1531\n1631\n1731\n1831\n1931\n2031\n2131\n2231\n2331\n2431\n2531\n2631\n2731\n2831\n2931'
[[ "$primary_slots" == "$expected_primary_slots" ]] || {
  echo "primary measurement slot ranges overlap or contain gaps: ${primary_slots:-missing --first-slot}" >&2
  exit 1
}

FINAL_BLOCKS=3 FINAL_REPETITIONS=30 FINAL_WARMUPS=5 FINAL_BATCHES=512
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
extension_slots="$(sed -n "s/.*--first-slot \([0-9][0-9]*\).*/\1/p" "$measurement_commands")"
extension_batches="$(sed -n "s/.*--batch-size \([0-9][0-9]*\).*/\1/p" "$measurement_commands")"
[[ "$extension_slots" == $'1\n16\n26' && "$extension_batches" == $'512\n512\n512' ]] || {
  echo "extension measurement did not isolate one batch or preserve slot ranges" >&2
  exit 1
}

FINAL_BLOCKS=1 FINAL_REPETITIONS=10 FINAL_WARMUPS=10 FINAL_BATCHES=128
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
! grep -Fq -- '--min-selected' "$measurement_commands" || { echo "honest measurement relaxed its exact batch size" >&2; exit 1; }
! grep -Fq -- '--slot-interval' "$measurement_commands" || { echo "back-to-back measurement set a slot interval" >&2; exit 1; }
FINAL_SLOT_INTERVAL=12s final_execute_measurement "$measurement_slots_root"
grep -Fq -- '--slot-interval 12s' "$measurement_commands" || { echo "spaced measurement omitted its slot interval" >&2; exit 1; }
FINAL_MIN_SELECTED=86 final_execute_measurement "$measurement_slots_root"
grep -Fq -- '--min-selected 86' "$measurement_commands" || { echo "omitted-list measurement kept the exact batch size" >&2; exit 1; }

FINAL_BLOCKS=4 FINAL_REPETITIONS=40 FINAL_WARMUPS=10 FINAL_BATCHES=32,128
: >"$measurement_commands"
final_execute_measurement "$measurement_slots_root"
pair_batches="$(sed -n "s/.*--batch-size \([0-9][0-9]*\).*/\1/p" "$measurement_commands" | paste -sd, -)"
[[ "$pair_batches" == 32,128,128,32,32,128,128,32 ]] || {
  echo "two-batch measurement did not alternate batch order: $pair_batches" >&2
  exit 1
}

resource_measurement_log="$measurement_slots_root/resource-events.log"
: >"$resource_measurement_log"
FINAL_BLOCKS=1 FINAL_REPETITIONS=3 FINAL_WARMUPS=0 FINAL_SAMPLER=on FINAL_BATCHES=8,32,128
final_sampler_start() { printf 'start|%s|%s\n' "$2" "$3" >>"$resource_measurement_log"; }
final_sampler_stop() { printf 'stop|%s|%s\n' "$2" "$3" >>"$resource_measurement_log"; }
final_run_remote_job() {
  local batch=''
  while [[ $# -gt 0 ]]; do
    if [[ "$1" == --batch-size ]]; then batch="$2"; break; fi
    shift
  done
  printf 'measure|%s\n' "$batch" >>"$resource_measurement_log"
}
final_execute_measurement "$measurement_slots_root"
[[ "$(cat "$resource_measurement_log")" == $'start|1|8\nmeasure|8\nstop|1|8\nstart|1|32\nmeasure|32\nstop|1|32\nstart|1|128\nmeasure|128\nstop|1|128' ]] || {
  echo "resource measurement did not isolate the sampler to each balanced block/batch cell" >&2
  exit 1
}
unset -f final_topology_key_for_host final_ssh final_run_remote_job
unset -f final_sampler_start final_sampler_stop

recovery_root="$fixture/recovery"
mkdir -p "$recovery_root"
printf '%s\n' '{"controller":{"public_ip":"192.0.2.1"},"nodes":[{"id":0,"public_ip":"192.0.2.10"}]}' >"$recovery_root/inventory.json"
recovery_log="$recovery_root/recovery.log"
recovery_rsync_log="$recovery_root/rsync.log"
FINAL_BLOC_IMAGE='bloc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
FINAL_MEMPOOL_IMAGE='mempool@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
FINAL_SAMPLER=off
final_topology_key_for_host() { printf 'test-key.pem\n'; }
final_ssh() { printf '%s\n' "$3" >>"$recovery_log"; }
rsync() { printf '%s\n' "$*" >>"$recovery_rsync_log"; return 0; }

run_recovery() {
  local artifact_root="$1"
  final_recover_artifacts "$artifact_root"
}
mkdir -p "$fixture/empty-recovery"
: >"$fixture/empty-recovery/inventory.json"
run_recovery "$fixture/empty-recovery"
[[ ! -e "$recovery_rsync_log" && ! -e "$recovery_log" ]] || {
  echo 'recovery attempted SSH for an empty Terraform inventory' >&2
  exit 1
}
run_recovery "$recovery_root"
grep -Fq "BLOC_IMAGE='$FINAL_BLOC_IMAGE'" "$recovery_log" || { echo "recovery omitted BLOC_IMAGE" >&2; exit 1; }
grep -Fq "MEMPOOL_IMAGE='$FINAL_MEMPOOL_IMAGE'" "$recovery_log" || { echo "recovery omitted MEMPOOL_IMAGE" >&2; exit 1; }
grep -Fq "MEMPOOL_MAX_ITEMS='$FINAL_BMAX'" "$recovery_log" || { echo "recovery omitted validated bundle BMax" >&2; exit 1; }
grep -Fq 'docker compose -f operator-compose.yaml logs --no-color' "$recovery_log" || { echo "recovery omitted Compose logs" >&2; exit 1; }
grep -Fq '/opt/bloc/ec2/jobs/' "$recovery_rsync_log" || { echo "recovery omitted controller job state" >&2; exit 1; }
grep -Fq -- '--timeout=60' "$recovery_rsync_log" || { echo "recovery rsync lacks a bounded I/O timeout" >&2; exit 1; }
grep -Fq -- '-o ConnectTimeout=10' "$recovery_rsync_log" || { echo "recovery rsync SSH lacks a connection timeout" >&2; exit 1; }
if grep -Fq '/opt/bloc/ec2/resources/' "$recovery_rsync_log"; then
  echo "latency recovery requested resource-sampler output while the sampler was off" >&2
  exit 1
fi
if task6_selected recovery-node-id; then
  grep -Fq "NODE_ID='0'" "$recovery_log" || { echo "recovery omitted operator NODE_ID" >&2; exit 1; }
fi

: >"$recovery_log"
: >"$recovery_rsync_log"
FINAL_SAMPLER=on
run_recovery "$recovery_root"
grep -Fq '/opt/bloc/ec2/resources/' "$recovery_rsync_log" || {
  echo "resource recovery omitted sampler output while the sampler was on" >&2
  exit 1
}
grep -Fq -- '--timeout=60' "$recovery_rsync_log" || { echo "resource recovery rsync lacks a bounded I/O timeout" >&2; exit 1; }

rsync() {
  printf '%s\n' "$*" >>"$recovery_rsync_log"
  [[ "$*" != *'/opt/bloc/ec2/resources/'* ]]
}
if run_recovery "$recovery_root"; then
  echo "resource recovery accepted missing sampler evidence" >&2
  exit 1
fi
unset -f final_topology_key_for_host final_ssh rsync run_recovery

apt_log="$fixture/apt-get.log"
fake_bin="$fixture/fake-bin"
mkdir -p "$fake_bin"
cat >"$fake_bin/apt-get" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >>"$APT_GET_LOG"
[[ "${1:-}" != install ]] || exit 97
EOF
chmod +x "$fake_bin/apt-get"

for user_data in \
  "$repo_root/deploy/ec2/terraform/user-data.sh" \
  "$repo_root/deploy/ec2/terraform-three-region/user-data.sh"; do
  : >"$apt_log"
  status=0
  PATH="$fake_bin:/usr/bin:/bin" APT_GET_LOG="$apt_log" bash "$user_data" >/dev/null 2>&1 || status=$?
  [[ "$status" -eq 97 ]] || { echo "user data did not reach the controlled package boundary: $user_data" >&2; exit 1; }
  awk '
    $1 == "install" {
      for (i = 1; i <= NF; i++) if ($i == "jq") found = 1
    }
    END { exit found ? 0 : 1 }
  ' "$apt_log" || { echo "user data does not install jq: $user_data" >&2; exit 1; }
done

compose_json="$(
  NODE_ID=0 \
  BLOC_IMAGE='123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' \
  MEMPOOL_IMAGE='123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb' \
  MEMPOOL_MAX_ITEMS=512 \
  docker compose -f "$repo_root/deploy/ec2/operator-compose.yaml" config --format json
)"
jq -e '.services["bloc-node"].volumes | any(.target == "/config/cluster.crs" and .read_only == true)' <<<"$compose_json" >/dev/null || {
  echo "Compose does not expose the canonical CRS path read-only" >&2
  exit 1
}
jq -e '.services["bloc-node"].volumes | any(.target == "/config/cluster.ec2.crs" and .read_only == true)' <<<"$compose_json" >/dev/null || {
  echo "Compose no longer exposes the legacy EC2 CRS path" >&2
  exit 1
}
jq -e '(.services["mempool-il"].ports // []) | any(.target == 8080 and .published == "8080" and .host_ip == "127.0.0.1" and .protocol == "tcp")' <<<"$compose_json" >/dev/null || {
  echo "Compose does not expose mempool health on loopback-only port 8080" >&2
  exit 1
}
jq -e '.services["bloc-node"].command[-1] == "--fault="' <<<"$compose_json" >/dev/null || {
  echo "Compose does not default operators to no injected fault" >&2
  exit 1
}
jq -e 'all((.services["mempool-il"].ports // [])[]; .target != 8080 or .host_ip == "127.0.0.1")' <<<"$compose_json" >/dev/null || {
  echo "Compose exposes mempool port 8080 beyond host loopback" >&2
  exit 1
}
jq -e '
  .services["mempool-il"].command as $command |
  ($command | index("-max-items")) as $index |
  $index != null and $command[$index + 1] == "512"
' <<<"$compose_json" >/dev/null || {
  echo "Compose did not parameterize mempool max-items from the validated BMax" >&2
  exit 1
}

make_fixture() {
  local root="$1"
  mkdir -p "$root/bundle/secrets"
  printf 'identity\n' >"$root/bundle/cluster-identity.json"
  printf 'crs\n' >"$root/bundle/cluster.crs"
  printf 'corpus\n' >"$root/bundle/encrypted-corpus.json"
  printf 'secret\n' >"$root/bundle/secrets/operator-0.json"
  chmod 600 "$root/bundle/secrets/operator-0.json"
  printf '{"version":"bloc-campaign-bundle-v1","source_sha":"","bloc_image":"","mempool_image":"","n":4,"threshold":3,"bmax":128,"max_combine_workers":1,"max_decode_workers":1,"public_config_id":"public","encrypted_corpus_id":"corpus","file_sha256":{}}\n' >"$root/bundle/bundle-manifest.json"
}

install_fakes() {
  FINAL_TEST_ROOT="$1"
  FINAL_EVENT_LOG="$FINAL_TEST_ROOT/events"
  : >"$FINAL_EVENT_LOG"
  FINAL_BUNDLE_ROOT="$FINAL_TEST_ROOT/bundle"
  FINAL_NODE_COUNT=4
  FINAL_TOPOLOGY=same-az
  FINAL_EXPERIMENT_ID=test-campaign
  FINAL_SOURCE_SHA=cccccccccccccccccccccccccccccccccccccccc
  FINAL_BLOC_IMAGE=bloc@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
  FINAL_MEMPOOL_IMAGE=mempool@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb
  FINAL_PHASE=latency
  FINAL_SAMPLER=off FINAL_WARMUPS=10 FINAL_REPETITIONS=1000 FINAL_BLOCKS=10
  FINAL_BATCHES=8,32,128 FINAL_SEED=20260621 FINAL_DEADLINE=12s
  FINAL_ACS_TRACE_SCHEMA=""
  FINAL_STREAM_MODE=fresh
  FINAL_MAX_COMBINE_WORKERS=1
  FINAL_MAX_DECODE_WORKERS=1
  FINAL_FAIL_STAGE=""

  final_topology_prepare() { printf 'prepare\n' >>"$FINAL_EVENT_LOG"; }
  final_topology_apply() {
    printf 'apply\n' >>"$FINAL_EVENT_LOG"
    printf '{"controller":{"public_ip":"192.0.2.1"},"nodes":[{"id":0,"public_ip":"192.0.2.10"}]}\n' >"$1/inventory.json"
  }
  final_topology_key_for_host() { printf '%s/key.pem\n' "$FINAL_TEST_ROOT"; }
  final_topology_destroy() { printf 'destroy\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != cleanup ]]; }
  final_topology_verify_absent() {
    printf 'verify-absent\n' >>"$FINAL_EVENT_LOG"
    printf '{}\n' >"$1/cleanup-topology.json"
    FINAL_CLEANUP_REGIONS=us-east-1
    export FINAL_CLEANUP_REGIONS
  }
  final_materialize_public() {
    printf 'materialize\n' >>"$FINAL_EVENT_LOG"
    mkdir -p "$1/generated-public"
    local materialized_workers="$FINAL_MAX_COMBINE_WORKERS"
    local materialized_decode_workers="$FINAL_MAX_DECODE_WORKERS"
    if [[ "$FINAL_FAIL_STAGE" == worker-frozen ]]; then
      jq '.max_combine_workers=1' "$1/frozen-inputs.json" >"$1/frozen-inputs.json.tmp"
      mv "$1/frozen-inputs.json.tmp" "$1/frozen-inputs.json"
    elif [[ "$FINAL_FAIL_STAGE" == worker-generated ]]; then
      materialized_workers=1
    elif [[ "$FINAL_FAIL_STAGE" == decode-generated ]]; then
      materialized_decode_workers=1
    fi
    if [[ "$FINAL_FAIL_STAGE" == decode-frozen ]]; then
      jq '.max_decode_workers=1' "$1/frozen-inputs.json" >"$1/frozen-inputs.json.tmp"
      mv "$1/frozen-inputs.json.tmp" "$1/frozen-inputs.json"
    elif [[ "$FINAL_FAIL_STAGE" == decode-default-null ]]; then
      jq '.max_decode_workers=null' "$1/frozen-inputs.json" >"$1/frozen-inputs.json.tmp"
      mv "$1/frozen-inputs.json.tmp" "$1/frozen-inputs.json"
    elif [[ "$FINAL_FAIL_STAGE" == decode-default-false ]]; then
      jq '.max_decode_workers=false' "$1/frozen-inputs.json" >"$1/frozen-inputs.json.tmp"
      mv "$1/frozen-inputs.json.tmp" "$1/frozen-inputs.json"
    fi
    printf '{"limits":{"max_combine_workers":%s,"max_decode_workers":%s}}\n' "$materialized_workers" "$materialized_decode_workers" >"$1/generated-public/cluster.json"
    printf 'crs\n' >"$1/generated-public/cluster.crs"
    printf '{"max_combine_workers":%s,"max_decode_workers":%s}\n' "$materialized_workers" "$materialized_decode_workers" >"$1/generated-public/remote-eval.json"
  }
  final_stage_hosts() { printf 'stage\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != checksum ]]; }
  final_pull_verify_images() { printf 'images\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != image ]]; }
  final_start_services() { printf 'start\n' >>"$FINAL_EVENT_LOG"; }
  final_health_gate() { printf 'health\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != health ]]; }
  final_sampler_start() { printf 'sampler-start\n' >>"$FINAL_EVENT_LOG"; }
  final_sampler_stop() { printf 'sampler-stop\n' >>"$FINAL_EVENT_LOG"; }
  final_execute_measurement() { printf 'measure\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != evaluator ]]; }
  final_recover_artifacts() { printf 'recover\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != recovery ]]; }
  python3() {
    case "$*" in
      *finalize-final-resources*) printf 'finalize-resources\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != resource-artifacts ]] ;;
      *assert-final-phase*) printf 'validate-phase\n' >>"$FINAL_EVENT_LOG"; [[ "$FINAL_FAIL_STAGE" != validation ]] ;;
      *assert-final-cleanup*) printf 'validate-cleanup\n' >>"$FINAL_EVENT_LOG" ;;
      *) command python3 "$@" ;;
    esac
  }
}

run_case() {
  local name="$1" phase="$2" sampler="$3" fail_stage="$4" expected="$5" trace_schema="${6:-}" stream_mode="${7:-fresh}"
  local batches="${8:-8,32,128}" nodes="${9:-4}"
  local root="$fixture/$name"
  make_fixture "$root"
  install_fakes "$root"
  FINAL_PHASE="$phase" FINAL_SAMPLER="$sampler" FINAL_FAIL_STAGE="$fail_stage" FINAL_ACS_TRACE_SCHEMA="$trace_schema" FINAL_STREAM_MODE="$stream_mode"
  FINAL_BATCHES="$batches" FINAL_NODE_COUNT="$nodes"
  local threshold=3 bmax=128
  [[ "$nodes" -eq 7 ]] && threshold=5
  [[ "$nodes" -eq 10 ]] && threshold=7
  [[ "$batches" == 512 ]] && bmax=512
  local combine_workers=1
  [[ "$bmax" -eq 512 ]] && combine_workers=2
  local decode_workers=1
  [[ "$name" == decode-explicit || "$name" == decode-frozen || "$name" == decode-generated ]] && decode_workers=2
  FINAL_MAX_COMBINE_WORKERS="$combine_workers"
  FINAL_MAX_DECODE_WORKERS="$decode_workers"
  jq --arg source "$FINAL_SOURCE_SHA" --arg bloc "$FINAL_BLOC_IMAGE" --arg mempool "$FINAL_MEMPOOL_IMAGE" \
    --argjson n "$nodes" --argjson threshold "$threshold" --argjson bmax "$bmax" --argjson workers "$combine_workers" --argjson decode_workers "$decode_workers" \
    '.source_sha=$source | .bloc_image=$bloc | .mempool_image=$mempool | .n=$n | .threshold=$threshold | .bmax=$bmax | .max_combine_workers=$workers | .max_decode_workers=$decode_workers' \
    "$FINAL_BUNDLE_ROOT/bundle-manifest.json" >"$FINAL_BUNDLE_ROOT/bundle-manifest.json.tmp"
  mv "$FINAL_BUNDLE_ROOT/bundle-manifest.json.tmp" "$FINAL_BUNDLE_ROOT/bundle-manifest.json"
  if [[ "$name" == decode-legacy-omission ]]; then
    jq 'del(.max_decode_workers)' "$FINAL_BUNDLE_ROOT/bundle-manifest.json" >"$FINAL_BUNDLE_ROOT/bundle-manifest.json.tmp"
    mv "$FINAL_BUNDLE_ROOT/bundle-manifest.json.tmp" "$FINAL_BUNDLE_ROOT/bundle-manifest.json"
  fi
  status=0
  final_run_campaign_lifecycle "$root/artifacts" || status=$?
  [[ "$status" -eq "$expected" ]] || { echo "$name status=$status, want $expected" >&2; exit 1; }
  printf '%s\n' "$root"
}

if task6_selected mandatory-validation; then
  success_root="$(run_case success latency off '' 0)"
  [[ "$(tr '\n' ' ' <"$success_root/events")" == 'prepare apply materialize stage images start health measure recover destroy verify-absent validate-phase validate-cleanup ' ]] || {
    echo "successful lifecycle did not run mandatory artifact validation" >&2
    exit 1
  }
  ! grep -q sampler "$success_root/events"

  diagnostic_root="$(run_case diagnostic latency off '' 0 bloc-acs-trace/v1)"
  jq -e '.acs_trace_schema == "bloc-acs-trace/v1"' "$diagnostic_root/artifacts/manifest.json" >/dev/null || {
    echo "diagnostic lifecycle manifest omitted its ACS trace schema" >&2
    exit 1
  }

  diagnostic_v2_root="$(run_case diagnostic-v2 latency off '' 0 bloc-acs-trace/v2 persistent)"
  jq -e '.acs_trace_schema == "bloc-acs-trace/v2" and .stream_mode == "persistent"' "$diagnostic_v2_root/artifacts/manifest.json" >/dev/null || {
    echo "persistent diagnostic lifecycle manifest omitted mode/schema provenance" >&2
    exit 1
  }

  extension_root="$(run_case extension-pilot extension-pilot off '' 0 '' persistent-lanes 128 10)"
  jq -e '.phase == "extension-pilot" and .node_count == 10 and .batches == [128] and
    .stream_mode == "persistent-lanes" and .execution_mode == "persistent" and
    .echo_mode == "broadcast" and .selective_echo_enabled == false' \
    "$extension_root/artifacts/manifest.json" >/dev/null || {
    echo "extension lifecycle manifest omitted its single-cell schedule or mode provenance" >&2
    exit 1
  }
  jq -e '.n == 10 and .threshold == 7 and .bmax == 128 and .source_sha == "cccccccccccccccccccccccccccccccccccccccc"' \
    "$extension_root/artifacts/frozen-inputs.json" >/dev/null || {
    echo "extension lifecycle did not freeze its exact bundle shape and source provenance" >&2
    exit 1
  }

  jq -e '.fault_mode == "none" and .faulty_operators == []' "$extension_root/artifacts/manifest.json" >/dev/null || {
    echo "lifecycle manifest omitted its fault provenance" >&2
    exit 1
  }
  export FINAL_FAULT=corrupt-share FINAL_FAULTY_OPERATORS=7,8,9
  fault_manifest_root="$(run_case fault-manifest thesis-faults off '' 0 '' persistent-lanes 128 10)"
  unset FINAL_FAULT FINAL_FAULTY_OPERATORS
  jq -e '.fault_mode == "corrupt-share" and .faulty_operators == [7,8,9]' "$fault_manifest_root/artifacts/manifest.json" >/dev/null || {
    echo "fault lifecycle manifest omitted its faulty operators" >&2
    exit 1
  }

  extension_512_root="$(run_case extension-512-pilot extension-pilot off '' 0 '' persistent-lanes 512 4)"
  jq -e '.max_combine_workers == 2' "$extension_512_root/artifacts/manifest.json" >/dev/null || {
    echo "B512 lifecycle manifest omitted combine workers" >&2
    exit 1
  }
  jq -e '.max_combine_workers == 2' "$extension_512_root/artifacts/frozen-inputs.json" >/dev/null || {
    echo "B512 lifecycle frozen inputs omitted combine workers" >&2
    exit 1
  }
  jq -e '.max_decode_workers == 1' "$extension_512_root/artifacts/manifest.json" >/dev/null || {
    echo "historical B512 lifecycle forced decode workers to two" >&2
    exit 1
  }
  decode_root="$(run_case decode-explicit extension-pilot off '' 0 '' persistent-lanes 512 4)"
  jq -e '.max_decode_workers == 2' "$decode_root/artifacts/manifest.json" >/dev/null || {
    echo "lifecycle manifest omitted explicit decode workers" >&2
    exit 1
  }
  jq -e '.max_decode_workers == 2' "$decode_root/artifacts/frozen-inputs.json" >/dev/null || {
    echo "lifecycle frozen inputs omitted explicit decode workers" >&2
    exit 1
  }
  run_case decode-frozen extension-pilot off decode-frozen 1 '' persistent-lanes 512 4 >/dev/null
  run_case decode-generated extension-pilot off decode-generated 1 '' persistent-lanes 512 4 >/dev/null
  run_case decode-default-null extension-pilot off decode-default-null 1 '' persistent-lanes 512 4 >/dev/null
  run_case decode-default-false extension-pilot off decode-default-false 1 '' persistent-lanes 512 4 >/dev/null
  legacy_decode_root="$(run_case decode-legacy-omission extension-pilot off '' 0 '' persistent-lanes 512 4)"
  jq -e 'has("max_decode_workers") | not' "$legacy_decode_root/artifacts/frozen-inputs.json" >/dev/null || {
    echo "historical decode-worker omission was materialized as null" >&2
    exit 1
  }
  run_case extension-512-frozen-drift extension-pilot off worker-frozen 1 '' persistent-lanes 512 4 >/dev/null
  run_case extension-512-generated-drift extension-pilot off worker-generated 1 '' persistent-lanes 512 4 >/dev/null

  resource_root="$(run_case resource resource on '' 0)"
  grep -Fq finalize-resources "$resource_root/events"

  for stage in checksum image health evaluator recovery cleanup validation; do
    failed_root="$(run_case "failure-$stage" latency off "$stage" 1)"
    grep -Fq recover "$failed_root/events"
    grep -Fq destroy "$failed_root/events"
    grep -Fq verify-absent "$failed_root/events"
  done

  evaluator_lifecycle="$fixture/failure-evaluator/artifacts/lifecycle.jsonl"
  jq -e 'select(.event == "measurement") | .status == "failed"' "$evaluator_lifecycle" >/dev/null
  jq -e 'select(.event == "recovery") | .status == "ok"' "$evaluator_lifecycle" >/dev/null
  jq -e 'select(.event == "destroy") | .status == "ok"' "$evaluator_lifecycle" >/dev/null
  jq -e 'select(.event == "cleanup-verification") | .status == "ok"' "$evaluator_lifecycle" >/dev/null
  recovery_lifecycle="$fixture/failure-recovery/artifacts/lifecycle.jsonl"
  jq -e 'select(.event == "recovery") | .status == "failed"' "$recovery_lifecycle" >/dev/null
  jq -e 'select(.event == "destroy") | .status == "ok"' "$recovery_lifecycle" >/dev/null

  checksum_root="$fixture/failure-checksum"
  ! grep -Fq start "$checksum_root/events"
  image_root="$fixture/failure-image"
  ! grep -Fq start "$image_root/events"
  jq -e '.status == "invalid"' "$fixture/failure-validation/artifacts/manifest.json" >/dev/null || {
    echo "artifact validation failure did not invalidate the manifest" >&2
    exit 1
  }
fi

if find "$fixture" -path '*/artifacts/*' -type f \( -name '*secret*' -o -name 'operator-*.json' \) | grep -q .; then
  echo "private secret leaked into a public artifact root" >&2
  exit 1
fi

echo "final campaign lifecycle tests passed"

if [[ "${1:-}" == same-az ]]; then
  [[ -f "$repo_root/deploy/ec2/final-topology-same-az.sh" ]] || { echo "same-AZ adapter is missing" >&2; exit 1; }
  source "$repo_root/deploy/ec2/final-topology-same-az.sh"
  adapter_root="$fixture/same-az-adapter"
  mkdir -p "$adapter_root/bundle"
  FINAL_REPO_ROOT="$repo_root" FINAL_NODE_COUNT=10 FINAL_EXPERIMENT_ID=adapter-test
  FINAL_BUNDLE_ROOT="$adapter_root/bundle"
  FINAL_ADMIN_CIDR=127.0.0.1/32 FINAL_AWS_PROFILE=default
  FINAL_BLOC_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:$(printf 'a%.0s' {1..64})"
  FINAL_MEMPOOL_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:$(printf 'b%.0s' {1..64})"
  final_same_az_prepare_files "$adapter_root" 10 || exit 1
  tfvars="$adapter_root/generated-public/terraform/campaign.auto.tfvars"
  grep -Fq 'node_count = 10' "$tfvars"
  grep -Fq 'availability_zone = "us-east-1a"' "$tfvars"
  grep -Fq 'operator_instance_type = "t3.small"' "$tfvars"
  grep -Fq 'controller_instance_type = "t3.small"' "$tfvars"
  grep -Fq 'controller_root_volume_size = 16' "$tfvars"
  grep -Fq 'volume_size           = var.controller_root_volume_size' "$adapter_root/generated-public/terraform/main.tf"
  grep -Fq 'cpu_credits = "unlimited"' "$tfvars"
  grep -Fq 'arn:aws:ecr:us-east-1:123456789012:repository/bloc-node' "$tfvars"
  grep -Fq 'arn:aws:ecr:us-east-1:123456789012:repository/mempool-il' "$tfvars"
  c8i_root="$fixture/same-az-c8i-adapter"
  FINAL_OPERATOR_INSTANCE_TYPE=c8i.2xlarge
  final_same_az_prepare_files "$c8i_root" 10 || exit 1
  grep -Fq 'operator_instance_type = "c8i.2xlarge"' "$c8i_root/generated-public/terraform/campaign.auto.tfvars" || {
    echo "same-AZ adapter ignored the C8i operator type" >&2
    exit 1
  }
  grep -Fq 'dynamic "credit_specification"' "$c8i_root/generated-public/terraform/main.tf" || {
    echo "same-AZ Terraform sets CPU credits on C8i operators" >&2
    exit 1
  }
  unset FINAL_OPERATOR_INSTANCE_TYPE
  if task6_selected local-key-cleanup; then
    mkdir -p "$(dirname "$FINAL_SAME_AZ_KEY_PATH")"
    printf 'temporary-key\n' >"$FINAL_SAME_AZ_KEY_PATH"
    terraform() { return 0; }
    aws() { return 0; }
    final_topology_destroy "$adapter_root" || { echo "same-AZ destroy failed under controlled boundaries" >&2; exit 1; }
    [[ ! -e "$FINAL_SAME_AZ_KEY_PATH" ]] || { echo "same-AZ destroy retained its local private key" >&2; exit 1; }
    unset -f terraform aws
  fi
  echo "same-AZ adapter contract tests passed"
fi

if [[ "${1:-}" == three-region ]]; then
  adapter="$repo_root/deploy/ec2/final-topology-three-region.sh"
  [[ -f "$adapter" ]] || { echo "three-region adapter is missing" >&2; exit 1; }
  source "$adapter"
  adapter_root="$fixture/three-region-adapter"
  mkdir -p "$adapter_root/bundle"
  FINAL_REPO_ROOT="$repo_root" FINAL_NODE_COUNT=10 FINAL_EXPERIMENT_ID=adapter-test
  FINAL_BUNDLE_ROOT="$adapter_root/bundle"
  FINAL_ADMIN_CIDR=127.0.0.1/32 FINAL_AWS_PROFILE=default
  FINAL_BLOC_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:$(printf 'a%.0s' {1..64})"
  FINAL_MEMPOOL_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:$(printf 'b%.0s' {1..64})"
  final_three_region_prepare_files "$adapter_root" 10 || exit 1
  tfvars="$adapter_root/generated-public/terraform/campaign.auto.tfvars"
  grep -Fq 'node_count = 10' "$tfvars"
  grep -Fq 'primary_region = "us-east-1"' "$tfvars"
  grep -Fq 'secondary_region = "eu-west-1"' "$tfvars"
  grep -Fq 'tertiary_region = "eu-central-1"' "$tfvars"
  grep -Fq 'primary_availability_zone = "us-east-1a"' "$tfvars"
  grep -Fq 'secondary_availability_zone = "eu-west-1a"' "$tfvars"
  grep -Fq 'tertiary_availability_zone = "eu-central-1a"' "$tfvars"
  grep -Fq 'operator_instance_type = "t3.small"' "$tfvars"
  grep -Fq 'controller_instance_type = "t3.small"' "$tfvars"
  grep -Fq 'controller_root_volume_size = 16' "$tfvars"
  grep -Fq 'volume_size           = var.controller_root_volume_size' "$adapter_root/generated-public/terraform/main.tf"
  grep -Fq 'cpu_credits = "unlimited"' "$tfvars"
  grep -Fq 'arn:aws:ecr:us-east-1:123456789012:repository/bloc-node' "$tfvars"
  grep -Fq 'arn:aws:ecr:us-east-1:123456789012:repository/mempool-il' "$tfvars"
  [[ "$(grep -c '^resource "aws_vpc_peering_connection"' "$repo_root/deploy/ec2/terraform-three-region/main.tf")" -eq 3 ]]
  [[ "$(grep -c '^resource "aws_route"' "$repo_root/deploy/ec2/terraform-three-region/main.tf")" -eq 6 ]]

  inventory="$adapter_root/inventory.json"
  jq -n '{controller:{instance_type:"t3.small",region:"us-east-1",zone:"us-east-1a"},nodes:[range(0;10)|{id:.,instance_type:"t3.small",region:(["us-east-1","eu-west-1","eu-central-1"][.%3]),zone:"test-zone"}]}' >"$inventory"
  final_three_region_validate_inventory "$inventory" 10
  jq '.nodes[1].region="us-east-1"' "$inventory" >"$inventory.invalid"
  if final_three_region_validate_inventory "$inventory.invalid" 10; then
    echo "three-region inventory validator accepted invalid id-to-region placement" >&2
    exit 1
  fi
  c8i_root="$fixture/three-region-c8i-adapter"
  FINAL_OPERATOR_INSTANCE_TYPE=c8i.xlarge
  final_three_region_prepare_files "$c8i_root" 4 || exit 1
  grep -Fq 'operator_instance_type = "c8i.xlarge"' "$c8i_root/generated-public/terraform/campaign.auto.tfvars"
  [[ "$(grep -c 'dynamic "credit_specification"' "$c8i_root/generated-public/terraform/main.tf")" -eq 3 ]]
  jq -n '{controller:{instance_type:"t3.small",region:"us-east-1",zone:"us-east-1a"},nodes:[range(0;4)|{id:.,instance_type:"c8i.xlarge",region:(["us-east-1","eu-west-1","eu-central-1"][.%3]),zone:"test-zone"}]}' >"$c8i_root/inventory.json"
  final_three_region_validate_inventory "$c8i_root/inventory.json" 4
  if final_three_region_validate_inventory "$inventory" 10; then
    echo "c8i inventory validator accepted t3.small operators" >&2
    exit 1
  fi
  unset FINAL_OPERATOR_INSTANCE_TYPE
  [[ "$(final_topology_key_for_host '{"region":"us-east-1"}')" == "$FINAL_THREE_REGION_PRIMARY_KEY_PATH" ]]
  [[ "$(final_topology_key_for_host '{"region":"eu-west-1"}')" == "$FINAL_THREE_REGION_SECONDARY_KEY_PATH" ]]
  [[ "$(final_topology_key_for_host '{"region":"eu-central-1"}')" == "$FINAL_THREE_REGION_TERTIARY_KEY_PATH" ]]

  final_three_region_query_array() {
    local query="$1"
    shift
    if [[ "$query" == 'Reservations[].Instances[].InstanceId' && " $* " == *' --region eu-west-1 '* ]]; then
      printf '["i-eu-west-leftover"]\n'
    else
      printf '[]\n'
    fi
  }
  cleanup_record="$(final_three_region_region_cleanup eu-west-1 "$FINAL_THREE_REGION_SECONDARY_KEY_NAME")"
  jq -e '.query_succeeded == true and .instances == ["i-eu-west-leftover"] and .vpcs == [] and .peering_connections == []' <<<"$cleanup_record" >/dev/null
  if task6_selected cleanup-json-assembly; then
    final_three_region_query_array() { printf '[]\n'; }
    terraform() { return 0; }
    if ! final_topology_verify_absent "$adapter_root"; then
      echo "three-region cleanup could not assemble valid empty topology evidence" >&2
      exit 1
    fi
    jq -e '
      .regions["us-east-1"].query_succeeded == true and
      .regions["eu-west-1"].query_succeeded == true and
      .regions["eu-central-1"].query_succeeded == true and
      .iam.query_succeeded == true and
      .terraform_state == []
    ' "$adapter_root/cleanup-topology.json" >/dev/null
    unset -f terraform
  fi
  if task6_selected local-key-cleanup; then
    mkdir -p "$(dirname "$FINAL_THREE_REGION_PRIMARY_KEY_PATH")"
    printf 'temporary-us-key\n' >"$FINAL_THREE_REGION_PRIMARY_KEY_PATH"
    printf 'temporary-eu-west-key\n' >"$FINAL_THREE_REGION_SECONDARY_KEY_PATH"
    printf 'temporary-eu-central-key\n' >"$FINAL_THREE_REGION_TERTIARY_KEY_PATH"
    terraform() { return 0; }
    aws() { return 0; }
    final_topology_destroy "$adapter_root" || { echo "three-region destroy failed under controlled boundaries" >&2; exit 1; }
    for key_path in "$FINAL_THREE_REGION_PRIMARY_KEY_PATH" "$FINAL_THREE_REGION_SECONDARY_KEY_PATH" "$FINAL_THREE_REGION_TERTIARY_KEY_PATH"; do
      [[ ! -e "$key_path" ]] || { echo "three-region destroy retained local private key: $key_path" >&2; exit 1; }
    done
    unset -f terraform aws
  fi
  echo "three-region adapter contract tests passed"
fi

if [[ "${1:-}" == wide-region ]]; then
  adapter="$repo_root/deploy/ec2/final-topology-wide-region.sh"
  [[ -f "$adapter" ]] || { echo "wide-region adapter is missing" >&2; exit 1; }
  source "$adapter"
  adapter_root="$fixture/wide-region-adapter"
  mkdir -p "$adapter_root/bundle"
  FINAL_REPO_ROOT="$repo_root" FINAL_NODE_COUNT=10 FINAL_EXPERIMENT_ID=adapter-test
  FINAL_BUNDLE_ROOT="$adapter_root/bundle" FINAL_OPERATOR_INSTANCE_TYPE=c8i.2xlarge
  FINAL_ADMIN_CIDR=127.0.0.1/32 FINAL_AWS_PROFILE=default
  FINAL_BLOC_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:$(printf 'a%.0s' {1..64})"
  FINAL_MEMPOOL_IMAGE="123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:$(printf 'b%.0s' {1..64})"
  final_three_region_prepare_files "$adapter_root" 10 || exit 1
  tfvars="$adapter_root/generated-public/terraform/campaign.auto.tfvars"
  grep -Fq 'primary_region = "us-east-1"' "$tfvars"
  grep -Fq 'secondary_region = "eu-central-1"' "$tfvars"
  grep -Fq 'tertiary_region = "ap-northeast-1"' "$tfvars"
  grep -Fq 'secondary_availability_zone = "eu-central-1a"' "$tfvars"
  grep -Fq 'tertiary_availability_zone = "ap-northeast-1a"' "$tfvars"
  inventory="$adapter_root/inventory.json"
  jq -n '{controller:{instance_type:"t3.small",region:"us-east-1",zone:"us-east-1a"},nodes:[range(0;10)|{id:.,instance_type:"c8i.2xlarge",region:(["us-east-1","eu-central-1","ap-northeast-1"][.%3]),zone:"test-zone"}]}' >"$inventory"
  final_three_region_validate_inventory "$inventory" 10
  jq '.nodes[1].region="eu-west-1"' "$inventory" >"$inventory.invalid"
  if final_three_region_validate_inventory "$inventory.invalid" 10; then
    echo "wide-region inventory validator accepted eu-west-1" >&2
    exit 1
  fi
  [[ "$(final_topology_key_for_host '{"region":"eu-central-1"}')" == "$FINAL_THREE_REGION_SECONDARY_KEY_PATH" ]]
  [[ "$(final_topology_key_for_host '{"region":"ap-northeast-1"}')" == "$FINAL_THREE_REGION_TERTIARY_KEY_PATH" ]]
  region_calls="$adapter_root/aws.log"
  terraform() { return 0; }
  aws() { printf '%s\n' "$*" >>"$region_calls"; }
  final_topology_prepare "$adapter_root" 10
  final_topology_destroy "$adapter_root"
  final_topology_verify_absent "$adapter_root" || { echo "wide-region cleanup verification failed" >&2; exit 1; }
  unset -f terraform aws
  [[ "$FINAL_CLEANUP_REGIONS" == us-east-1,eu-central-1,ap-northeast-1 ]]
  jq -e '.regions | keys == ["ap-northeast-1","eu-central-1","us-east-1"]' "$adapter_root/cleanup-topology.json" >/dev/null
  if grep -Fq 'eu-west-1' "$region_calls"; then
    echo "wide-region lifecycle touched eu-west-1" >&2
    exit 1
  fi
  for action in create-key-pair delete-key-pair describe-instances; do
    [[ "$(grep "ec2 $action" "$region_calls" | grep -Eo -- '--region [a-z0-9-]+' | sort -u | wc -l)" -eq 3 ]] || {
      echo "wide-region $action did not cover three regions" >&2
      exit 1
    }
  done
  echo "wide-region adapter contract tests passed"
fi
