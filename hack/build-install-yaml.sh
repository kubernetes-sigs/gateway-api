#!/usr/bin/env bash

# Copyright 2022 The Kubernetes Authors.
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

set -o errexit
set -o nounset
set -o pipefail

CHANNELS=(standard experimental)
INCLUDE_AI=true

if [ "${1:-}" == "--experimental-only" ]; then
    CHANNELS=(experimental)
    INCLUDE_AI=false
    shift
fi

readonly YEAR=$(date +"%Y")

mkdir -p release/

build_bundle() {
    local output_file="$1"
    local header="$2"
    shift 2

    # Make clean files with boilerplate
    cat hack/boilerplate/boilerplate.sh.txt > "${output_file}"

    if [[ "$OSTYPE" == "linux-gnu"* ]]; then
        sed -i "s/YEAR/${YEAR}/g" "${output_file}"
    elif [[ "$OSTYPE" == "darwin"* ]]; then
        sed -i '' "s/YEAR/${YEAR}/g" "${output_file}"
    else
        echo "Unsupported OS"
        exit 1
    fi

    cat << EOF >> "${output_file}"
#
# ${header}
#
EOF

    for dir in "$@"; do
        for file in "${dir}"/*.yaml
        do
            if [[ "${file##*/}" == "kustomization.yaml" ]]; then
                continue
            fi
            echo "---" >> "${output_file}"
            echo "#" >> "${output_file}"
            echo "# $file" >> "${output_file}"
            echo "#" >> "${output_file}"
            cat "$file" >> "${output_file}"
        done
    done
}

GENERATED_FILES=()

for CHANNEL in "${CHANNELS[@]}"; do
    echo "${CHANNEL}"
    out="release/${CHANNEL}-install.yaml"
    build_bundle "${out}" "Gateway API ${CHANNEL^} channel install" "config/crd/${CHANNEL}"
    GENERATED_FILES+=("${out}")

    if [[ "${INCLUDE_AI}" == "true" ]]; then
        echo "${CHANNEL}-with-ai"
        ai_out="release/${CHANNEL}-install-with-ai.yaml"
        build_bundle "${ai_out}" "Gateway API ${CHANNEL^} channel install (with AI APIs)" "config/crd/${CHANNEL}" "config/crd/ai"
        GENERATED_FILES+=("${ai_out}")
    fi
done

echo "Generated:" "${GENERATED_FILES[@]}"
