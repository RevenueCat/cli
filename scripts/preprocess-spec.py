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


def write_catalog(operations, components, target):
    catalog = {"operations": operations, "components": components}
    data = json.dumps(catalog, separators=(",", ":"), sort_keys=True).encode()
    # Different zlib versions may encode the same document differently.
    if not target.exists() or gzip.decompress(target.read_bytes()) != data:
        target.write_bytes(gzip.compress(data, compresslevel=9, mtime=0))


def main():
    if len(sys.argv) not in (3, 4):
        print(f"Usage: {sys.argv[0]} INPUT OUTPUT [CATALOG]", file=sys.stderr)
        sys.exit(1)

    input_path, output_path = sys.argv[1:3]

    # Preserve ISO dates and timestamps verbatim in examples.
    class CatalogLoader(Loader):
        yaml_implicit_resolvers = {
            key: [(tag, regex) for tag, regex in rules if tag != "tag:yaml.org,2002:timestamp"]
            for key, rules in Loader.yaml_implicit_resolvers.items()
        }

    with open(input_path) as f:
        spec = yaml.load(f, Loader=CatalogLoader)
    operations = operations_for(spec)
    selected = set((Path(__file__).resolve().parents[1] / "codegen/bindings.txt").read_text().split())
    missing = selected - operations.keys()
    if missing:
        raise ValueError(f"Bindings missing from the synced CLI spec: {sorted(missing)}")

    # Capture the synced contract before adding Go-specific metadata.
    if len(sys.argv) == 4:
        write_catalog(operations, spec["components"], Path(sys.argv[3]))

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
