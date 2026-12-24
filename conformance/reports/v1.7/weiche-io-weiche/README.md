# Weiche

[Weiche](https://weiche.io/) implements the Kubernetes Gateway API for HTTP,
gRPC, TLS passthrough, TCP and UDP traffic.

## Table of contents

| API channel | Implementation version | Mode | Report |
|-------------|------------------------|------|--------|
| standard | [0.6.0](https://github.com/weiche-io/weiche/releases/tag/0.6.0) | default | [0.6.0 report](./standard-0.6.0-default-report.yaml) |

## Reproduce

The [GitHub Actions run](https://github.com/weiche-io/weiche/actions/runs/51596765434)
tested the published Weiche 0.6.0 image and Helm chart on amd64 and arm64.
The report above comes from the amd64 job.

To reproduce it on Linux amd64, install Git, GNU Make, Bash, curl, jq,
Go 1.27.1, Docker, kubectl and Helm. Start Docker and run the following commands
as a user with access to the Docker daemon.

```sh
git clone --branch 0.6.0 --depth 1 https://github.com/weiche-io/weiche.git
cd weiche
make TAG=0.6.0 conformance
```

The Make target downloads kind, creates a temporary Kubernetes cluster and
installs the Gateway API v1.7.0 standard CRDs. It installs Weiche with the
values in `test/weiche.yaml` and runs the `GATEWAY-HTTP`, `GATEWAY-GRPC`,
`GATEWAY-TLS`, `GATEWAY-TCP` and `GATEWAY-UDP` profiles.

The target writes `target/conformance/standard-0.6.0-default-report.yaml`
and deletes the temporary cluster on exit.
