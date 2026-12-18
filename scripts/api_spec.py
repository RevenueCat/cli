"""OpenAPI shape checks shared by code generation and the CLI quality report."""

from functools import cache
from pathlib import Path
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
    # Split after capitalization so "offering_a_id" keeps the Go spelling OfferingAId.
    camel = re.sub(r"(?<![A-Za-z])[a-z]", lambda m: m[0].upper(), schema_name)
    words = re.findall(r"[A-Z0-9]+(?:[a-z0-9]+|$)", re.sub("[^a-zA-Z0-9]", "", camel))
    return "".join(w.upper() if w.upper() in INITIALISMS else w for w in words)


@cache
def handwritten_models():
    config = Path(__file__).resolve().parents[1] / "oapi-codegen.yaml"
    return set(yaml.safe_load(config.read_text())["output-options"].get("exclude-schemas", []))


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


def operation_parameters(spec, operation):
    """Expand local parameter references without modifying the client spec."""
    components = spec["components"].get("parameters", {})
    for param in operation.get("parameters", []):
        seen = set()
        while "$ref" in param:
            ref = param["$ref"]
            if ref in seen or not ref.startswith("#/components/parameters/"):
                break
            seen.add(ref)
            param = components.get(ref.split("/")[-1], param)
        yield param


def mark_project_lists(spec):
    """Mark cursor lists whose fetcher takes a project and at most one plain string ID."""
    for item in spec["paths"].values():
        op = item.get("get")
        if not op or "requestBody" in op:
            continue
        params = list(operation_parameters(spec, op))
        if any("$ref" in p for p in params):
            continue
        ids = [p for p in params if p["in"] == "path"]
        if len(ids) not in (1, 2) or ids[0]["name"] != "project_id":
            continue
        if any(p.get("schema", {}).get("type") != "string" or p["schema"].get("format") or p["schema"].get("enum") for p in ids):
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
    """Index operations by unique ID, retaining the HTTP method and path."""
    operations = {}
    for path, item in spec["paths"].items():
        for method, operation in item.items():
            if method not in {"get", "post", "put", "patch", "delete", "head", "options", "trace"}:
                continue
            key = operation["operationId"]
            if key in operations:
                raise ValueError(f"Duplicate operationId: {key}")
            entry = dict(operation, method=method.upper(), path=path)
            if "parameters" in operation:
                entry["parameters"] = list(operation_parameters(spec, operation))
            operations[key] = entry
    return operations


def success_model(spec, op):
    # Match the client template's first JSON success, skipping bodyless responses.
    for code, response in sorted(op["responses"].items(), key=lambda entry: str(entry[0])):
        media = response.get("content", {}).get("application/json")
        if not str(code).startswith("2") or not media:
            continue
        ref = media.get("schema", {}).get("$ref", "")
        name = ref.removeprefix("#/components/schemas/")
        if name == ref or name not in spec["components"]["schemas"]:
            raise ValueError("expected a referenced JSON success model in components/schemas")
        return name
    raise ValueError("no JSON success model")


def binding_shape(spec, op, *, filters=False, workflow=False):
    """Check eligibility once for the generator and the quality report."""
    if filters and "x-rc-page-item" not in op:
        raise ValueError("filters require a cursor list")
    params = op.get("parameters", [])
    ids = [p for p in params if p.get("in") == "path"]
    if not ids or ids[0]["name"] != "project_id":
        raise ValueError("expected project_id as the first path parameter")
    for p in ids:
        schema = p.get("schema", {})
        if schema.get("type") != "string" or schema.get("enum") or schema.get("format") not in (None, "uuid"):
            raise ValueError(f"unsupported path parameter {p['name']}")
    result = success_model(spec, op)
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
        name = ref.split("/")[-1]
        if name in handwritten_models():
            raise ValueError(f"handwritten request model {name}")
        body = spec["components"]["schemas"].get(name, {})
        if not body.get("properties") or any(k in body for k in ("oneOf", "allOf", "anyOf")):
            raise ValueError(f"expected a request body with named properties ({name})")
        for name, schema in body["properties"].items():
            fields.append((name, schema, dict(schema, required=name in body.get("required", []))))
    elif not filters:
        if any(meta.get("required") for _, _, meta in fields):
            raise ValueError("required query parameter needs a handwritten command")
        # Adapters leave optional queries to the service. Workflows can declare their sources.
        if not workflow:
            return result, []
    inputs = []
    for name, schema, meta in fields:
        required = bool(meta.get("required"))
        try:
            kind, choices = flag_type(name, schema)
        except ValueError as error:
            if required:
                raise
            # Keep the field in the choice struct without emitting a flag or assignment.
            inputs.append(dict(name=name, unsupported=str(error)))
            continue
        inputs.append(dict(name=name, kind=kind, required=required,
                           help=meta.get("description", ""), choices=choices))
    return result, inputs


def flag_type(name, schema):
    if any(k in schema for k in ("$ref", "oneOf", "allOf", "anyOf")):
        raise ValueError(f"unsupported field {name} (referenced or composite schema)")
    kind = schema.get("type")
    if kind == ["string", "null"]:
        kind = "string"
    if kind == "array" and schema.get("items", {}).get("type") == "string":
        kind = "strings"
        schema = schema["items"]
    if kind not in ("string", "strings", "boolean", "integer"):
        reason = kind or "unknown type"
        raise ValueError(f"unsupported field {name} ({reason})")
    fmt = schema.get("format")
    if fmt == "date" and kind == "string":
        kind = "date"
    elif fmt in ("int32", "int64") and kind == "integer":
        kind = fmt
    elif fmt:
        raise ValueError(f"unsupported format {name} ({fmt})")
    choices = schema.get("enum", [])
    if choices:
        # A nullable string can be omitted. JSON null is not a literal CLI choice.
        if schema.get("type") == ["string", "null"]:
            choices = [v for v in choices if v is not None]
        if kind not in ("string", "strings") or not choices or not all(isinstance(v, str) for v in choices):
            raise ValueError(f"unsupported enum {name} ({kind})")
    return kind, choices
