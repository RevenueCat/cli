"""Report missing CLI mappings and API contract changes without calling v2."""

import gzip
import json
import os
from pathlib import Path
import subprocess
import sys

CATALOG = "internal/apispec/catalog.json.gz"


def contract(catalog, operation):
    # Follow each local component once, including recursive and shared models.
    refs = {}

    def visit(value, named=False):
        if isinstance(value, list):
            return [visit(item) for item in value]
        if not isinstance(value, dict):
            return value
        # Keys in a properties map are API field names. For example, the
        # chart annotation "description" field has its own length limits.
        if named:
            return {k: visit(v) for k, v in value.items()}
        ref = value.get("$ref", "")
        if ref.startswith("#/components/") and ref not in refs:
            _, _, group, name = ref.split("/", 3)
            refs[ref] = None
            refs[ref] = visit(catalog["components"][group][name])
        return {k: visit(v, k in ("properties", "patternProperties", "$defs", "headers", "mapping"))
                for k, v in value.items() if k not in ("description", "summary", "example", "examples")}

    return visit(operation), refs


def changes(old, new):
    before, after = old["operations"], new["operations"]
    for key in sorted(before.keys() | after.keys()):
        if key not in before:
            yield key, "new"
        elif key not in after:
            yield key, "removed"
        elif contract(old, before[key]) != contract(new, after[key]):
            yield key, "contract changed"


def coverage(item):
    if item["commands"]:
        return "stable"
    if item.get("experimentalCommands"):
        return "experimental only"
    if item.get("interactiveCommands"):
        return "interactive only"
    return "unmapped"


def change_line(key, reason, entries):
    # The head tree cannot tell us which commands existed before removal.
    if reason == "removed":
        return f"- removed: `{key}`"
    item = entries[key]
    target = ", ".join(item["commands"]) or coverage(item)
    return f"- {reason}: `{key}` ({target})"


def main():
    current = json.loads(gzip.decompress(Path(CATALOG).read_bytes()))
    entries = json.load(sys.stdin)["data"]
    by_id = {item["operationId"]: item for item in entries}
    missing = sorted(key for key, item in by_id.items() if not item["commands"])
    print("## API v2 command coverage")
    print(f"{len(entries) - len(missing)} of {len(entries)} operations have stable, non-interactive commands. "
          "A mapping can cover only part of an operation.")
    base = os.getenv("BASE", "HEAD")
    parent = subprocess.check_output(["git", "rev-parse", "--verify", "--end-of-options", base + "^{commit}"]).strip().decode()
    if subprocess.check_output(["git", "ls-tree", parent, CATALOG]):
        old = json.loads(gzip.decompress(subprocess.check_output(["git", "show", f"{parent}:{CATALOG}"])))
        for key, reason in changes(old, current):
            print(change_line(key, reason, by_id))
    for item in entries:
        if item.get("note"):
            print(f'- `{item["operationId"]}`  {item["note"]}')
    print(f"\n### {len(missing)} operations without stable non-interactive commands")
    for key in missing:
        print(f"- `{key}` ({coverage(by_id[key])})")


if __name__ == "__main__":
    main()
