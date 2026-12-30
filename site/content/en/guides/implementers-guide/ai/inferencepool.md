---
title: "Implementing InferencePool"
linkTitle: "InferencePool"
weight: 10
description: "Guidance for Gateway API controller and data plane developers implementing InferencePool support."
---

This guide is intended for developers implementing support for the
[InferencePool](/reference/api-types/ai/inferencepool/) custom resource within
a Gateway API controller or data plane. It outlines how `InferencePool` fits
into the existing resource model, discusses implementation options, explains
how to interact with Endpoint Picker extensions, and provides testing guidance.

## InferencePool as a Gateway Backend

Before diving into implementation details, here is how `InferencePool` fits
into the Gateway API resource model:

```mermaid
flowchart LR
    route["HTTPRoute"] -- "parentRefs" --> gateway["Gateway"]
    route -- "backendRefs" --> pool["InferencePool"]
```

`InferencePool` represents a set of inference-focused Pods and an optional
routing extension used to select endpoints among them. Within Gateway API,
`InferencePool` acts as a backend target alongside Kubernetes `Service`.
Instead of targeting a `Service`, an `HTTPRoute` can route traffic to an
`InferencePool`, enabling model-aware routing to the underlying model server
Pods using signals from the Endpoint Picker.

Here is an example of routing traffic to an `InferencePool` using an
`HTTPRoute`:

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: llm-route
spec:
  parentRefs:
    - group: gateway.networking.k8s.io
      kind: Gateway
      name: inference-gateway
  rules:
    - backendRefs:
        - group: inference.networking.k8s.io
          kind: InferencePool
          name: base-model
      matches:
        - path:
            type: PathPrefix
            value: /
```

`rules.backendRefs` specifies which `InferencePool` receives forwarded traffic
when the path matches the corresponding prefix. This mirrors targeting a
Kubernetes `Service`, while providing an abstraction over model server Pods
that lets the controller apply inference-specific routing strategies.

## Building the Gateway Controller

Implementing a Gateway controller that supports `InferencePool` involves two
main steps:

1. Tracking the endpoints for `InferencePool` backends.
2. Calling out to an extension (when `endpointPickerRef` is configured) to make
   intelligent routing decisions.

### Endpoint Tracking

Consider an `InferencePool` like this:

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
```

There are two main options for handling `InferencePool` endpoints in your
controller.

#### Option 1: Shadow Service Creation

If your Gateway controller already handles `Service` backends, you can create a
headless `Service` that mirrors the endpoints defined by the `InferencePool`:

```yaml
apiVersion: v1
kind: Service
metadata:
  name: vllm-qwen3-32b-shadow-service
spec:
  ports:
    - port: 54321
      protocol: TCP
      targetPort: 8000
  selector:
    app: vllm-qwen3-32b
  type: ClusterIP
  clusterIP: None
```

The Gateway controller then treats this shadow `Service` like any other backend
service. This approach reuses existing service discovery, health check
infrastructure, and load balancing mechanisms, at the cost of managing extra
`Service` objects, which may add reconciliation latency.

#### Option 2: Tracking InferencePool Endpoints Separately

Alternatively, your controller can select and monitor Pods belonging to the
`InferencePool` directly. In the example above, the controller watches Pods
matching `app: vllm-qwen3-32b`, collects their IP and port endpoints, and tracks
their readiness and health directly. This lets you tailor endpoint tracking and
routing logic specifically to `InferencePool` workloads without creating
intermediate `Service` resources.

### Callout Extension

