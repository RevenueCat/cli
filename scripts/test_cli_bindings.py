import json
from pathlib import Path
import subprocess
import tempfile
import unittest

import yaml

from api_quality import inspect
from api_spec import SpecLoader, map_list_envelopes_to_page, mark_project_lists, operations_for
from cli_bindings import adapter, generate


class BindingTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        path = Path(__file__).resolve().parents[1] / "docs/specs/openapi-cli.yaml"
        cls.spec = yaml.load(path.read_text(), Loader=SpecLoader)
        map_list_envelopes_to_page(cls.spec)
        mark_project_lists(cls.spec)
        cls.ops = operations_for(cls.spec)
        cls.report = {r["operationId"]: r for r in inspect(cls.spec)}

    def render(self, key, *args):
        return adapter(self.spec, self.ops[key], *args, imports=set())

    def test_direct_bindings_compile_against_the_synced_client(self):
        # Compile unselected candidates too, without shipping them or changing the working tree.
        root = Path(__file__).resolve().parents[1]
        selected = (root / "codegen/bindings.txt").read_text()
        bound = {parts[0] for line in selected.splitlines() if (parts := line.partition("#")[0].split())}
        direct = [key for key, op in self.ops.items()
                  if key not in bound and self.report[key]["shape"] in ("flat", "partial")
                  and all(p["in"] == "path" for p in op["parameters"])]
        with tempfile.TemporaryDirectory() as tmp:
            bindings = Path(tmp) / "bindings.txt"
            bindings.write_text(selected + "\n" + "\n".join(direct))
            candidate = Path(tmp) / "api_operations_gen.go"
            generate(self.spec, bindings, candidate)
            overlay = Path(tmp) / "overlay.json"
            original = root / "internal/cli/api_operations_gen.go"
            overlay.write_text(json.dumps({"Replace": {str(original): str(candidate)}}))
            subprocess.run(["go", "build", "-overlay", str(overlay), "./internal/cli"], cwd=root, check=True)

    def test_workflow_keeps_query_handling_in_the_service(self):
        with tempfile.TemporaryDirectory() as tmp:
            bindings = Path(tmp) / "bindings.txt"
            target = Path(tmp) / "bindings.go"
            bindings.write_text("get-flow Flows.GetWithSteps workflow\n")
            generate(self.spec, bindings, target)
            source = target.read_text()
            self.assertIn("func (flags GetFlowFlags) Register(", source)
            self.assertIn('flags.Expand.checkSource(cmd, "expand", false)', source)
            self.assertNotIn("cmd.Flags()", source)
            self.assertIn("t.client.Flows.GetWithSteps(", source)
            self.assertNotIn("input.Expand", source)

    def test_workflow_rejects_duplicate_or_empty_flag_choices(self):
        for line, error in [
            ("list-customers Customers.ListWithFilters filters workflow", "duplicate"),
            ("update-app Apps.Update workflow", "duplicate"),
            ("delete-app workflow", "no flag choices"),
        ]:
            with self.subTest(line=line), tempfile.TemporaryDirectory() as tmp:
                bindings = Path(tmp) / "bindings.txt"
                bindings.write_text(line)
                with self.assertRaisesRegex(ValueError, error):
                    generate(self.spec, bindings, Path(tmp) / "bindings.go")

    def test_handwritten_request_models_stay_custom(self):
        for key in ("create-flow", "update-flow", "update-paywall"):
            with self.subTest(key=key):
                self.assertEqual(self.report[key]["shape"], "custom")
                with self.assertRaisesRegex(ValueError, "handwritten request model"):
                    self.render(key)

    def test_nullable_enum_keeps_only_string_choices(self):
        for key in ("create-experiment", "update-experiment", "update-webhook-integration"):
            with self.subTest(key=key):
                code = self.render(key)
                self.assertIn("slices.Contains", code)
                self.assertNotIn(", null", code)
        self.assertIn("input.OfferingAId=", self.render("create-experiment"))
        self.assertIn("production, sandbox)", self.render("update-webhook-integration"))

    def test_referenced_parameters_work_for_lists_and_unselected_reads(self):
        for key in ("list-offerings", "get-integration-event-deliveries"):
            op = self.ops[key]
            project, *rest = op["parameters"]
            ref = {"$ref": "#/components/parameters/Project"}
            raw = dict(op, parameters=[ref, *rest])
            raw.pop("x-rc-page-item", None)
            spec = {"paths": {op["path"]: {"get": raw}},
                    "components": dict(self.spec["components"], parameters={"Project": project})}
            with self.subTest(key=key):
                self.assertEqual(next(inspect(spec)), self.report[key])
                self.assertEqual(operations_for(spec)[key], op)
                self.assertEqual(raw["parameters"][0], ref)

    def test_enum_path_requires_custom_binding(self):
        key = "get-integration-vendor"
        row = self.report[key]
        self.assertEqual(row["shape"], "custom")
        with self.assertRaisesRegex(ValueError, "unsupported path parameter") as error:
            self.render(key)
        self.assertEqual(row["reason"], str(error.exception))

    def test_read_uses_existing_service_names(self):
        for key, method in (("list-audiences", "Audiences.List"), ("list-prices", "Products.ListPrices"),
                            ("get-overview-metrics", "Metrics.Overview"), ("list-blocked-customers", "Customers.Blocked")):
            with self.subTest(key=key):
                self.assertIn("t.client." + method + "(", self.render(key, method))

    def test_read_cannot_dispatch_a_write(self):
        for method in ("Paywalls.Publish", "Paywalls.Unpublish", "PublishPaywall"):
            with self.subTest(method=method), self.assertRaises(ValueError):
                self.render("get-paywall", method)

    def test_required_query_has_one_reason(self):
        key = "get-audience-filter-options"
        row = self.report[key]
        self.assertEqual(row["shape"], "custom")
        with self.assertRaises(ValueError) as error:
            self.render(key, "Audiences.FilterOptions")
        self.assertEqual(row["reason"], str(error.exception))

    def test_query_flags_must_reach_the_service(self):
        with self.assertRaisesRegex(ValueError, "cursor list"):
            self.render("get-paywall", "Paywalls.Get", "filters")
        self.assertNotIn("Flags:", self.render("get-paywall", "Paywalls.Get"))
        code = self.render("list-chart-annotations", "Charts.Annotations", "filters")
        self.assertIn("input.StartDate=", code)
        self.assertIn("opts, input)", code)

    def test_service_list_ignores_unbound_optional_filters(self):
        op = self.ops["list-offerings"]
        query = {"in": "query", "name": "event_id", "schema": {"type": "string", "format": "uuid"}}
        changed = dict(op, parameters=[*op["parameters"], query])
        self.assertEqual(adapter(self.spec, changed, "Offerings.List", imports=set()),
                         self.render("list-offerings", "Offerings.List"))
        code = adapter(self.spec, changed, "Offerings.List", "filters", imports=set())
        self.assertIn('flags.EventID.requireIgnore("event_id")', code)
        self.assertNotIn('input.EventID', code)
        query["required"] = True
        with self.assertRaisesRegex(ValueError, "required query parameter"):
            adapter(self.spec, changed, "Offerings.List", imports=set())

    def test_list_classification_distinguishes_optional_filter_support(self):
        row = self.report["list-integration-event-deliveries"]
        self.assertEqual(row["shape"], "cursor list")
        self.assertIn("unsupported format event_id (uuid)", row["unsupportedInputs"])

    def test_unsupported_modes_fail_generation(self):
        for opts in (("custom", "filters"), ("Offerings.List", "error")):
            with self.subTest(opts=opts), self.assertRaises(ValueError):
                self.render("list-offerings", *opts)
