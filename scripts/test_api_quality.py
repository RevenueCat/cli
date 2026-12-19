import unittest

from api_quality import has_example, inspect
from api_spec import operations_for
from cli_bindings import adapter


class SpecQualityTest(unittest.TestCase):
    def setUp(self):
        self.model = {"type": "object", "required": ["name"],
                      "properties": {"name": {"type": "string", "description": "Name", "example": "Demo"}}}
        self.op = {"operationId": "create-item", "parameters": [{"in": "path", "name": "project_id", "description": "Project", "schema": {"type": "string"}}], "summary": "Create", "description": "Create an item",
                   "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Input"}}}},
                   "responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Item"}}}}}}
        self.spec = {"paths": {"/projects/{project_id}/items": {"post": self.op}},
                     "components": {"schemas": {"Input": self.model, "Item": {"type": "object"}}}}

    def render(self):
        return adapter(self.spec, operations_for(self.spec)["create-item"], imports=set())

    def test_response_model_matches_generator(self):
        media = self.op["responses"]["200"]["content"]["application/json"]
        for schema in ({"type": "object"}, {"$ref": "#/components/schemas/Missing"}):
            with self.subTest(schema=schema):
                media["schema"] = schema
                row = next(inspect(self.spec))
                self.assertEqual(row["shape"], "custom")
                with self.assertRaises(ValueError) as exc:
                    self.render()
                self.assertEqual(row["reason"], str(exc.exception))

    def test_skip_bodyless_response_before_json_success(self):
        self.op["responses"] = {"204": {}, **self.op["responses"]}
        self.assertIn("api.Item", self.render())

    def test_flat_fields_and_documentation_are_independent(self):
        self.assertIn('bindFlag(cmd,flags.Name,"name","Name",true,', self.render())
        self.assertEqual(next(inspect(self.spec))["review"], [])
        self.model["properties"]["name"] = {"type": "string"}
        row = next(inspect(self.spec))
        self.assertEqual(row["shape"], "flat")
        self.assertIn("no default request example", row["review"])
        self.assertIn("missing request field description for name", row["review"])

    def test_published_examples(self):
        schemas = {"NoExample": {"type": "string"}}
        field = {"$ref": "#/components/schemas/NoExample", "example": "override"}
        self.assertTrue(has_example(schemas, field))
        self.assertTrue(has_example(schemas, {"properties": {"optional": field}}))
        self.assertFalse(has_example(schemas, {"oneOf": [field]}))

    def test_unsupported_optional_fields_need_an_explicit_ignore(self):
        for schema in ({"type": "object", "properties": {"text": {"type": "string"}}},
                       {"$ref": "#/components/schemas/Item"}, {"type": "array", "items": {"type": "object"}},
                       {"oneOf": [{"type": "string"}, {"type": "integer"}]}):
            with self.subTest(schema=schema):
                self.model["properties"]["config"] = schema
                code = self.render()
                self.assertIn('flags.Config.requireIgnore("config")', code)
                self.assertNotIn("input.Config", code)
                self.assertIn("input.Name", code)
                row = next(inspect(self.spec))
                self.assertEqual(row["shape"], "partial")
                self.assertTrue(any("config" in note and "Ignore()" in note for note in row["review"]))

    def test_custom_reason_matches_generator(self):
        self.model["properties"]["name"] = {"type": "object"}
        row = next(inspect(self.spec))
        self.assertEqual(row["shape"], "custom")
        with self.assertRaises(ValueError) as exc:
            self.render()
        self.assertEqual(row["reason"], str(exc.exception))

    def test_bodyless_success(self):
        self.op["responses"] = {"204": {"description": "No Content"}}
        row = next(inspect(self.spec))
        self.assertEqual(row["review"], [])
        self.assertEqual(row["reason"], "no JSON success model")
        self.op["responses"] = {"200": {}}
        self.assertIn("200 has no content declaration", next(inspect(self.spec))["review"])

    def test_missing_description_and_numeric_precision(self):
        self.op["description"] = ""
        self.spec["components"]["schemas"]["Item"]["properties"] = {"total": {"type": "number"}}
        self.assertEqual(next(inspect(self.spec))["review"],
                         ["missing description", "check numeric precision for total"])
