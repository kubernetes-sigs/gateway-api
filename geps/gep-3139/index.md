# GEP-3139: GRPCRoute Timeouts

* Issue: [#3139](https://github.com/kubernetes-sigs/gateway-api/issues/3139)
* Status: Provisional 

(See status definitions [here](/geps/overview/#gep-states).)

## TL;DR

Similar to the HTTPRoute Timeouts ([GEP #1742](https://gateway-api.sigs.k8s.io/geps/gep-1742/)), the goal of this GEP is to create a design for implementing GRPCRoute Timeouts

## Goals
With HTTPRoute allowing timeouts, it makes sense to outline timeouts for GRPCRoute. Below is a good starting point for the API of GRPCRoute timeouts: 

- Set a maximum total duration for an RPC on a GRPCRoute rule, for all RPC types (unary, client streaming, server streaming and bidirectional streaming)
- Let `0s` mean the route adds no limit
- Define the timeout with gRPC's own semantics: a total deadline, not an idle timeout, ending in `DEADLINE_EXCEEDED`
- Honor the client's `grpc-timeout` deadline, combining it with any route timeout

## Non-Goals

Define the overall structure of handling streaming for other routes. For example, we should look into streaming for HTTP, and update GEP 1742 as well.

## Introduction

In order to stay [aligned with gRPC](https://grpc.io/docs/what-is-grpc/core-concepts/#deadlines), we define a timeout as the maximum duration for the peer to respond to a gRPC request. This timeout is relative to when the client application initiates the RPC or, in the case of a proxy, when the proxy first receives the stream. If the stream has not entered the closed state this long after the timer has started, the RPC MUST be terminated with gRPC status 4 (`DEADLINE_EXCEEDED`).

This GEP intends to define timeout semantics that we can build into the Gateway API for GRPCRoute.

gRPC has the following 4 cases:
- Unary (single req, single res)
- Client Stream (Client sends a stream of messages, server replies with a res)
- Server Stream (Client sends a single req, Server replies with a stream)
- Bidirectional Streaming

Read the [gRPC docs on more details](https://grpc.io/docs/what-is-grpc/core-concepts/#rpc-life-cycle)

### gRPC with Proxy
Currently, Gateway API implementations utilize a proxy (different proxies are listed in [GEP 1742](https://gateway-api.sigs.k8s.io/geps/gep-1742/#background-on-implementations)). Implementations rely on either Envoy, Nginx, F5 BigIP, Pipy, HAProxy, Litespeed, or Traefik as their proxy.

Below is a (generic) sequence diagram of gRPC timeouts from a client (outside the cluster), to the gateway (a proxy implementation), then to a service over an HTTP/2 connection:

```mermaid
sequenceDiagram
  
    participant C as Client
    participant P as Proxy
    participant U as Upstream
    C-->P: connection

    P-->U: connection
    C->>P: Request Message (stream 1)

    Note over C,P: Repeated for n streams
    P->>U: Request Message (stream 1)
    U->>P: Response Message (stream 1)
    Note over P,U: Repeated for n streams
    P->>C: Response Message (stream 1)
    Note right of P: Repeat if connection sharing
    U-->C: Connection closed if terminated
```
Multiple streams share the same connection, and depending on if a unary request/response or a stream request/response is sent, the flow of messages may be independent of each other. 
Note that streams do not have to execute in order. The Proxy or Upstream can choose to send back its initial metadata _or_ wait for the client to start streaming messages. 

### gRPC without Proxy
Below is a high level sequence diagram of a HTTP/2 stream connection that occurs between a client and upstream (no proxy):

```mermaid
sequenceDiagram
    Client -->Upstream: connection 
    Client->>Upstream: Request Message (stream 1) 
    Note over Client,Upstream: Repeated for n streams 
    Upstream->>Client: Response Message 
    Note over Client,Upstream: Repeated for n streams
    Upstream-->Client: connection closed if terminated 
```
Note that streams do not have to execute in order. The Upstream can choose to send back its initial metadata _or_ wait for the client to start streaming messages. 

Some differences from HTTPRoute timeouts:

Noted by [@gnossen](https://github.com/kubernetes-sigs/gateway-api/discussions/3103#discussioncomment-9732739), the semantics should be "timeout from when the first request message is started" (not when the first request is finished).

HTTPRoute's `request` timeout lets an implementation start the clock after it has received the whole request stream. `maxStreamDuration` does not. The clock starts when the client begins the RPC, or when the proxy first receives the stream, so a long request stream counts against the deadline.

Nginx uses [grpc_<>_timeout](https://nginx.org/en/docs/http/ngx_http_grpc_module.html) is used to configure of gRPC timeouts, which occurs between the proxy and upstream (`grpc_connect_timeout,grpc_send_timeout, grpc_read_timeout`)

## API

The proxy implementations for the dataplane for the majority have some way to configure gRPC timeouts.

### Timeout Values

Timeout values are of type [Duration](https://gateway-api.sigs.k8s.io/geps/gep-2257/). A non-zero value must be at least 1ms. `0s` means the route adds no limit, and a client's `grpc-timeout` header still applies.

`timeouts.maxStreamDuration`

The maximum total duration of an RPC, from when the client starts it (or, with a proxy, when the proxy first receives the stream) until the stream closes. It applies to all RPC types and is not an idle timeout. When it expires, the RPC is terminated with gRPC status 4 (`DEADLINE_EXCEEDED`). This field is optional.

#### Interaction with the `grpc-timeout` header

A client can set its own deadline with the [`grpc-timeout` request header](https://github.com/grpc/grpc/blob/master/doc/PROTOCOL-HTTP2.md#requests). If both the header and `maxStreamDuration` are set, the lower of the two wins. With no route timeout, the header alone decides:

| `grpc-timeout` header | `maxStreamDuration` | Effective deadline |
|---|---|---|
| absent | unset | none added by the route |
| present | unset | the header value |
| absent | set, non-zero | `maxStreamDuration` |
| present | set, non-zero | the lower of the two values |
| absent | `0s` | none (the route adds no limit) |
| present | `0s` | the header value |

With no route timeout, an implementation MUST honor the client's `grpc-timeout` deadline. An implementation MAY apply a documented default limit only when neither the header nor `maxStreamDuration` is set. It MUST NOT cut off an RPC before the deadline the header carries.

Implementations forward `grpc-timeout` to the backend unchanged. Whether it may be rewritten is an [open question](#open-questions).

GRPCRoute has no retry configuration yet. If an implementation retries an RPC anyway, `maxStreamDuration` still covers the whole RPC, all attempts included. HTTPRoute's `request` timeout works the same way ([GEP-1742](https://gateway-api.sigs.k8s.io/geps/gep-1742/), [GEP-1731](https://gateway-api.sigs.k8s.io/geps/gep-1731/)). Per-attempt timeouts are out of scope.

#### Data planes without a gateway

Where the gRPC library is itself the data plane (for example proxyless gRPC), the same semantics apply. An implementation that can't honor `maxStreamDuration` must not silently ignore it. How it should report that is still to be decided.

```go
type GRPCRouteRule struct {
    // Timeouts defines the timeouts that can be configured for a gRPC request.
    //
    // Support: Extended
    //
    // +optional
    // <gateway:experimental>
    Timeouts *GRPCRouteTimeouts `json:"timeouts,omitempty"`

    // ...
}

// GRPCRouteTimeouts defines timeouts that can be configured for a GRPCRoute rule.
// Timeout values use Gateway API Duration formatting (GEP-2257). "0s" means the
// route adds no limits
type GRPCRouteTimeouts struct {
    // MaxStreamDuration is the maximum total duration of an RPC, from when the
    // client starts it (or a proxy first receives the stream) until the stream
    // closes. It is not an idle timeout. When it expires, the RPC MUST be
    // terminated with gRPC status 4 (DEADLINE_EXCEEDED).
    //
    // If the client also sends a `grpc-timeout` header, the lower of the two
    // values applies. "0s" adds no limit, and the header, if present, still
    // applies. When omitted, the header alone decides.
    //
    // Support: Extended
    //
    // +optional
    MaxStreamDuration *Duration `json:"maxStreamDuration,omitempty"`
}

// Duration is defined by GEP-2257 and is not redefined here.
```

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: GRPCRoute
metadata:
  name: timeout-example
spec:
  ...
  rules:
  - backendRefs:
    - name: some-service
      port: 8080
    timeouts:
      # RPCs are terminated with DEADLINE_EXCEEDED after 10s in total, or
      # sooner if the client's grpc-timeout header carries a lower deadline.
      maxStreamDuration: 10s
```

## Conformance Details

Gateway implementations can indicate support for the optional behavior in this GEP using the following feature name:

- `GRPCRouteMaxStreamDuration`: supports `rules.timeouts.maxStreamDuration` in a GRPCRoute.

### Conformance test scenarios

- No route timeout, and the client sends a `grpc-timeout` shorter than the RPC (for example, a 1s header and a 5s handler): the RPC ends with `DEADLINE_EXCEEDED` at ~1s.
- No route timeout set and a long header: an RPC longer than common proxy defaults (for example, >60s), sent with a large `grpc-timeout`, completes.
- `maxStreamDuration` shorter than the RPC: it ends with `DEADLINE_EXCEEDED` at about that duration (unary,client/server streaming, and bidirectional).
- A stream that keeps sending messages is still ended when the duration expires.
- `grpc-timeout` lower than `maxStreamDuration`: the RPC ends at the header's deadline. Higher: it ends at `maxStreamDuration`.
- `maxStreamDuration: 0s`: a long RPC isn't cut by the route, and a lower `grpc-timeout` still applies.

## Open questions

- **Rewriting `grpc-timeout`.** Should an implementation be allowed to forward the effective (lower) deadline in the `grpc-timeout` header, so the backend and any downstream calls stop work when the proxy does? This GEP currently forwards the header unchanged. If we want rewriting, it could be an optional feature (Extended support) or an API field that fails validation when unsupported, as gnossen suggested in review. Either option needs at least one implementation that can do it, and we have not yet checked with any.
- **Reporting when the field is unsupported.** How should proxyless gRPC and other implementations that cannot enforce `maxStreamDuration` report that, rather than silently ignoring it?

## Alternatives

### A `strictEnforcement` switch

An earlier draft had a `strictEnforcement` field with two values, `Allow` and `Deny`. `Allow` took the lower of the route's value and the client's `grpc-timeout`. `Deny` meant the implementation didn't combine them, and the header alone decided. We dropped it because reviewers found the two modes confusing, and "the lower of the two" is the behavior users want anyway. An implementation that can't combine them can report the field as unsupported instead.

### Idle timeouts

Some proxies only offer gRPC timers that apply between successive reads and writes, such as NGINX's `grpc_read_timeout` and `grpc_send_timeout`. These are idle timeouts, not limits on the whole RPC. We chose a total duration instead, because that is what a gRPC deadline means. An idle timeout would never end a stream that keeps sending messages. It could still be added later as a separate field.

## References

- [Issue #3139](https://github.com/kubernetes-sigs/gateway-api/issues/3139)
- [davinkevin's prior-art comparison of eight implementations](https://github.com/kubernetes-sigs/gateway-api/pull/3219#issuecomment-7703907409)
- [GEP-1742: HTTPRoute Timeouts](https://gateway-api.sigs.k8s.io/geps/gep-1742/)
- [GEP-1731: HTTPRoute Retries](https://gateway-api.sigs.k8s.io/geps/gep-1731/)
- [GEP-2257: Duration Format](https://gateway-api.sigs.k8s.io/geps/gep-2257/)
- [gRPC deadlines guide](https://grpc.io/docs/guides/deadlines/)
- [gRPC over HTTP/2 protocol: requests (`grpc-timeout`)](https://github.com/grpc/grpc/blob/master/doc/PROTOCOL-HTTP2.md#requests)

