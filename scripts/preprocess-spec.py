#!/usr/bin/env python3
"""Preprocess the CLI's vendored v2 spec for oapi-codegen.

The spec arrives already trimmed and reshaped for client generation. This
maps list envelopes ({items, next_page, ...}) onto Page[T], which is Go-specific.

Usage: python3 scripts/preprocess-spec.py INPUT OUTPUT [CATALOG]
"""

import gzip
import json
from pathlib import Path
import sys
import yaml

from api_spec import binding_fields, map_list_envelopes_to_page, mark_project_lists, operations_for

Loader = getattr(yaml, "CSafeLoader", yaml.SafeLoader)
Dumper = getattr(yaml, "CSafeDumper", yaml.SafeDumper)


def mark_bindings(spec, selected):
    """Opt in flat inputs only. Refuse a changed shape rather than dropping it."""
    for item in spec["paths"].values():
        for op in item.values():
            if not isinstance(op, dict) or op.get("operationId") not in selected:
                continue
            key = op["operationId"]
            try:
                inputs = binding_fields(spec, op)
            except ValueError as error:
                raise ValueError(f"{key}: {error}") from error
            # Single-response store searches retain the wire JSON, including
            # nulls. Cursor lists still use the shared, mergeable Page type.
            if key in {"search-purchases", "search-subscriptions"}:
                response = op["responses"]["200"]["content"]["application/json"]
                ref = response["schema"]["$ref"].split("/")[-1]
                page = spec["components"]["schemas"][ref]["x-go-type"]
                if not page.startswith("Page["):
                    raise ValueError(f"{key}: expected a list response")
                response["schema"] = {"x-go-type": "SearchResults" + page[4:]}
            op["x-rc-binding"] = True
            op["x-rc-fields"] = inputs


def include_operations(spec, public):
    """Import selected public routes and only the components they need."""
    selected = set((Path(__file__).resolve().parents[1] / "codegen/operations.txt").read_text().split())
    missing = selected - operations_for(spec).keys()
    source = operations_for(public)
    if missing - source.keys():
        raise ValueError(f"Unknown operations: {sorted(missing - source.keys())}")

    def include_refs(value):
        if isinstance(value, list):
            for entry in value:
                include_refs(entry)
        if not isinstance(value, dict):
            return
        if "$ref" in value:
            _, _, group, name = value["$ref"].split("/")
            dest = spec["components"].setdefault(group, {})
            if name not in dest:
                dest[name] = public["components"][group][name]
                include_refs(dest[name])
        for child in value.values():
            include_refs(child)

    for key in sorted(missing):
        op = source[key]
        path, method = op.pop("path"), op.pop("method").lower()
        op["responses"] = {k: v for k, v in op["responses"].items() if k.startswith("2")}
        include_refs(op)
        spec["paths"].setdefault(path, {})[method] = op
    return selected


def write_catalog(spec, public, target):
    # The public contract retains unions and error responses lost during client
    # generation. Supplement it with operations already shipped by the CLI.
    client_ops = operations_for(spec)
    public_ops = operations_for(public)
    components = spec["components"]
    for group, entries in public["components"].items():
        components.setdefault(group, {}).update(entries)
    catalog = {"operations": client_ops | public_ops, "components": components,
               "public": sorted(public_ops), "client": sorted(client_ops)}
    data = json.dumps(catalog, separators=(",", ":"), sort_keys=True).encode()
    # Different zlib versions may encode the same document differently.
    if not target.exists() or gzip.decompress(target.read_bytes()) != data:
        target.write_bytes(gzip.compress(data, compresslevel=9, mtime=0))


def main():
    if len(sys.argv) not in (3, 4):
        print(f"Usage: {sys.argv[0]} INPUT OUTPUT [CATALOG]", file=sys.stderr)
        sys.exit(1)

    input_path, output_path = sys.argv[1:3]
    with open(input_path) as f:
        spec = yaml.load(f, Loader=Loader)

    # Preserve ISO dates and timestamps verbatim in examples.
    class CatalogLoader(Loader):
        yaml_implicit_resolvers = {
            key: [(tag, regex) for tag, regex in rules if tag != "tag:yaml.org,2002:timestamp"]
            for key, rules in Loader.yaml_implicit_resolvers.items()
        }

    public_path = Path(input_path).with_name("openapi-public.yaml")
    with open(public_path) as f:
        public = yaml.load(f, Loader=CatalogLoader)
    selected = include_operations(spec, public)
    if len(sys.argv) == 4:
        with open(input_path) as f:
            client = yaml.load(f, Loader=CatalogLoader)
        include_operations(client, public)
        write_catalog(client, public, Path(sys.argv[3]))

    map_list_envelopes_to_page(spec)
    # The revenue endpoint returns decimal currency values. Keep cents on large totals.
    revenue = spec["components"]["schemas"].get("RevenueMetric", {}).get("properties", {}).get("value", {})
    if revenue.get("type") == "number":
        revenue.setdefault("format", "double")
    mark_project_lists(spec)
    mark_bindings(spec, selected)

    with open(output_path, "w") as f:
        yaml.dump(spec, f, Dumper=Dumper, allow_unicode=True, sort_keys=False, default_flow_style=False)


if __name__ == "__main__":
    main()
