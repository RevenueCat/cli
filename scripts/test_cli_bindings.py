from pathlib import Path
import unittest

import yaml

from api_quality import inspect
from api_spec import SpecLoader, operations_for
from cli_bindings import adapter


class BindingTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        path = Path(__file__).resolve().parents[1] / "docs/specs/openapi-cli.yaml"
        cls.spec = yaml.load(path.read_text(), Loader=SpecLoader)
        cls.report = {r["operationId"]: r for r in inspect(cls.spec)}
        cls.ops = operations_for(cls.spec)

    def render(self, key, *args):
        return adapter(self.spec, self.ops[key], *args, imports=set())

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

    def test_unsupported_modes_fail_generation(self):
        for opts in (("custom", "filters"), ("Offerings.List", "error")):
            with self.subTest(opts=opts), self.assertRaises(ValueError):
                self.render("list-offerings", *opts)
