---
title: "InferencePool"
weight: 10
description: "Backend resource representing a pool of AI model server Pods and an optional Endpoint Picker extension."
---

{{< details title="Standard Channel (Opt-In AI) — v1" color="success" >}}
The `InferencePool` resource (`inference.networking.k8s.io/v1`) graduated to GA
`v1` in Gateway API Inference Extension and is part of the opt-in AI bundle in
Gateway API. For more information on release channels, refer to our
[versioning guide](/docs/concepts/versioning/).
{{< /details >}}

## Background

The **InferencePool** API defines a group of Pods (containers) dedicated to
serving AI models. Pods within an `InferencePool` share the same compute
configuration, accelerator type, base language model, and model server. This
abstraction simplifies the management of AI model serving resources, providing
a centralized point of administrative configuration for Inference Platform
Admins.

An `InferencePool` is typically paired with an Endpoint Picker (EPP) extension.
This extension tracks key metrics on each model server (such as KV-cache
utilization, queue length of pending requests, and active LoRA adapters) and
routes incoming inference requests to the optimal model server replica based on
those metrics. An EPP can only be associated with a single `InferencePool`,
though an [HTTPRoute](/reference/api-types/httproute/) may reference multiple
`InferencePool` resources in `backendRefs`.

Any Pod that joins an `InferencePool` paired with an EPP should support the
[model server protocol](https://github.com/kubernetes-sigs/gateway-api-inference-extension/tree/main/docs/proposals/003-model-server-protocol)
so the Endpoint Picker has adequate information to intelligently route requests.

Until Gateway API Inference Extension `v1.5.0`, the `InferencePool` field
`endpointPickerRef` was required. It is now optional, allowing usages of
`InferencePool` without user-managed Endpoint Picker deployments. Consult the
documentation of your Gateway implementation to check whether it supports
omitting `endpointPickerRef`.

## How to Configure an InferencePool

The full specification of `InferencePool` is defined in the
[API reference](/reference/api-spec/main/spec/#inferencepool).

In summary, `InferencePoolSpec` consists of four fields:

- `selector`: Specifies which Pods belong to this pool. The labels in this
  selector must match the labels applied to your model server Pods.
- `targetPorts`: Defines the port numbers (1–8 unique ports) that the Gateway
  routes to on model server Pods belonging to this pool.
- `appProtocol` (optional): Specifies the application protocol for target ports
  (`http` by default, or `kubernetes.io/h2c` for cleartext HTTP/2).
- `endpointPickerRef` (optional): References the Endpoint Picker (EPP) service
  that monitors key metrics from model servers within the `InferencePool` and
  makes routing decisions.

### Example Configuration

Here is an example `InferencePool` configuration:

```yaml
apiVersion: inference.networking.k8s.io/v1
kind: InferencePool
metadata:
  name: vllm-qwen3-32b
spec:
  selector:
    matchLabels:
      app: vllm-qwen3-32b
  targetPorts:
    - number: 8000
  endpointPickerRef:
    name: vllm-qwen3-32b-epp
    port:
      number: 9002
    failureMode: FailOpen
```

In this example:

- An `InferencePool` named `vllm-qwen3-32b` is created in the `default`
  namespace.
- It selects Pods that have the label `app: vllm-qwen3-32b`.
- Traffic routed to this `InferencePool` calls out to the EPP Service
  `vllm-qwen3-32b-epp` on port `9002` to make routing decisions. With
  `failureMode: FailOpen`, if the EPP fails to pick an endpoint or is
  unresponsive, the request is forwarded to an endpoint chosen by the Gateway.
- Traffic routed to this `InferencePool` is forwarded to port `8000` on the
  selected Pods.

## Overlap with Service

`InferencePool` has some overlap with Kubernetes `Service`:

| Capability | `InferencePool` | `Service` |
| --- | --- | --- |
| Select Pods by label | Yes, with `selector.matchLabels` | Yes, with `selector` |
| Ports | 1 to 8 `targetPorts`, each a separate endpoint | Multiple named `ports` |
| Protocols | `appProtocol`: `http` or `kubernetes.io/h2c` | TCP, UDP, or SCTP per port, with an optional `appProtocol` |
| Endpoint Picker extension | Yes, with `endpointPickerRef` | No |
| `ClusterIP`, `NodePort`, and `LoadBalancer` types | No | Yes |
| Session affinity | No | Yes |
| Cluster DNS name | No | Yes |

`InferencePool` is not intended to replace `Service`. It provides a specialized
backend abstraction tailored for managing and routing traffic to groups of AI
model servers, allowing Inference Platform Admins to focus on pool-level
management rather than low-level networking details.

## Next Steps

- See the [Inference Routing user guide](/guides/user-guides/ai/inference-routing/)
  for personas, concepts, and `HTTPRoute` integration examples.
- See the [InferencePool implementer's guide](/guides/implementers-guide/ai/inferencepool/)
  if you are building controller or data plane support for `InferencePool`.
