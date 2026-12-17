#!/usr/bin/env python3
"""Preprocess the CLI's vendored v2 spec for oapi-codegen.

The spec arrives already trimmed and reshaped for client generation. This
maps list envelopes ({items, next_page, ...}) onto Page[T], which is Go-specific.

Usage: python3 scripts/preprocess-spec.py INPUT OUTPUT BINDINGS GO_OUTPUT CATALOG
"""

import gzip
import json
from pathlib import Path
import sys
import yaml

from cli_bindings import generate
from api_spec import SpecLoader, map_list_envelopes_to_page, mark_project_lists, operations_for

Dumper = getattr(yaml, "CSafeDumper", yaml.SafeDumper)


def write_catalog(operations, components, target):
    catalog = {"operations": operations, "components": components}
    data = json.dumps(catalog, separators=(",", ":"), sort_keys=True).encode()
    # Different zlib versions may encode the same document differently.
    if not target.exists() or gzip.decompress(target.read_bytes()) != data:
        target.write_bytes(gzip.compress(data, compresslevel=9, mtime=0))


def main():
    if len(sys.argv) != 6:
        print(f"Usage: {sys.argv[0]} INPUT OUTPUT BINDINGS GO_OUTPUT CATALOG", file=sys.stderr)
        sys.exit(1)

    input_path, output_path = sys.argv[1:3]

    with open(input_path) as f:
        spec = yaml.load(f, Loader=SpecLoader)
    write_catalog(operations_for(spec), spec["components"], Path(sys.argv[5]))
    map_list_envelopes_to_page(spec)

    with open(output_path, "w") as f:
        yaml.dump(spec, f, Dumper=Dumper, allow_unicode=True, sort_keys=False, default_flow_style=False)

    mark_project_lists(spec)
    generate(spec, Path(sys.argv[3]), Path(sys.argv[4]))


if __name__ == "__main__":
    main()
