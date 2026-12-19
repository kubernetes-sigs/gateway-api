#!/usr/bin/env python3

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

"""Checks hack/render-bundle.sh against hack/build-install-yaml.sh.

  1. each channel renders the same objects as release/<channel>-install.yaml
     (compared per object: helm orders objects by kind and drops comments)
  2. safeUpgrades=false removes exactly the policy and its binding
  3. ai=true adds exactly the AI manifests (tested on a throwaway copy of
     config/crd) and fails with a clear error when there are none
  4. bad values are rejected
"""

import os
import re
import shutil
import subprocess
import sys
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CRD_DIR = os.path.join(ROOT, "config", "crd")
CHANNELS = ("standard", "experimental")
FAKE_AI_CRD = "kind: CustomResourceDefinition\nmetadata:\n  name: inferencepools.inference.networking.k8s.io\n"


def fail(msg):
    sys.exit(f"FAIL: {msg}")


def render(crd_dir, *settings):
    cmd = [os.path.join(ROOT, "hack", "render-bundle.sh")]
    for s in settings:
        cmd += ["--set", s]
    return subprocess.run(cmd, capture_output=True, text=True, env=dict(os.environ, CRD_DIR=crd_dir))


def objects(text):
    """Maps (kind, name) -> manifest text without comments or blank lines."""
    objs = {}
    for doc in re.split(r"^---$", text, flags=re.M):
        lines = [l.rstrip() for l in doc.splitlines() if l.strip() and not l.startswith("#")]
        if not lines:
            continue
        body = "\n".join(lines) + "\n"
        kind = re.search(r"^kind: (\S+)", body, re.M).group(1)
        name = re.search(r"^metadata:\n(?:  .*\n)*?  name: (\S+)", body, re.M).group(1)
        if (kind, name) in objs:
            fail(f"duplicate object {kind}/{name}")
        objs[(kind, name)] = body
    return objs


def rendered(crd_dir, *settings):
    r = render(crd_dir, *settings)
    if r.returncode != 0:
        fail(f"render {settings} exited {r.returncode}: {r.stderr.strip()}")
    return objects(r.stdout)


def run():
    subprocess.run(
        ["bash", os.path.join(ROOT, "hack", "build-install-yaml.sh")],
        check=True, cwd=ROOT, stdout=subprocess.DEVNULL,
    )

    for channel in CHANNELS:
        with open(os.path.join(ROOT, "release", f"{channel}-install.yaml"), encoding="utf-8") as fh:
            want = objects(fh.read())
        got = rendered(CRD_DIR, f"channel={channel}")
        if want != got:
            fail(
                f"{channel}: differs from build-install-yaml.sh "
                f"(only in script: {sorted(set(want) - set(got))}, only in helm: {sorted(set(got) - set(want))}, "
                f"content differs: {sorted(k for k in set(want) & set(got) if want[k] != got[k])})"
            )
        without = rendered(CRD_DIR, f"channel={channel}", "safeUpgrades=false")
        vap = {k for k in got if k[0].startswith("ValidatingAdmissionPolicy")}
        if not vap or set(got) - set(without) != vap or set(without) - set(got):
            fail(f"{channel}: safeUpgrades=false should remove exactly the policy and its binding")
        print(f"{channel}: {len(got)} objects match build-install-yaml.sh; safeUpgrades=false removes only the policy")

    with tempfile.TemporaryDirectory() as tmp:
        fx = os.path.join(tmp, "crd")
        shutil.copytree(CRD_DIR, fx)
        for channel in CHANNELS:
            path = os.path.join(fx, channel, "inference.networking.k8s.io_inferencepools.yaml")
            if os.path.exists(path):
                os.remove(path)
            off = rendered(fx, f"channel={channel}", "ai=false")
            with open(path, "w", encoding="utf-8") as fh:
                fh.write(FAKE_AI_CRD)
            on = rendered(fx, f"channel={channel}", "ai=true")
            added = {("CustomResourceDefinition", "inferencepools.inference.networking.k8s.io")}
            if set(on) - set(off) != added or set(off) - set(on):
                fail(f"{channel}: ai=true should add exactly the AI manifest")
            print(f"{channel}: ai=true adds exactly the AI manifest")

    with tempfile.TemporaryDirectory() as tmp:
        bare = os.path.join(tmp, "crd")
        shutil.copytree(CRD_DIR, bare)
        for channel in CHANNELS:
            for n in os.listdir(os.path.join(bare, channel)):
                if n.startswith("inference"):
                    os.remove(os.path.join(bare, channel, n))
            r = render(bare, f"channel={channel}", "ai=true")
            if r.returncode == 0 or "no AI manifests" not in r.stderr:
                fail(f"{channel}: ai=true with no AI manifests must fail with a clear error")
            print(f"{channel}: ai=true with no AI manifests fails loudly")

    ai_name = ("CustomResourceDefinition", "inferencepools.inference.networking.k8s.io")
    for channel in CHANNELS:
        if any(n.startswith("inference") for n in os.listdir(os.path.join(CRD_DIR, channel))):
            base = rendered(CRD_DIR, f"channel={channel}")
            with_ai = rendered(CRD_DIR, f"channel={channel}", "ai=true")
            if set(base) - set(with_ai) or set(with_ai) - set(base) != {ai_name}:
                fail(f"{channel}: ai=true on the generated manifests should add exactly InferencePool")
            print(f"{channel}: ai=true on generated manifests adds exactly InferencePool")

    for bad in ("channel=bogus", "aii=true", "ai=maybe"):
        if render(CRD_DIR, bad).returncode == 0:
            fail(f"--set {bad} should be rejected")
    print("bad values are rejected")


def main():
    # build-install-yaml.sh writes release/, which yamllint does not ignore.
    release = os.path.join(ROOT, "release")
    existed = os.path.exists(release)
    try:
        run()
    finally:
        if not existed:
            shutil.rmtree(release, ignore_errors=True)


if __name__ == "__main__":
    main()
