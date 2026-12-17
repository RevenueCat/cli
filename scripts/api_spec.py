"""OpenAPI shape checks shared by code generation and the CLI quality report."""

import re
import yaml


Loader = getattr(yaml, "CSafeLoader", yaml.SafeLoader)


# Preserve ISO dates and timestamps verbatim in examples.
class SpecLoader(Loader):
    yaml_implicit_resolvers = {
        key: [(tag, regex) for tag, regex in rules if tag != "tag:yaml.org,2002:timestamp"]
        for key, rules in Loader.yaml_implicit_resolvers.items()
    }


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


def mark_project_lists(spec):
    # Project lists may have one extra string ID.
    # Other endpoints keep their ordinary generated client methods.
    for item in spec["paths"].values():
        op = item.get("get")
        if not op or "requestBody" in op:
            continue
        params = op.get("parameters", [])
        ids = [p for p in params if p["in"] == "path"]
        if len(ids) not in (1, 2) or ids[0]["name"] != "project_id":
            continue
        if any(p["schema"].get("type") != "string" or p["schema"].get("format") for p in ids):
            continue
        query = {p["name"] for p in params if p["in"] == "query"}
        if not {"limit", "starting_after"} <= query or any(p.get("required") for p in params if p["in"] != "path"):
            continue
        response = op["responses"].get("200", {}).get("content", {}).get("application/json", {})
        ref = response.get("schema", {}).get("$ref", "").split("/")[-1]
        page = spec["components"]["schemas"].get(ref, {}).get("x-go-type", "")
        if page.startswith("Page["):
            op["x-rc-page-item"] = page[5:-1]


def operations_for(spec):
    # Keep the original schemas for offline discovery, before applying Go types.
    # An operation ID must identify one method and path.
    operations = {}
    for path, item in spec["paths"].items():
        for method, operation in item.items():
            if method not in {"get", "post", "put", "patch", "delete", "head", "options", "trace"}:
                continue
            key = operation["operationId"]
            if key in operations:
                raise ValueError(f"Duplicate operationId: {key}")
            operations[key] = dict(operation, method=method.upper(), path=path)
    return operations


def binding_fields(spec, op, *, filters=False):
    """Return flag metadata or explain why the typed adapter cannot bind this operation."""
    if filters and "x-rc-page-item" not in op:
        raise ValueError("filters require a cursor list")
    params = op.get("parameters", [])
    ids = [p for p in params if p.get("in") == "path"]
    if not ids or ids[0]["name"] != "project_id":
        raise ValueError("expected project_id as the first path parameter")
    for p in ids:
        schema = p.get("schema", {})
        if schema.get("type") != "string" or schema.get("format") not in (None, "uuid"):
            raise ValueError(f"unsupported path parameter {p['name']}")
    if not any("schema" in r.get("content", {}).get("application/json", {})
               for code, r in op["responses"].items() if str(code).startswith("2")):
        raise ValueError("no JSON success model")
    fields = []
    for p in params:
        if p.get("in") == "path":
            continue
        if p.get("in") != "query":
            raise ValueError(f"unsupported parameter {p.get('name', p.get('$ref'))}")
        if "x-rc-page-item" in op and p["name"] in ("limit", "starting_after"):
            continue
        fields.append((p["name"], p.get("schema", {}), p))
    if "requestBody" in op:
        if fields:
            raise ValueError("mixed query and request body")
        media = op["requestBody"].get("content", {}).get("application/json", {})
        ref = media.get("schema", {}).get("$ref", "")
        if not ref.startswith("#/components/schemas/"):
            raise ValueError("expected a referenced JSON request model")
        body = spec["components"]["schemas"].get(ref.split("/")[-1], {})
        if not body.get("properties") or any(k in body for k in ("oneOf", "allOf", "anyOf")):
            raise ValueError(f"expected a flat request body ({ref.split('/')[-1]})")
        for name, schema in body["properties"].items():
            fields.append((name, schema, dict(schema, required=name in body.get("required", []))))
    elif "x-rc-page-item" not in op:
        if any(meta.get("required") for _, _, meta in fields):
            raise ValueError("required query parameter needs a handwritten command")
        # Single-resource services own optional expansions. Never advertise flags for them.
        return []
    inputs = []
    for name, schema, meta in fields:
        kind = schema.get("type")
        if kind == ["string", "null"]:
            kind = "string"
        if kind == "array" and schema.get("items", {}).get("type") == "string":
            kind = "strings"
            schema = schema["items"]
        if kind not in ("string", "strings", "boolean", "integer"):
            reason = kind or schema.get("$ref", "composite schema")
            raise ValueError(f"unsupported field {name} ({reason})")
        fmt = schema.get("format")
        if fmt == "date" and kind == "string":
            kind = "date"
        elif fmt in ("int32", "int64") and kind == "integer":
            kind = fmt
        elif fmt:
            raise ValueError(f"unsupported format {name} ({fmt})")
        if schema.get("enum") and kind not in ("string", "strings"):
            raise ValueError(f"unsupported enum {name} ({kind})")
        inputs.append(dict(name=name, kind=kind, required=bool(meta.get("required")),
                           help=meta.get("description", ""), choices=schema.get("enum", [])))
    return inputs
