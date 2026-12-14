# minkgw

[minkgw](https://github.com/minkgw/minkgw) is a minimalist Kubernetes Gateway API implementation written in Rust, serving traffic on [Rama](https://github.com/plabayo/rama), with pre-routing (GEP-5224) and post-routing (GEP-1494) `ExternalAuth` support via Envoy `ext_authz` v3 gRPC.

## Table of Contents

| API channel  | Implementation version                                        | Mode    | Report                                                   |
|--------------|---------------------------------------------------------------|---------|----------------------------------------------------------|
| experimental | [0.5.0](https://github.com/minkgw/minkgw/releases/tag/v0.5.0) | default | [0.5.0 report](./experimental-0.5.0-default-report.yaml) |
| experimental | [0.7.0](https://github.com/minkgw/minkgw/releases/tag/v0.7.0) | default | [0.7.0 report](./experimental-0.7.0-default-report.yaml) |

## Reproduce

The suite runs in-cluster because each Gateway's address is the ClusterIP of its own data plane Service.
You need Docker, [k3d](https://k3d.io), `kubectl`, Helm 3.8+, and Go 1.27.

Clone the repository at `v0.7.0` (substitute `0.5.0` to reproduce the `0.5.0` report) and create a cluster with the experimental Gateway API CRDs:

```shell
git clone --branch v0.7.0 --depth 1 https://github.com/minkgw/minkgw.git && cd minkgw
make k3d-up gateway-api-crds
```

Install the released chart:

```shell
helm install minkgw oci://ghcr.io/minkgw/charts/minkgw --version 0.7.0 \
  --namespace minkgw --create-namespace \
  --set dataplane.service.type=ClusterIP \
  --set dataplane.replicasPerGateway=1 \
  --wait
```

Build the conformance runner and run all five profiles (HTTP, GRPC, TLS, TCP, UDP):

```shell
make conformance-image
make conformance-run CONFORMANCE_IMPL_VERSION=0.7.0
```

The report is written to `tests/conformance/conformance-report.yaml`.
