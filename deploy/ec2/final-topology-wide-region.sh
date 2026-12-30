#!/usr/bin/env bash

# Same lifecycle as the European layout, with Frankfurt and Tokyo instead of
# Ireland and Frankfurt.
source "$(dirname "${BASH_SOURCE[0]}")/final-topology-three-region.sh"
FINAL_THREE_REGION_SECONDARY=eu-central-1
FINAL_THREE_REGION_TERTIARY=ap-northeast-1
