# Krust Gateway

[Krust Gateway](https://github.com/vanchonlee/krust-gateway) implements Gateway
API. The xDS controller is written in Go and the data plane is written in Rust,
based on the [Pingora](https://github.com/cloudflare/pingora) framework.

## Table of contents

| API channel | Implementation version | Mode | Report |
|-------------|------------------------|------|--------|
| standard | [v0.3.0](https://github.com/vanchonlee/krust-gateway/releases/tag/v0.3.0) | default | [v0.3.0 report](./standard-v0.3.0-default-report.yaml) |

## Reproduce

The release workflow runs the suite on kind against the published images
and attaches this report to the GitHub Release. To run it yourself you need
Docker, kind, kubectl, Helm, Go and git:

```sh
git clone https://github.com/vanchonlee/krust-gateway
cd krust-gateway
git checkout v0.3.0
CONTROLLER_IMAGE=ghcr.io/vanchonlee/krust-gateway-controller:0.3.0 \
PROXY_IMAGE=ghcr.io/vanchonlee/krust-gateway-proxy:0.3.0 \
CONFORMANCE_VERSION=v0.3.0 \
  test/conformance/run.sh
```

`test/conformance/run.sh` creates the kind cluster `krust-gw` (using only
`.kind/kubeconfig`), installs the standard-channel Gateway API CRDs and the
chart with those images, runs the suite in the cluster for the
`GATEWAY-HTTP`, `GATEWAY-GRPC`, `GATEWAY-TLS`, `GATEWAY-TCP` and
`GATEWAY-UDP` profiles with the extended features listed in the script,
and writes the report to `.kind/conformance-report.yaml`. Without the image
variables it builds the images from the checkout instead.
