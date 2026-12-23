---
title: "Cross-Origin Resource Sharing (CORS)"
linkTitle: "CORS"
weight: 3
url: /guides/user-guides/http-cors/
---

{{< details title="Extended Support Feature: HTTPRouteCORS" open="true" >}}
This feature is part of extended support, and requires your implementation to support the feature `HTTPRouteCORS`. For more information on support levels, refer to our [conformance guide](/docs/concepts/conformance/).

{{< /details >}}

{{< details title="Standard Channel since v1.5.0" color="success" >}}
The `HTTPRouteCORS` feature has been part of the Standard Channel since
`v1.5.0`. For more information on release channels, refer to our [versioning
guide](/docs/concepts/versioning/).

{{< /details >}}

The [HTTPRoute resource](/reference/api-types/httproute/) can be used to configure
Cross-Origin Resource Sharing (CORS). CORS is a security feature that allows
or denies web applications running at one domain to make requests for resources
from a different domain.

The `CORS` filter in an `HTTPRouteRule` can be used to specify the CORS policy.

## Allowing requests from a specific origin

The following `HTTPRoute` allows requests from `https://app.example`:

{{< readfile file="/examples/standard/http-cors/httproute-specific-origin-no-creds.yaml" code="true" lang="yaml" >}}

Instead of specifying a list of specific origins, you can also specify a
single wildcard (`"*"`), which will allow any origin:

{{< readfile file="/examples/standard/http-cors/httproute-all-origins-no-creds.yaml" code="true" lang="yaml" >}}

It is also allowed to use semi-specified origins in the list,
where the wildcard appears after the scheme
and at the beginning of the hostname, e.g. `https://*.bar.com`:

{{< readfile file="/examples/standard/http-cors/httproute-origins-with-wildcards-no-creds.yaml" code="true" lang="yaml" >}}

## Allowing credentials

The `allowCredentials` field specifies whether the browser is allowed to
include credentials (such as cookies and HTTP authentication) in the CORS
request.

The following rule allows requests from `https://app.example` with
credentials:

{{< readfile file="/examples/standard/http-cors/httproute-credentials-true.yaml" code="true" lang="yaml" >}}

## Other CORS options

The `CORS` filter also allows you to specify other CORS options, such as:

- `allowMethods`: The HTTP methods that are allowed for CORS requests.
- `allowHeaders`: The HTTP headers that are allowed for CORS requests.
- `exposeHeaders`: The HTTP headers that are exposed to the client.
- `maxAge`: The maximum time in seconds that the browser should cache the
preflight response.

For `allowMethods`, `allowHeaders`, and `exposeHeaders`, it is also possible
to use a single wildcard (`"*"`) instead of a list of specific names.

A comprehensive example:

{{< readfile file="/examples/standard/http-cors/httproute-all-fields-set.yaml" code="true" lang="yaml" >}}