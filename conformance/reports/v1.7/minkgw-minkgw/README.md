# minkgw

[minkgw](https://github.com/minkgw/minkgw) is a minimalist Kubernetes Gateway API implementation written in Rust, serving traffic on [Rama](https://github.com/plabayo/rama), with pre-routing (GEP-5224) and post-routing (GEP-1494) `ExternalAuth` support via Envoy `ext_authz` v3 gRPC.

## Table of Contents

| API channel  | Implementation version                                        | Mode    | Report                                                   |
|--------------|---------------------------------------------------------------|---------|----------------------------------------------------------|
| experimental | [0.8.0](https://github.com/minkgw/minkgw/releases/tag/v0.8.0) | default | [0.8.0 report](./experimental-0.8.0-default-report.yaml) |

## Reproduce

The suite runs in-cluster because each Gateway's address is the ClusterIP of its own data plane Service.
You need Docker, [k3d](https://k3d.io), `kubectl`, Helm 3.8+, and Go 1.27.

Clone the repository at the release tag, which pins the conformance runner and Gateway API v1.7.1, and create a cluster with the experimental Gateway API CRDs:

```shell
git clone https://github.com/minkgw/minkgw.git && cd minkgw
git checkout v0.8.0
make k3d-up gateway-api-crds
```

Install the released chart:

```shell
helm install minkgw oci://ghcr.io/minkgw/charts/minkgw --version 0.8.0 \
  --namespace minkgw --create-namespace \
  --set dataplane.service.type=ClusterIP \
  --set dataplane.replicasPerGateway=1 \
  --wait
```

Build the conformance runner and run all five profiles (HTTP, GRPC, TLS, TCP, UDP):

```shell
make conformance-image
make conformance-run CONFORMANCE_IMPL_VERSION=0.8.0
```

The report is written to `tests/conformance/conformance-report.yaml`.
