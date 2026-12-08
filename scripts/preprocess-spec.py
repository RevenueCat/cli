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


def preserve_cli_model_shapes(spec):
    schemas = spec["components"]["schemas"]

    # Keep the version 1 JSON shape and accept legacy experiment responses.
    experiment = schemas["Experiment"]
    for name in ("offering_a", "offering_b", "offering_c", "offering_d", "placements"):
        experiment["properties"].pop(name, None)
    if "iteration" not in experiment["required"]:
        experiment["required"].append("iteration")

    create = schemas["CreateExperimentRequest"]
    if "primary_metric" in create["required"]:
        create["required"].remove("primary_metric")
    schemas["ExperimentResults"]["properties"]["control_variant"]["x-omitempty"] = True

    experiment["properties"]["targeting_conditions"]["x-go-type"] = "[]ExperimentCondition"
    create["properties"]["secondary_metrics"]["x-go-type"] = "[]string"
    conflict = schemas["ExperimentConflict"]
    conflict["required"] = ["id"]
    for schema, names in {
        "Experiment": ("conflicts", "secondary_metrics", "targeting_conditions"),
        "CreateExperimentRequest": ("secondary_metrics",),
        "ExperimentConflict": ("display_name",),
        "ExperimentResultsSectionMetricsItem": ("effect", "unit"),
        "OfferingSummary": ("display_name", "identifier", "paywall_id"),
        "TargetingRule": ("flow_id", "offering_id"),
    }.items():
        for name in names:
            schemas[schema]["properties"][name]["x-go-type-skip-optional-pointer"] = True
    for name in (
        "ExperimentIteration", "ExperimentIterationAudienceChange", "ExperimentIterationChange",
        "ExperimentIterationVariantChange", "ExperimentResultsSegment", "ExperimentResultsValue",
        "ExperimentVariant", "ExperimentVariantPlacementOffering", "ExperimentVariantPlacements", "PinnedAudience",
    ):
        schemas[name]["additionalProperties"] = False

    # Keep opaque fields intact, including future keys and explicit JSON nulls.
    raw_fields = {
        "CreateExperimentRequest": ("placements", "experiment_duration_settings"),
        "PinnedAudience": ("rules",),
        "ExperimentResultsValue": ("credible_interval", "lift_credible_interval"),
        "TargetingRule": ("frequency_cap",),
    }
    for schema, names in raw_fields.items():
        for name in names:
            field = schemas[schema]["properties"][name]
            field["x-go-type"] = "json.RawMessage"
            field["x-go-type-skip-optional-pointer"] = True

    statistic = schemas["ExperimentResultsStatistic"]["properties"]["variants"]
    statistic["items"]["x-go-type"] = "json.RawMessage"
    for schema, names in {
        "ExperimentResultsValue": ("change", "value"),
        "ExperimentResultsVariantStatistic": (
            "chance_to_win", "credible_interval_lower", "credible_interval_upper",
            "lift_credible_interval_lower", "lift_credible_interval_upper",
        ),
    }.items():
        for name in names:
            schemas[schema]["properties"][name]["format"] = "double"

    targeting = schemas["TargetingRule"]["properties"]
    targeting.pop("audience_rules", None)
    for name in ("conditions", "checkpoints"):
        targeting[name]["x-go-type"] = "[]any"
        targeting[name]["x-go-type-skip-optional-pointer"] = True
    for name in ("schedule", "placements"):
        targeting[name]["x-go-type"] = "any"
        targeting[name]["x-go-type-skip-optional-pointer"] = True

    # The server validates the choice of product reference. Generate one struct
    # so the CLI can edit either reference and preserve free-form store settings.
    desired_state = schemas["ProductStoreStatePlanDesiredState"]
    desired_state.pop("oneOf", None)
    props = desired_state["properties"]
    props["product_id"]["x-go-type-skip-optional-pointer"] = True
    for name in ("common", "store_state"):
        props[name]["x-go-type"] = "map[string]any"
        props[name]["x-go-type-skip-optional-pointer"] = True

    plan = schemas["ProductStoreStatePlan"]
    plan["properties"]["desired_states"]["items"] = {"$ref": "#/components/schemas/ProductStoreStatePlanDesiredState"}
    plan["properties"].pop("timestamps", None)
    if "timestamps" in plan["required"]:
        plan["required"].remove("timestamps")
    plan["properties"]["actions"]["items"]["x-go-type"] = "string"
    for name in (
        "ProductStoreStatePlan", "ProductStoreStatePlanCreated", "ProductStoreStatePlanPlanQueued",
        "ProductStoreStatePlanApplyQueued", "ProductStoreStatePlanDiscarded",
    ):
        schemas[name]["properties"]["id"]["x-go-type"] = "string"
    schemas["ProductStoreStatePlanDiscarded"]["properties"]["polling_url"] = {
        "type": "string", "x-go-type-skip-optional-pointer": True,
    }
    plan["properties"]["plan_items"]["x-go-type-skip-optional-pointer"] = True
    item = schemas["ProductStoreStatePlanPlanItemsItem"]["properties"]
    item["apply_status"]["x-go-type"] = "string"
    item["warnings"]["items"] = {"$ref": "#/components/schemas/ProductStoreStatePlanWarning"}
    for name in ("from_value", "to_value"):
        diff = schemas["ProductStoreStatePlanPlanItemsItemDiffItem"]["properties"][name]
        diff["x-go-type"] = "any"
        diff["x-go-type-skip-optional-pointer"] = True


def main():
    if len(sys.argv) != 3:
        print(f"Usage: {sys.argv[0]} INPUT OUTPUT", file=sys.stderr)
        sys.exit(1)

    input_path, output_path = sys.argv[1], sys.argv[2]
    with open(input_path) as f:
        spec = yaml.load(f, Loader=Loader)

    map_list_envelopes_to_page(spec)
    preserve_cli_model_shapes(spec)

    with open(output_path, "w") as f:
        yaml.dump(spec, f, Dumper=Dumper, allow_unicode=True, sort_keys=False, default_flow_style=False)


if __name__ == "__main__":
    main()
