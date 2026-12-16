#!/usr/bin/env python3
"""Preprocess the CLI's vendored v2 spec for oapi-codegen.

The spec arrives already trimmed and reshaped for client generation. This
maps list envelopes ({items, next_page, ...}) onto Page[T], which is Go-specific.

Usage: python3 scripts/preprocess-spec.py INPUT OUTPUT
"""

import re
import sys
import yaml

Loader = getattr(yaml, "CSafeLoader", yaml.SafeLoader)
Dumper = getattr(yaml, "CSafeDumper", yaml.SafeDumper)


# Mirrors oapi-codegen's ToCamelCaseWithInitialisms so x-go-type names match
# the generated type names.
INITIALISMS = set(
    "ACL API ASCII CPU CSS DNS EOF GUID HTML HTTP HTTPS ID IP JSON QPS RAM RPC SLA SMTP "
    "SQL SSH TCP TLS TTL UDP UI GID UID UUID URI URL UTF8 VM XML XMPP XSRF XSS SIP RTP "
    "AMQP DB TS".split()
)


def go_type_name(schema_name):
    words = re.findall(r"[A-Z][a-z0-9]*|[a-z0-9]+", schema_name)
    return "".join(w.upper() if w.upper() in INITIALISMS else w[:1].upper() + w[1:] for w in words)


def map_list_envelopes_to_page(spec):
    """Point every Stripe-style list envelope at the generic Page[T] (client.go),
    so list operations return *Page[Item] and share the drain helpers."""
    prefix = "#/components/schemas/"
    for schema in spec.get("components", {}).get("schemas", {}).values():
        props = schema.get("properties") or {}
        items = props.get("items") or {}
        ref = (items.get("items") or {}).get("$ref", "")
        if "next_page" not in props or items.get("type") != "array" or not ref.startswith(prefix):
            continue
        schema["x-go-type"] = f"Page[{go_type_name(ref[len(prefix):])}]"


def omit_flow_warning_preference(spec):
    # Client.do sets Prefer for these requests. The client template only
    # encodes query parameters, so a generated header argument would be unused.
    for path in spec["paths"].values():
        op = path.get("post", {})
        if op.get("operationId") in {"publish-flow", "validate-flow"}:
            op["parameters"] = [
                p for p in op.get("parameters", [])
                if not (p.get("in") == "header" and p.get("name") == "Prefer")
            ]


def main():
    if len(sys.argv) != 3:
        print(f"Usage: {sys.argv[0]} INPUT OUTPUT", file=sys.stderr)
        sys.exit(1)

    input_path, output_path = sys.argv[1], sys.argv[2]
    with open(input_path) as f:
        spec = yaml.load(f, Loader=Loader)

    map_list_envelopes_to_page(spec)
    omit_flow_warning_preference(spec)

    with open(output_path, "w") as f:
        yaml.dump(spec, f, Dumper=Dumper, allow_unicode=True, sort_keys=False, default_flow_style=False)


if __name__ == "__main__":
    main()