The Endpoint Picker (EPP) is responsible for making model-aware routing
decisions. The interaction between the proxy and the EPP uses the Envoy
[external processing service protocol](https://www.envoyproxy.io/docs/envoy/latest/api-v3/service/ext_proc/v3/external_processor.proto).

As an implementer, you have two main choices for the EPP component:

1. **Implement your own EPP**: Build a custom external processing service
   implementing the
   [Endpoint Picker Protocol specification][epp-protocol].
2. **Use an external or third-party EPP**: Integrate with a production-ready,
   protocol-compliant endpoint picker or scheduler provided by your platform or
   the open-source community (such as
   [llm-d-router](https://github.com/llm-d/llm-d-router)).

{{% alert title="Note" color="primary" %}}
Gateway API publishes a minimal conformance test stub, **epp-basic**, in
[gateway-api-conformance-images/epp-basic](https://github.com/kubernetes-sigs/gateway-api-conformance-images/tree/main/epp-basic)
(`registry.k8s.io/gateway-api/conformance/epp-basic`). It is intended only for
conformance testing and is not recommended for production environments where
high performance and advanced scheduling are required.
{{% /alert %}}

For details on the interface between the proxy and EPP, see the
[Endpoint Picker Protocol specification][epp-protocol]
and the [Implementing a Compatible Data Plane](#implementing-a-compatible-data-plane)
section below.

#### How to Call Out to EPP

For each HTTP request, the proxy MAY communicate the subset of endpoints the
EPP MUST pick from by setting the `x-gateway-destination-endpoint-subset` key
in the filter metadata field of the `ext_proc` request, under the
`envoy.lb.subset_hint` metadata namespace by default. If this key is set, the
EPP MUST select from this endpoint list; if the list is empty or no endpoints
are eligible, it MUST return an `ImmediateResponse` with a `503` status code.
If the key is not set, the EPP selects from the endpoints defined by the
`InferencePool` selector.

#### Response from the Extension

The EPP communicates the chosen endpoint to the proxy via both the
`x-gateway-destination-endpoint` HTTP header and the `dynamic_metadata` field
of the `ext_proc` response (under the `envoy.lb` metadata namespace by
default), and both values must match. Fallback endpoints for
retries are supplied as a comma-separated ordered list (`<ip:port>,<ip:port>,...`)
in `x-gateway-destination-endpoint`. If the EPP cannot select an endpoint, it
returns an `ImmediateResponse` with a `503` status code when no endpoints are
ready, or `429` when the request should be dropped under load.

### Implementing a Compatible Data Plane

To conform with the `InferencePool` API, Gateway data planes must implement the
[Endpoint Picker Protocol][epp-protocol].

At a high level, the protocol exchanges metadata key/value pairs between the
data plane and the EPP containing endpoint selection information:

- From extension to data plane: the metadata contains the selected endpoints.
- From data plane to extension: the metadata contains an optional subset of
  endpoints to pick from on requests, and the endpoint that served the request
  on responses.

The key requirements for implementing the Endpoint Picker Protocol are:

- Relies on the
  [ext_proc (External Processing)](https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_filters/ext_proc_filter)
  protocol as the foundation for exchanging HTTP stream payloads and metadata
  across HTTP lifecycle events:
  - Uses gRPC bidirectional streaming as the transport protocol.
  - Supports both buffered and streaming payload processing modes.
  - Supports structured metadata passed on requests and responses at each
    processing stage.
- Exchanges endpoint selection data between proxy and extension servers as
  metadata — via HTTP headers and structured `ext_proc` message fields — using
  well-defined names and values:
  - `x-gateway-destination-endpoint`: Informs the proxy of the selected primary
    endpoint along with fallback endpoints for retries. Sent by the extension
    service to the data plane as
    [ProcessingResponse](https://github.com/envoyproxy/envoy/blob/v1.34.2/api/envoy/service/ext_proc/v3/external_processor.proto)
    metadata under the `envoy.lb` namespace during HTTP request stage events.
  - `x-gateway-destination-endpoint-subset` (optional): Contains the subset of
    endpoints the extension should pick from. Sent by the data plane to the
    extension service as
    [ProcessingRequest](https://github.com/envoyproxy/envoy/blob/v1.34.2/api/envoy/service/ext_proc/v3/external_processor.proto)
    metadata under the `envoy.lb.subset_hint` namespace during HTTP request
    stage events.
  - `x-gateway-destination-endpoint-served`: Reports the endpoint that served
    the terminal HTTP response back to the extension service via
    `ProcessingRequest.metadata_context` under the `envoy.lb` namespace.

#### External Processing Protocol

`ext_proc` is a mature protocol implemented by Envoy to communicate with
external processing services and has been adopted across several use cases:

- [Google Cloud Load Balancer and CDN Service Extensions](https://docs.cloud.google.com/service-extensions/docs/overview):
  Supports generic service callouts beyond AI serving (for example, mutating
  cache keys).
- [Alibaba Cloud](https://www.alibabacloud.com/help/en/asm/sidecar/use-envoy-external-processing-for-custom-processing-of-requests)
- Generative AI serving:
  - [AIBrix](https://github.com/vllm-project/aibrix):
    Enables inference-optimized routing for Gateways in ByteDance's inference
    infrastructure.
  - [Agent Router](https://theagentrouter.ai/docs/concepts/architecture/data-plane/)
    (formerly Envoy AI Gateway):
    Enables AI model-based routing, request transformations, and upstream
    authentication.
- [Atlassian Guard](https://www.atlassian.com/software/guard)

Supporting this broad range of extension capabilities requires hooks into all
HTTP stream (request and response) lifecycle events as well as headers,
trailers, and payloads. Configurable buffering and streaming modes allow
`ext_proc` to fit across varied deployment scenarios and network topologies.

#### Open Source Implementations

Several implementations can be used as references:

- A full C++ [reference implementation](https://github.com/envoyproxy/envoy/tree/main/source/extensions/filters/http/ext_proc)
  in the Envoy repository.
- A non-Envoy Rust implementation in
  [agentgateway](https://github.com/agentgateway/agentgateway/blob/v1.0.0/crates/agentgateway/src/http/ext_proc.rs).

#### Portable Implementation

A portable WASM module implementing `ext_proc` can be built on the
[Proxy-Wasm ABI](https://github.com/proxy-wasm/spec), supported by hosts such
as Envoy, NGINX, and Apache Traffic Server. This allows sharing a common
implementation until native support is available or as a long-term option.

One trade-off is that Proxy-Wasm becomes a dependency that may need to track
`ext_proc` changes, though the Proxy-Wasm ABI already covers most `ext_proc`
requirements. Kuadrant's
[WASM Shim](https://github.com/Kuadrant/wasm-shim/tree/main) follows a similar
pattern for External Authorization and Rate Limiting APIs.

## Managing InferencePool Status

### Ownership Model

`InferencePool` follows a **shared ownership model**, similar to Kubernetes
Services. Multiple controllers may manage the same `InferencePool`
concurrently. Implementations:

- **MUST NOT** use labels, `ownerReferences`, or other mechanisms to claim
  exclusive ownership of an `InferencePool`.
- **SHOULD** assume that other controllers may also be reconciling the same
  `InferencePool`.

Just as a Kubernetes `Service` can be referenced by multiple Routes from
different controllers, the same `InferencePool` may be referenced as a
`backendRef` by multiple `HTTPRoute` resources attached to Gateways managed by
different implementations. Each controller independently tracks its
relationship to the `InferencePool` through its own status entry.

### Status Management

`InferencePool` status supports multiple parents (up to 32, consistent with the
[Gateway API RouteStatus convention](/reference/api-spec/main/spec/#routestatus)),
allowing each Gateway implementation to report its own status independently:

```yaml
status:
  parents:
    - parentRef:
        group: gateway.networking.k8s.io
        kind: Gateway
        name: my-gateway
      conditions:
        - type: Accepted
          status: "True"
```

Key guidelines:

- **Parent should be the Gateway**, not the Route. A single Route may attach to
  multiple Gateways, so the `Gateway` serves as the unique identifier per
  implementation.
- Each controller **SHOULD** manage only its own status entry (matched by its
  `Gateway` reference) and **MUST NOT** modify entries belonging to other
  controllers.
- When a `Gateway` is no longer associated with the `InferencePool`, the
  controller **SHOULD** remove its corresponding status entry.

## Testing Tips

Here are practical tips for testing your controller end-to-end:

- **Focus on key scenarios**: Cover creating, updating, and deleting
  `InferencePool` resources, as well as `HTTPRoute` rules targeting
  `InferencePool` backends.
- **Verify routing behaviors**: Exercise multi-replica and header/metadata
  routing scenarios to verify requests reach the expected model server Pods.
- **Test error handling and failover**: Verify failure modes (`FailOpen` vs.
  `FailClose`), missing or unready endpoints, and Pod rollouts behind both the
  EPP and the `InferencePool` to confirm traffic recovers cleanly.
- **Use conformance test stubs**: You can pair
  [epp-basic](https://github.com/kubernetes-sigs/gateway-api-conformance-images/tree/main/epp-basic)
  with a lightweight mock backend such as
  [echo-basic](https://github.com/kubernetes-sigs/gateway-api-conformance-images/tree/main/echo-basic)
  to verify end-to-end routing behavior without running full LLM model servers.
- **Benchmark latency**: Run end-to-end benchmarks to ensure your inference
  gateway meets target callout and forwarding latencies.

### Conformance Tests

See the [Gateway API Conformance Overview](/docs/conformance/) for general
conformance runner setup. Migration of the `InferencePool` conformance test
suite into Gateway API is tracked in
[#5552](https://github.com/kubernetes-sigs/gateway-api/issues/5552).

[epp-protocol]: https://github.com/kubernetes-sigs/gateway-api-inference-extension/tree/main/docs/proposals/004-endpoint-picker-protocol
