#!/usr/bin/env bash
set -Eeuo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
source "$repo_root/deploy/ec2/final-topology-three-region.sh"
fixture="$(mktemp -d "${TMPDIR:-/tmp}/bloc-three-region-apply.XXXXXX")"
trap 'rm -rf "$fixture"' EXIT
mkdir -p "$fixture/artifacts/generated-public/terraform"
FINAL_AWS_PROFILE=test
FINAL_NODE_COUNT=4
terraform_mode=apply-fails
calls="$fixture/calls"

terraform() {
  printf '%s\n' "$*" >>"$calls"
  case "$2" in
    init) return 0 ;;
    apply) [[ "$terraform_mode" != apply-fails ]] ;;
    output)
      if [[ "$terraform_mode" == empty-output ]]; then return 0; fi
      case "$4" in
        inventory) printf '%s\n' '{"controller":{},"nodes":[]}' ;;
        peering_connection_ids) printf '%s\n' '{"a":"a","b":"b","c":"c"}' ;;
      esac ;;
  esac
}

final_three_region_validate_inventory() { return 0; }

if final_topology_apply "$fixture/artifacts"; then
  echo 'topology apply accepted a failed Terraform apply' >&2
  exit 1
fi
if grep -q ' output ' "$calls"; then
  echo 'topology apply queried outputs after a failed Terraform apply' >&2
  exit 1
fi

terraform_mode=empty-output
: >"$calls"
if final_topology_apply "$fixture/artifacts"; then
  echo 'topology apply accepted empty Terraform outputs' >&2
  exit 1
fi

echo 'three-region topology apply failure tests passed'
