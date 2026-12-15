---
title: "GEP-5466: HTTP Path Normalization"
---

* Issue: [#5466](https://github.com/kubernetes-sigs/gateway-api/issues/5466)
* Status: Provisional

(See [status definitions](http:///geps/overview/#gep-states).)

The key words "MUST", "MUST NOT", "REQUIRED", "SHALL", "SHALL NOT", "SHOULD", "SHOULD NOT", "RECOMMENDED", "NOT RECOMMENDED", "MAY", and "OPTIONAL" in this document are to be interpreted as described in BCP 14 ([RFC8174]) when, and only when, they appear in all capitals, as shown here.

## User Story

**Everyone needs path-based HTTP matches to be predictable no matter what the client does**. This is true for HTTPRoute and for the (implied) path match in GRPCRoutes.

Consider an HTTPRoute:

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: good-route
  namespace: default
spec:
  parentRefs:
  - ...
  rules:
  - matches:
    - path:
        type: PathPrefix
        value: /public
      backendRefs:
      - name: public-server
        ...
    - path:
        type: PathPrefix
        value: /admin
      backendRefs:
      - name: backend-server
```

The intent expressed by this HTTPRoute is straightforward: paths starting with `/public` should be served by the `public-server`, paths starting with `/admin` should be served by the `admin-server`.

However, a naïve implementation will match `/public/../admin` with the `/public` prefix and hand the request to the `public-server` rather than the `admin-server`. This is very unlikely to be what [Ana, Chihiro, or Ian] ever want, and depending on how the system is configured, it could have critical security implications.

To address this situation, HTTPRoute path-matching implementations MUST normalize paths when handling HTTP URLs (including for gRPC).

[Ana, Chihiro, or Ian]: https://gateway-api.sigs.k8s.io/docs/concepts/roles-and-personas/

## Goals

* Provide a way for anyone writing a path match to be confident that client misbehavior (or intentional bad behavior) will not bypass a match that should happen.

* Provide a way for users of GRPCRoute to be confident that the path matches implied by service and method matches will also not be bypassed by client misbehavior.

* Let everyone write path matches without needing to try to predict what sorts of corner cases the client could throw their way.

* Have Gateway API behave in a way that's unsurprising to users of the rest of the HTTP ecosystem.

* Maintain backward compatibility with HTTPRoutes written before this GEP went into effect.

## Non-Goals

* Provide a guarantee that no malicious client can ever find a way past a path match. The scope of this GEP is limited to being explicit about how paths are interpreted and normalized; issues like (for example) buffer overruns during path parsing are deliberately out of scope.

* Allow Chihiro or Ian to somehow override Ana's choices for path matches.

* Add any new functionality to the HTTPRoute resource.

* Modify behavior for any resource other than HTTPRoute and GRPCRoute.

## Definitions

* _Reserved character_ is as defined in [RFC3986 §2.2](https://www.rfc-editor.org/info/rfc3986/#section-2.2):

  > URIs include components and subcomponents that are delimited by characters in the "reserved" set… If data for a URI component would conflict with a reserved character's purpose as a delimiter, then the conflicting data must be percent-encoded before the URI is formed.
  >
  > ```text
  > reserved    = gen-delims / sub-delims
  >
  > gen-delims  = ":" / "/" / "?" / "#" / "[" / "]" / "@"
  >
  > sub-delims  = "!" / "$" / "&" / "'" / "(" / ")"
  >             / "*" / "+" / "," / ";" / "="
  > ```

* _Unreserved character_ is as defined in [RFC3986 §2.3](https://www.rfc-editor.org/info/rfc3986/#section-2.3):

  > Characters that are allowed in a URI but do not have a reserved purpose are called unreserved.  These include uppercase and lowercase letters, decimal digits, hyphen, period, underscore, and tilde.
  >
  > ```text
  > unreserved  = ALPHA / DIGIT / "-" / "." / "_" / "~"
  > ```

* _Unsafe octet_ is any octet that is neither a reserved character nor an unreserved character: 0x00 - 0x20, 0x22, 0x25, 0x3C, 0x3E, 0x5C, 0x5E, 0x60, 0x7B, 0x7C, 0x7D, 0x7F - 0xFF.

   I am using "octet" deliberately here; [RFC3986 §2] defines that URLs are composed using subset of US-ASCII, and that any octet not a member of that set must be percent-encoded ([RFC3986 §2.1]).

## Overview

HTTP path matching is used for routing, for security, and for auditing. It's a fundamental technique that we need to be confident of; allowing a misbehaving client to trivially sidestep policy by sending alternate forms of URLs is less than ideal.

Happily, URL handling is an area in which there are already standards that we can follow. For our purposes, the most relevant are:

* [RFC3986] defines the URL itself
  * [RFC3986 §2] defines correct character handling for URLs, including the _percent escape_ mechanism ([RFC3986 §2.1]) and when to use it ([RFC3986 §2.4])
  * [RFC3986 §5.2] gives a reference algorithm by which relative paths are to be resolved, including test vectors for handling `.` and `..`
  * [RFC3986 §6] discusses URI normalization and comparison, notably including the discussion of syntax-based normalization in [RFC3986 §6.2.2] that covers percent encoding
* [RFC9110] builds on [RFC3986] to define semantics specific to HTTP URLs
  * [RFC9110 §4.2.3] further defines normalization and comparison for HTTP URLs

Unhappily for us all, a lot of software (including that used by some prominent Web sites) blithely ignores these standards, both leading to the need for this GEP and dramatically complicating writing it.

## Gateway API path handling

Rule matching is the first step of routing in Gateway API. Each rule specifies a set of match criteria, including a (possibly implicit) path match, all of which must match for the rule to be considered. Once the match succeeds, the rule specifies optional filtering steps and, finally, a set of backends that are capable of handling the request.

Implicit in this description is that these processing steps form a pipeline that the request (including the path) flows through. The path used for the match is the path presented to filtering; the path resulting from filtering is the path presented to the backend. Path normalization adds steps at the start and the end of the pipeline:

1. A conformant Gateway API implementation MUST first normalize the path per the [Path normalization](#path-normalization) section below.
2. The implementation MUST then use the normalized path for matching, which MUST be case-sensitive per the [Path matching](#path-matching) section below.
3. If the match succeeds, the implementation MUST use the normalized path for filtering per the [Filtering](#filtering) section below. Note that filters may modify the path.
4. After filtering, the implementation MUST then ensure that the modified path is safe for presentation to the backend per the [Path presentation](#path-presentation) section below.
5. The implementation MUST then present the safe form of the path to the backend.

A conformant implementation MUST also reject any non-normalized path in the `rule` section of any HTTPRoute or GRPCRoute, to remove ambiguity in complex situations such as regular-expression matches or rewrite filters.

## Path normalization

A _normalized path_ is a path on which all the following have been performed, in the order given:

1. Percent-decoding of unreserved characters
2. Dot removal
3. Percent-encoding of unsafe octets

A _non-normalized path_ is a path which has not been normalized. In general, a non-normalized path and its normalized form will _not_ be identical.

### 1. Percent-decoding of unreserved characters

The implementation MUST first decode all unreserved characters that have been percent-encoded per [RFC3986 §2.1], and it MUST NOT decode percent-encoded reserved characters. When decoding, the implementation MUST interpret hexadecimal digits in the percent encoding without respect to case. For example:

* `%2E` MUST be decoded to `.`
* `%61` MUST be decoded to `a`
* Both `%7e` and `%7E` MUST be decoded to `~`
* `%2F` MUST NOT be decoded to `/`

Additionally, though [RFC3986 §2.2] does not define `%` as either reserved or unreserved, [RFC3986 §2.4] clarifies its handling:

* `%25` MUST be decoded to `%`
* Implementations MUST perform only a single decode pass (so e.g. `%252E` becomes `%2E`, not `.`).

Since percent-encoding can express octets from 0x80 to 0xFF, implementations MUST provide eight-bit clean handling for the decoded path. However, **Unicode normalization is out of scope for this GEP**; interested parties should consult [RFC3987].

Not all implementations currently on the Internet currently follow these rules. For example, Wikipedia will happily decode `%2F` to `/` and route based on it, while GitLab _requires_ `%2F` to be passed through unmolested for proper functioning. NGINX always decodes `%2F`; most other proxies do not (although, for example, Envoy can be configured to do so).

In the face of this variance in prior art, the simplest path forward is to be strict in following the RFCs. If necessary later, we could provide opt-in configuration later for more relaxed decoding rules.

The [Percent-decoding rationale](#percent-decoding-rationale) section has (much) more discussion of the reasoning here.

### 2. Dot removal

Implementations MUST remove `.` and `..` segments from the path as described by [RFC3986 §5.2.4]. (Implementations MAY use a different algorithm as long as it agrees with [RFC3986 §5.2.4] in every case.)

### 3. Percent-encoding of unsafe octets

This step is the converse of step 1. After dot removal, the implementation MUST percent-encode any remaining unsafe octets in the URL.

### Normalization examples

* `/hello/world` -> unchanged
* `/hello/./world` -> `/hello/world`
* `/hello/../world` -> `/world`
* `/../.././world` -> `/world`
* `/hello/%2E%2E/world` -> `/world`
  * First, `/hello/%2E%2E/world` becomes `/hello/../world` (percent decoding)
  * Next, `/hello/../world` becomes `/world` (dot removal)
* `/hello/%2E%2E%2Fworld` -> `/hello/..%2Fworld`
  * `/hello/%2E%2E%2Fworld` first becomes `/hello/..%2Fworld` (percent decoding, but `%2F` is never decoded)
  * Dot removal only acts on whole path segments, so this path is unchanged
* `/hello/日本語` -> `/hello/%E6%97%A5%E6%9C%AC%E8%AA%9E` (encoding unsafe octets)
* `/hello/../日本語/%2E%2E/wow` -> `/wow`
  * `/hello/../日本語/%2E%2E/wow` -> `/hello/../日本語/../wow` (percent decoding)
  * `/hello/../日本語/../wow` -> `/日本語/../wow` -> `/wow` (dot removal)
* `/hello/cañon` -> `/hello/ca%C3%B1on`... but it might be `/hello/can%CC%83on` (encoding unsafe octets while leaving Unicode normalization out of scope)
* `/hello/ca%6e%79on/../ca%C3%B1on/` -> `/hello/ca%C3%B1on/`
  * `/hello/ca%6e%79on/%2E%2E/ca%C3%B1on/` -> `/hello/canyon/../cañon/` (percent decoding)
  * `/hello/canyon/../cañon/` -> `/hello/cañon/` (dot removal)
  * `/hello/cañon/` -> `/hello/ca%C3%B1on/` (encoding unsafe octets)
* `/hello/%252E%2E/world` -> `/hello/%252E./world`
  * `/hello/%252E%2E/world` -> `/hello/%2E./world` (percent decoding, but only one pass)
  * `/hello/%2E./world` -> `/hello/%252E./world` (encoding unsafe octets)

## Path matching

Path matching MUST be case sensitive (per [RFC9110 §4.2.3]), and MUST use the normalized form of the request path.

Normalizing the request path before matching implies also normalizing the path in the HTTPRoute rule. To avoid needless complication, implementations MUST reject paths in HTTPRoutes that are not already in their normalized forms. (CEL may be able to catch some non-normalized paths, but implementations will need to do a runtime check to be sure.)

Using the normalized form in the spec also sidesteps extremely complex questions about how to manage regular-expression matches in non-ASCII paths.

### Case sensitivity and matching

Case sensitivity is another complex situation: there are well-known providers (such as GitHub) which interpret URL paths in a case-insensitive fashion. This is another case where the simplest path forward given variance in prior art is to be strict in following the RFCs, specifically [RFC9110 §4.2.3]:

> The scheme and host are case-insensitive and normally provided in lowercase; all other components are compared in a case-sensitive manner.

Additional, characters significant for routing (`.`, `/`, etc) do not have upper- and lowercase variants, and characters that could be mistaken for them (e.g. U+3002 IDEOGRAPHIC FULL STOP or U+FF0E FULLWIDTH FULL STOP instead of U+002E FULL STOP) are already excluded from any significance in routing. A provider that chooses to attach nonstandard routing semantics to those characters is out of scope for this proposal.

## Filtering

Implementations MUST use the normalized path as input to filters. Doing otherwise - matching on the normalized path but using the non-normalized path as filter input - would likely be extremely surprising the HTTPRoute authors, and would definitely be _extremely_ difficult to properly implement.

## Path presentation

After filtering, implementations MUST again make certain that any unsafe characters are percent-encoded.

Note that filters SHOULD NOT insert unsafe characters into the path. However, there are any number of reasons why a misbehaving filter could do exactly that, and implementations MUST NOT allow unsafe characters in the path before handing the request to the backend.

## Examples

Consider the following HTTPRoute:

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: good-route
  namespace: default
spec:
  parentRefs:
  - ...
  rules:
  - matches:
    - path:
        type: PathPrefix
        value: /docs
      filters:
      - type: URLRewrite
        urlRewrite:
          path:
            type: ReplacePrefixMatch
            replacePrefixMatch: /v1.0/docs
      backendRefs:
      - ...
```

This Route will accept any path starting with `/docs`, then rewrite it to be rooted at `/v1.0/docs` instead before sending it to the backend. `/docs/tasks/rule-the-world` will arrive at the backend as `/v1.0/docs/task/rule-the-world`.

Suppose the request is for `/madness/../docs/tasks/rule-the-world` instead?

* Without normalization, this won’t match the `/docs` prefix, so it’ll get a 404.
* With normalization only for comparison, `/madness/../docs/tasks/rule-the-world` will be normalized to `/docs/tasks/rule-the-world` and match the rule. The `urlRewrite` filter will probably not do the right thing, though, since the URL it attempts to rewrite starts with `/madness` rather than `/docs`.
* Using the normalized path as input to the filter as well removes any ambiguity, so the filter will yield the expected result: `/madness/../docs/tasks/rule-the-world` will be normalized as `/docs/task/rule-the-world`, match the rule, then be rewritten as `/v1.0/docs/task/rule-the-world` before being sent on to the backend.

In the other direction, a request for `/docs/%2E%2E/madness/crash` will _not_ match the rule, so will be rejected:

* Percent decoding `/docs/%2E%2E/madness/crash` yields `/docs/../madness/crash`
* Removing `.` and `..` from `/docs/../madness/crash` yields `/madness/crash`
* Since `/madness/crash` doesn’t have the `/docs` prefix, it 404s.

This example also shows the reason that percent decoding needs to happen _before_ dot removal.

Finally, consider a request to an URL like `http://example.com/madness/%2E%2E/docs%3Fq%3Dwrong/search?q=nonesuch`

* _Only_ the path is to be normalized, so we will operate only on `/madness/%2E%2E/docs%3Fq%3Dwrong/search`
* After percent decoding this becomes `/madness/../docs%3Fq%3Dwrong/search` (`%3F` and `%3D` are encodings of reserved characters)
* After dot removal this becomes `/docs%3Fq%3Dwrong/search`
* `/docs%3Fq%3Dwrong/search` does match the `/docs` prefix match
* Remember: this entire string is the path by definition, so percent encoding per [RFC3986 §2](https://www.rfc-editor.org/info/rfc3986/#section-2) yields `/docs%3Fq%3Dwrong/search`
* The `urlRewrite` filter will rewrite this as `/v1/docs%3Fq%3Dwrong/search`
* Reassembling the other URL components gives `http://example.com/v1/docs%3Fq%3Dwrong/search?q=nonesuch`

While this is admittedly likely to 404 at the backend, it shows how we can correctly unravel the percent-encoded `..` while preserving the correct query string.

## Mesh concerns

There is no distinction between east/west and north/south behavior with respect to path matches. Mesh implementations MUST follow the rules above.

## Percent-decoding rationale

**Note**: As I quote sections of RFCs, I will often use "MUST" in all capitals where the original RFC uses "should". This is intentional: the first version of [RFC3986] ([RFC1738]) was written before the capitalized terminology standardized in [RFC2119] and [RFC8174] was common, and old RFCs tended to lean on "should" in places that their later counterparts don't. (In fact, [RFC3986] doesn't contain _any_ of the [RFC8174] terms.)

* [RFC3986 §2.1] requires that the hexadecimal digits in a percent encoding be interpreted without respect to case:

   > The uppercase hexadecimal digits 'A' through 'F' are equivalent to the lowercase digits 'a' through 'f', respectively. If two URIs differ only in the case of hexadecimal digits used in percent-encoded octets, they are equivalent. For consistency, URI producers and normalizers should use uppercase hexadecimal digits for all percent-encodings.

* [RFC3986 §2.2] is very clear that the reserved characters MUST NOT be percent encoded:

   > The purpose of reserved characters is to provide a set of delimiting   characters that are distinguishable from other data within a URI. URIs that differ in the replacement of a reserved character with its corresponding percent-encoded octet are not equivalent. Percent-encoding a reserved character, or decoding a percent-encoded octet that corresponds to a reserved character, will change how the URI is interpreted by most applications.  Thus, characters in the reserved set are **protected from normalization** and are therefore safe to be used by scheme-specific and producer-specific algorithms for delimiting data subcomponents within a URI.

   (emphasis mine)

* [RFC3986 §2.3] is also unequivocal:

   > For consistency, percent-encoded octets in the ranges of ALPHA (%41-%5A and %61-%7A), DIGIT (%30-%39), hyphen (%2D), period (%2E), underscore (%5F), or tilde (%7E) **should not** be created by URI producers and, when found in a URI, **should** be decoded to their corresponding unreserved characters by URI normalizers.

   (emphasis mine)

* While [RFC3986 §2.2] does not define `%` as either reserved or unreserved, [RFC3986 §2.4] is more clear:

   > Because the percent ("%") character serves as the indicator for percent-encoded octets, it **must** be percent-encoded as "%25" for that octet to be used as data within a URI. Implementations **must not** percent-encode or decode the same string more than once...

   (emphasis mine) Therefore implementations MUST decode `%25` to `%`, and MUST NOT make multiple passes.

## Prior Art

* The Uniform Resource Locator was first defined by [RFC1738](https://www.rfc-editor.org/info/rfc1738/) in December 1994\. [RFC1738 §2](https://www.rfc-editor.org/info/rfc1738/#section-2) defines basic URL syntax and `%` escapes. HTTP's URL structure is defined in [RFC1738 §3.3](https://www.rfc-editor.org/info/rfc1738/#section-3.3), though the HTTP Path is markedly underspecified:

  > Within the and components, "/", ";", "?" are reserved. The "/" character may be used within HTTP to designate a hierarchical structure.

* In August 1998, [RFC2396 §5](https://www.rfc-editor.org/info/rfc2396/#section-5) formalized the _de facto_ standard of interpreting HTTP Paths by (roughly speaking) POSIX-like rules, with `/` as a hierarchy separator and `.` and `..` referring to the current level and the level above.

* In January 2005, [RFC3986 §5.2](https://www.rfc-editor.org/info/rfc3986/#section-5.2) laid out a reference algorithm by which paths are to be resolved, including test vectors for handling `.` and `..`, and [RFC3986 §6](https://www.rfc-editor.org/info/rfc3986/#section-6) discusses comparison.

* In June 2022, [RFC9110](https://www.rfc-editor.org/info/rfc9110/) further defined semantics around HTTP, including handling of URLs.

## Alternatives

* There are no reasonable alternatives to normalization of paths, since there are a literally infinite number of ways to express the same path if an arbitrary number of `.` and `..` path elements are allowed.

* Rather than doing full percent decoding before comparison, it might be possible to decode only `%2E` (`.`). This seems overly fragile; fully decoding and then canonically re-encoding seems safer in the long term.

* As discussed above, all of our options around percent encoding and case sensitivity turn out to be ugly. This GEP currently takes a fairly restrictive tack with the idea that it’s easier to loosen restrictions later than to tighten them later, but it’s worth noting that popular sites on the Internet currently embody all sides of any discussion on these matters.

## References

* RFC3986: <https://www.rfc-editor.org/info/rfc3986/>
* RFC3987: <https://www.rfc-editor.org/info/rfc3987/>
* RFC9110: <https://www.rfc-editor.org/info/rfc9110/>

[RFC2119]: https://www.rfc-editor.org/rfc/rfc2119
[RFC3986]: https://www.rfc-editor.org/info/rfc3986
[RFC3986 §2]: https://www.rfc-editor.org/info/rfc3986/#section-2
[RFC3986 §2.1]: https://www.rfc-editor.org/info/rfc3986/#section-2.1
[RFC3986 §2.2]: https://www.rfc-editor.org/info/rfc3986/#section-2.2
[RFC3986 §2.3]: https://www.rfc-editor.org/info/rfc3986/#section-2.3
[RFC3986 §2.4]: https://www.rfc-editor.org/info/rfc3986/#section-2.4
[RFC3986 §5.2]: https://www.rfc-editor.org/info/rfc3986/#section-5.2
[RFC3986 §5.2.4]: https://www.rfc-editor.org/info/rfc3986/#section-5.2.4
[RFC3986 §6]: https://www.rfc-editor.org/info/rfc3986/#section-6
[RFC3986 §6.2.2]: https://www.rfc-editor.org/info/rfc3986/#section-6.2.2
[RFC3987]: https://www.rfc-editor.org/rfc/rfc3987
[RFC8174]: https://www.rfc-editor.org/rfc/rfc8174
[RFC9110]: https://www.rfc-editor.org/info/rfc9110
[RFC9110 §4.2.3]: https://www.rfc-editor.org/info/rfc9110/#section-4.2.3
