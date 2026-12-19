#!/usr/bin/env bash

# Copyright The Kubernetes Authors.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

# Renders an install bundle from the generated manifests in config/crd.
# Helm can only read files inside a chart, so this copies hack/helm-bundles and
# config/crd/<channel>/ into a temporary directory first. Extra arguments go to
# `helm template`:
#
#   hack/render-bundle.sh --set channel=experimental --set safeUpgrades=false
#
# Environment: HELM (helm binary, default "helm"), CRD_DIR (default config/crd).

set -o errexit
set -o nounset
set -o pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
HELM=${HELM:-helm}
CRD_DIR=${CRD_DIR:-${ROOT}/config/crd}

WORK=$(mktemp -d)
trap 'rm -rf "${WORK}"' EXIT

cp -r "${ROOT}/hack/helm-bundles/." "${WORK}/"
for channel in standard experimental; do
    cp -r "${CRD_DIR}/${channel}" "${WORK}/${channel}"
done

"${HELM}" template gateway-api "${WORK}" "$@"
