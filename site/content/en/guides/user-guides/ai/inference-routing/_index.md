---
title: "Inference Routing"
linkTitle: "Inference Routing"
weight: 10
description: "Route AI inference traffic to model server pools with InferencePool and HTTPRoute."
---

## Overview

Gateway API supports model-aware routing for self-hosted generative AI
workloads on Kubernetes through the
[InferencePool](/reference/api-types/ai/inferencepool/) resource
(`inference.networking.k8s.io/v1`).

By pairing `InferencePool` with Envoy's
[External Processing Protocol](https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/ext_proc_filter)
(`ext_proc`), any compatible Gateway API implementation can call out to an
Endpoint Picker (EPP) extension to make model- and load-aware routing decisions
for inference traffic — such as routing OpenAI-compatible chat completion
requests to the model server replica with the best KV-cache locality or
shortest queue depth.

```mermaid
flowchart LR
    route["HTTPRoute"] -- "parentRefs" --> gateway["Gateway"]
    route -- "backendRefs" --> pool["InferencePool"]
```

Within the Gateway API resource model, `InferencePool` acts as a backend target
referenced by an [HTTPRoute](/reference/api-types/httproute/), similar to a
Kubernetes `Service` but tailored for groups of AI model server Pods.

## Roles and Personas

In addition to the core
[Gateway API Roles and Personas](/docs/concepts/roles-and-personas/), inference
routing introduces two specialized personas:

- **Inference Platform Admin**: Creates and manages the infrastructure required
  to run AI model serving workloads — including accelerator hardware, model
  servers, base models, `InferencePool` resources, resource allocation, and
  Gateway configuration.
- **Inference Workload Owner**: Owns and manages generative AI workloads
  running on top of that infrastructure, including traffic priorities,
  fine-tunes (such as LoRA adapters), system prompts, prompt caching, and
  adapter rollouts.

## Routing HTTP Traffic to an InferencePool

To route inference traffic through a Gateway, create an `InferencePool`
selecting your model server Pods and reference it in an `HTTPRoute`
`backendRef`:

```yaml
apiVersion: inference.networking.k8s.io/v1
kind: InferencePool
metadata:
  name: vllm-llama3-8b-instruct
spec:
  targetPorts:
    - number: 8000
  selector:
    matchLabels:
      app: vllm-llama3-8b-instruct
  endpointPickerRef:
    name: vllm-llama3-8b-instruct-epp
    port:
      number: 9002
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: llm-route
spec:
  parentRefs:
    - name: my-gateway
  rules:
    - backendRefs:
        - group: inference.networking.k8s.io
          kind: InferencePool
          name: vllm-llama3-8b-instruct
```

In this configuration:

1. The `InferencePool` groups Pods matching `app: vllm-llama3-8b-instruct` on
   target port `8000` and associates them with the Endpoint Picker Service
   `vllm-llama3-8b-instruct-epp` on port `9002`.
2. The `HTTPRoute` attaches to `my-gateway` and forwards matching requests to
   the `InferencePool` backend (`group: inference.networking.k8s.io`,
   `kind: InferencePool`).

## Production Runtimes

Gateway API defines the vendor-neutral `InferencePool` API, conformance suite,
and documentation rather than a default production Endpoint Picker runtime.
Reference production EPP implementations, schedulers, and benchmarks are
maintained separately by the ecosystem (for example, in
[llm-d-router](https://github.com/llm-d/llm-d-router)).

## Next Steps

- Review the [InferencePool API type reference](/reference/api-types/ai/inferencepool/)
  and [API specification](/reference/api-spec/main/spec/#inferencepool).
- See the [InferencePool implementer's guide](/guides/implementers-guide/ai/inferencepool/)
  for Gateway controller and data plane implementation details.
