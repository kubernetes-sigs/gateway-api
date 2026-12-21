# Proxelo

[Proxelo](https://github.com/null-variable/proxelo) is a reverse proxy with a Rust data plane and a Go control plane. Its Kubernetes controller serves Gateway API routes with one proxy Deployment per Gateway.

## Table of Contents

| API channel  | Implementation version                                                   | Mode    | Report                                                     |
|--------------|--------------------------------------------------------------------------|---------|------------------------------------------------------------|
| experimental | [v0.1.11](https://github.com/null-variable/proxelo/releases/tag/v0.1.11) | default | [v0.1.11 report](./experimental-v0.1.11-default-report.yaml) |

## Reproduce

The suite runs from the host against ClusterIP Services, so the cluster's Service network must be reachable from the host (OrbStack's Kubernetes was used). You need `kubectl`, Helm 3.8+ and Go.

Install the experimental Gateway API CRDs and the released chart, with one proxy Deployment per Gateway:

```shell
kubectl apply --server-side -f https://github.com/kubernetes-sigs/gateway-api/releases/download/v1.7.1/experimental-install.yaml
helm install px oci://ghcr.io/null-variable/charts/proxelo --version 0.1.11 \
  --namespace proxelo --create-namespace \
  --set kubernetes.gatewayClass.create=true \
  --set kubernetes.gatewayProxies.enabled=true \
  --set kubernetes.gatewayProxies.serviceType=ClusterIP \
  --wait
```

Run the suite. `GatewayStaticAddresses` needs a free address of the Service CIDR and one outside it (`kubectl get servicecidr`):

```shell
git clone --branch v0.1.11 --depth 1 https://github.com/null-variable/proxelo.git && cd proxelo
USABLE_ADDRESS=192.168.194.250 UNUSABLE_ADDRESS=10.250.0.1 test/gateway-api/run.sh v1.7.1
```

The report is written to `docs/conformance/gateway-api-v1.7.1.yaml`.
