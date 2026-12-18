---
title: "GEP-4360: Regex Path Rewrites"
---

* Issue: [#4359](https://github.com/kubernetes-sigs/gateway-api/issues/4359)
* Status: Provisional

## TLDR

Right now Gateway API supports only full path or prefix rewrites, we want to extend it to regex-based path rewrites.
This is already supported by [Envoy](https://www.envoyproxy.io/docs/envoy/latest/api-v3/config/route/v3/route_components.proto#envoy-v3-api-field-config-route-v3-routeaction-regex-rewrite),
[NGINX](https://nginx.org/en/docs/http/ngx_http_rewrite_module.html#rewrite),
and [HAProxy](https://cbonte.github.io/haproxy-dconv/2.5/configuration.html#4.2-http-request%20replace-path);
in this proposal we are closing the gap between Gateway API and current capabilities of the modern LBs.

## Goals

Close the regex-based path rewrites feature gap for Gateway API, i.e.:

 * Rewrite the path of a request based on a regular expression, regardless of initial match type
 * Substitute matching section(s) in the regular expression with predefined values

## Non-Goals

  * Any sort of host rewriting

## Introduction/Overview

We would like to add an enhancement to the HTTPURLRewriteFilter that would allow the caller to specify path rewrite based on the provided pattern and substitution.
Right now Gateway API supports only full path or prefix rewrites, we want to extend it taking into account capabilities of the modern LBs.

## Purpose (Why and Who)

This is a highly requested feature. This is also supported by Envoy, NGINX, and HAProxy.

In this proposal we are closing the gap between Gateway API and current capabilities of the modern LBs.

## Implementation and Support

| Implementation | Support | Engine |
|----------------|------------|----------------|
| Envoy | [config.route.v3.RouteAction.regex_rewrite](https://www.envoyproxy.io/docs/envoy/latest/api-v3/config/route/v3/route_components.proto#envoy-v3-api-field-config-route-v3-routeaction-regex-rewrite) | RE2 |
| HAProxy | [http-request replace-path](https://cbonte.github.io/haproxy-dconv/2.5/configuration.html#4.2-http-request%20replace-path) | PCRE |
| NGINX | [ngx_http_rewrite_module.html#rewrite](https://nginx.org/en/docs/http/ngx_http_rewrite_module.html#rewrite) | PCRE |

NGINX only replaces the first match of the pattern using the rewrite directive, but you can get full substitution using Lua.

## API

The proposed Experimental API adds `ReplaceRegexMatch` to the path modifiers
available to `URLRewrite`. It applies independently of the route's match type.
`RequestRedirect` does not support this modifier.

```yaml
filters:
- type: URLRewrite
  urlRewrite:
    path:
      type: ReplaceRegexMatch
      replaceRegexMatch:
        pattern: 'v([0-9]+)'
        substitution: 'version/\1'
```

Both fields are required and limited to 1024 characters, consistent with the
existing path modifiers. The pattern must be nonempty. An empty substitution
deletes the matched text.

The pattern and substitution follow [GEP-4359](../gep-4359/index.md), including
numbered capture references such as `\1`. Implementations MUST replace all
non-overlapping matches from left to right in the original request path.
They MUST preserve the query string and MUST NOT scan substituted text again.
For example, the filter above rewrites `/v1/v2?tag=v3` to
`/version/1/version/2?tag=v3`. An unmatched path passes through unchanged.

An invalid or unsupported pattern MUST result in the Route's `Accepted`
condition being set to `False` with reason `UnsupportedValue`.

## Conformance

The proposed Extended feature `HTTPRouteRegexPathRewrite` has a provisional
test covering repeated matches, capture references, query preservation,
unmatched paths, and deletion with an empty substitution. It exercises both
`Exact` and `PathPrefix` route matches.
