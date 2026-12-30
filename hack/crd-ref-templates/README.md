The templates contained in this directory were copied from https://github.com/elastic/crd-ref-docs/tree/master/templates/markdown
and had the following modifications:

- `gv_list.tpl`, `gv_details.tpl`, `type.tpl`, `type_link.tpl` - Qualifies type heading anchors and intra-page type links with the API group/version (e.g. `#inference-networking-k8s-io-v1-parentreference`) to avoid anchor collisions across API groups and versions, while retaining backwards-compatible unqualified `<div id="<typename>"></div>` anchors (preferring `gateway.networking.k8s.io/v1` when a type name appears in multiple groups/versions)
- `type.tpl` - Adds an "experimental" marker in case the API field is marked as "experimental"
- `type_members.tpl` - Removes the text between tags `<gateway:util:excludeFromCRD></gateway:util:excludeFromCRD>`