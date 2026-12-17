"""Offline review of the public API contract and CLI binding candidates."""

import argparse
from collections import Counter
import json
from pathlib import Path
import yaml

from api_spec import binding_fields, map_list_envelopes_to_page, mark_project_lists, operations_for


def resolve(schemas, schema):
    return schemas.get(schema.get("$ref", "").split("/")[-1], schema)


def has_example(schemas, schema, depth=0):
    if depth > 32:
        return False
    schema = resolve(schemas, schema)
    required = schema.get("required", [])
    return "example" in schema or bool(required) and all(
        has_example(schemas, schema.get("properties", {}).get(k, {}), depth + 1) for k in required)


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


def inspect(public, client):
    # Documentation follows the public definition. The typed client uses the
    # CLI subset when present, which can have intentionally simplified models.
    for spec in (public, client):
        map_list_envelopes_to_page(spec)
        mark_project_lists(spec)
    external, internal = operations_for(public), operations_for(client)
    for key in sorted(external.keys() | internal.keys()):
        doc = external.get(key) or internal[key]
        schemas = (public if key in external else client)["components"]["schemas"]
        op = internal.get(key) or doc
        notes = list(review(doc, schemas))
        if (op["method"], op["path"]) != (doc["method"], doc["path"]):
            notes.append("public and CLI routes differ")
        try:
            binding_fields(client if key in internal else public, op)
            shape = "cursor list" if "x-rc-page-item" in op else "flat"
            reason = ""
        except ValueError as error:
            shape, reason = "custom", str(error)
        yield dict(operationId=key, public=key in external, shape=shape, reason=reason, review=notes)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--json", action="store_true")
    args = parser.parse_args()

    def load(name):
        with Path(f"docs/specs/openapi-{name}.yaml").open() as f:
            return yaml.load(f, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))

    rows = list(inspect(load("public"), load("cli")))
    if args.json:
        print(json.dumps(rows, indent=2))
        return
    counts = Counter(r["shape"] for r in rows)
    print("## API v2 spec quality")
    print(f"{len(rows)} operations. {counts['cursor list']} cursor lists, {counts['flat']} flat shapes, "
          f"{counts['custom']} need custom handling. Shape alone does not establish safe CLI behavior.")
    for title, field, public in [("Public spec review", "review", True),
                                 ("CLI-only spec review", "review", False),
                                 ("Adapter limitations", "reason", None)]:
        group = [r for r in rows if r[field] and (public is None or r["public"] == public)]
        print(f"\n<details><summary>{title} ({len(group)} operations)</summary>\n")
        for row in group:
            explanation = row["reason"] if field == "reason" else ", ".join(row["review"])
            print(f"- `{row['operationId']}`  {explanation}")
        print("\n</details>")


if __name__ == "__main__":
    main()
