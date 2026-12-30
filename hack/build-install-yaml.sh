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

append_manifest() {
    local output_file="$1"
    local file="$2"

    echo "---" >> "${output_file}"
    echo "#" >> "${output_file}"
    echo "# ${file}" >> "${output_file}"
    echo "#" >> "${output_file}"
    cat "${file}" >> "${output_file}"
}

build_bundle() {
    local output_file="$1"
    local header="$2"
    local base_dir="$3"
    local overlay_dir="${4:-}"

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

    for file in "${base_dir}"/*.yaml
    do
        [[ -f "${file}" ]] || continue
        local filename="${file##*/}"
        if [[ "${filename}" == "kustomization.yaml" ]]; then
            continue
        fi
        if [[ -n "${overlay_dir}" && -f "${overlay_dir}/${filename}" ]]; then
            append_manifest "${output_file}" "${overlay_dir}/${filename}"
        else
            append_manifest "${output_file}" "${file}"
        fi
    done

    if [[ -n "${overlay_dir}" ]]; then
        for file in "${overlay_dir}"/*.yaml
        do
            [[ -f "${file}" ]] || continue
            local filename="${file##*/}"
            if [[ "${filename}" == "kustomization.yaml" || -f "${base_dir}/${filename}" ]]; then
                continue
            fi
            append_manifest "${output_file}" "${file}"
        done
    fi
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
        build_bundle "${ai_out}" "Gateway API ${CHANNEL^} channel install (with AI APIs)" "config/crd/${CHANNEL}" "config/crd/${CHANNEL}-with-ai"
        GENERATED_FILES+=("${ai_out}")
    fi
done

echo "Generated:" "${GENERATED_FILES[@]}"
