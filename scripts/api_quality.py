"""Offline review of the synced CLI spec and CLI binding candidates."""

import argparse
from collections import Counter
import json
from pathlib import Path
import yaml

from api_spec import SpecLoader, binding_shape, map_list_envelopes_to_page, mark_project_lists, operations_for


def resolve(schemas, schema):
    return schemas.get(schema.get("$ref", "").split("/")[-1], schema)


def has_example(schemas, schema, depth=0):
    if depth > 32:
        return False
    if "example" in schema:
        return True
    if "$ref" in schema:
        return has_example(schemas, resolve(schemas, schema), depth + 1)
    if any(key in schema for key in ("oneOf", "anyOf", "allOf")):
        return False
    props = schema.get("properties", {})
    required = schema.get("required", [])
    if required:
        return all(has_example(schemas, props.get(k, {}), depth + 1) for k in required)
    return any(has_example(schemas, field, depth + 1) for field in props.values())


def review(op, schemas):
    for field in ("summary", "description"):
        if not op.get(field, "").strip():
            yield f"missing {field}"
    for p in op.get("parameters", []):
        if not p.get("description"):
            yield f"missing description for {p.get('name', p.get('$ref'))}"
    media = op.get("requestBody", {}).get("content", {}).get("application/json")
    if media is not None:
        schema = media.get("schema", {})
        if ("example" not in media and not any("value" in v for v in media.get("examples", {}).values())
                and not has_example(schemas, schema)):
            yield "no default request example"
        for name, prop in resolve(schemas, schema).get("properties", {}).items():
            if not (prop.get("description") or resolve(schemas, prop).get("description")):
                yield f"missing request field description for {name}"
    for code, response in op["responses"].items():
        if not str(code).startswith("2") or str(code) in ("204", "205"):
            continue
        content = response.get("content", {})
        if not content:
            yield f"{code} has no content declaration"
        elif "application/json" in content:
            schema = content["application/json"].get("schema", {})
            model = resolve(schemas, schema)
            if not model or "$ref" in model:
                yield f"{code} has no resolved JSON model"
            for name, field in model.get("properties", {}).items():
                if field.get("type") == "number" and not field.get("format"):
                    yield f"check numeric precision for {name}"


def inspect(spec):
    map_list_envelopes_to_page(spec)
    mark_project_lists(spec)
    for key, op in sorted(operations_for(spec).items()):
        notes = list(review(op, spec["components"]["schemas"]))
        cursor = "x-rc-page-item" in op
        unsupported = []
        try:
            _, fields = binding_shape(spec, op, filters=cursor, workflow=True)
        except ValueError as error:
            shape, reason = "custom", str(error)
        else:
            unsupported = [field["unsupported"] for field in fields if "unsupported" in field]
            notes.extend(f"{issue}. Use Ignore() or handle it by hand." for issue in unsupported)
            shape = "partial" if unsupported else "flat"
            if cursor:
                shape = "cursor list"
            reason = ""
        yield dict(operationId=key, shape=shape, reason=reason, review=notes, unsupportedInputs=unsupported)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()

    with Path("docs/specs/openapi-cli.yaml").open() as f:
        rows = list(inspect(yaml.load(f, Loader=SpecLoader)))
    if args.json:
        print(json.dumps(rows, indent=2))
        return
    counts = Counter(r["shape"] for r in rows)
    limited = sum(bool(r["unsupportedInputs"]) for r in rows)
    print("## API v2 spec quality")
    print(f"{len(rows)} operations. {counts['cursor list']} cursor lists, {counts['flat']} flat shapes, "
          f"{counts['partial']} partial bodies, {counts['custom']} need custom handling. "
          f"{limited} operations have unsupported optional inputs, including list filters. "
          "Shape alone does not establish safe CLI behavior.")
    for title, field in [("CLI spec review", "review"), ("Adapter limitations", "reason")]:
        group = [r for r in rows if r[field]]
        print(f"\n<details><summary>{title} ({len(group)} operations)</summary>\n")
        for row in group:
            explanation = row["reason"] if field == "reason" else ", ".join(row["review"])
            print(f"- `{row['operationId']}`  {explanation}")
        print("\n</details>")


if __name__ == "__main__":
    main()
