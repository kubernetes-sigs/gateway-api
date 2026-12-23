# Apache APISIX Ingress Controller

[Apache APISIX Ingress Controller](https://github.com/apache/apisix-ingress-controller)
is a Kubernetes ingress controller that uses [Apache APISIX](https://apisix.apache.org/)
as its data plane.

## Table of Contents

| API channel  | Implementation version                                                          | Mode              | Report                                                          |
|--------------|---------------------------------------------------------------------------------|-------------------|-----------------------------------------------------------------|
| experimental | [2.3.0](https://github.com/apache/apisix-ingress-controller/releases/tag/2.3.0) | default           | [2.3.0 report](./experimental-2.3.0-default-report.yaml)           |
| experimental | [2.3.0](https://github.com/apache/apisix-ingress-controller/releases/tag/2.3.0) | apisix-standalone | [2.3.0 report](./experimental-2.3.0-apisix-standalone-report.yaml) |

## Modes

- `default`: the controller configures APISIX through its Admin API, with etcd as
  the configuration store.
- `apisix-standalone`: the controller pushes the full configuration to APISIX
  running in standalone mode, without etcd.

Both modes run the same tests with the same skip list.

## Reproduce

The steps are also documented in
[test/conformance/README.md](https://github.com/apache/apisix-ingress-controller/blob/2.3.0/test/conformance/README.md).
They need `docker`, `kubectl`, `kind` and `go`.

1. Clone the repository and check out the release:

   ```shell
   git clone https://github.com/apache/apisix-ingress-controller.git && cd apisix-ingress-controller
   git checkout 2.3.0
   ```

   On the release tag the run uses the published images of that release, and
   the report is named after it. `make conformance-images` prints them.

2. Create a kind cluster and run a LoadBalancer provider for it:

   ```shell
   make kind-up
   make kind-lb
   ```

   `make kind-lb` runs [cloud-provider-kind](https://kind.sigs.k8s.io/docs/user/loadbalancer)
   in the background. Skip it on a cluster that already supports LoadBalancer
   Services.

3. Install the Gateway API CRDs and the controller's CRDs:

   ```shell
   make install
   ```

4. Run the suite:

   ```shell
   # default mode
   make conformance-test

   # apisix-standalone mode
   PROVIDER_TYPE=apisix-standalone make conformance-test CONFORMANCE_MODE=apisix-standalone
   ```

5. The report is written to the path printed by
   `make -s conformance-report-path` (pass the same `CONFORMANCE_MODE` for the
   standalone run).

The submitted reports were produced by the project's CI from the 2.3.0 tag, in
[this run](https://github.com/apache/apisix-ingress-controller/actions/runs/51006384582).

### Data planes

The controller does not deploy data planes. A Gateway is bound to the APISIX
instance it configures through a `GatewayProxy` resource referenced from
`spec.infrastructure.parametersRef`. The suite creates Gateways without one and
expects each of them to be independent, so the test setup deploys one APISIX
instance and one `GatewayProxy` per Gateway and binds them, the same way a user
isolates Gateways. Each data plane lives in its own namespace and is removed
together with its Gateway.

### Skipped tests

`HTTPRouteRedirectPortAndScheme` (Extended) is skipped in both modes, so the
`GATEWAY-HTTP` extended result is `partial`. All Core tests of the
`GATEWAY-HTTP`, `GATEWAY-GRPC` and `GATEWAY-TLS` profiles run and pass,
including TLSRoute in `Passthrough` mode.
