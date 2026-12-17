from copy import deepcopy
import unittest

from api_quality import inspect
from api_spec import binding_fields


class SpecQualityTest(unittest.TestCase):
    def setUp(self):
        self.model = {"type": "object", "required": ["name"],
                      "properties": {"name": {"type": "string", "description": "Name", "example": "Demo"}}}
        self.op = {"operationId": "create-item", "summary": "Create", "description": "Create an item",
                   "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Input"}}}},
                   "responses": {"200": {"content": {"application/json": {"schema": {"type": "object"}}}}}}
        self.spec = {"paths": {"/projects/{project_id}/items": {"post": self.op}},
                     "components": {"schemas": {"Input": self.model}}}
        self.empty = {"paths": {}, "components": {"schemas": {}}}

    def test_flat_fields_and_documentation_are_independent(self):
        self.assertTrue(binding_fields(self.spec, self.op)[0]["required"])
        self.assertEqual(next(inspect(self.spec, self.empty))["review"], [])
        self.model["properties"]["name"] = {"type": "string"}
        row = next(inspect(self.spec, self.empty))
        self.assertEqual(row["shape"], "flat")
        self.assertIn("no default request example", row["review"])
        self.assertIn("missing request field description for name", row["review"])

    def test_custom_reason_matches_generator(self):
        self.model["properties"]["name"] = {"type": "object"}
        row = next(inspect(self.empty, self.spec))
        self.assertEqual(row["shape"], "custom")
        self.assertFalse(row["public"])
        with self.assertRaises(ValueError) as exc:
            binding_fields(self.spec, self.op)
        self.assertEqual(row["reason"], str(exc.exception))

    def test_bodyless_success(self):
        self.op["responses"] = {"204": {"description": "No Content"}}
        row = next(inspect(self.spec, self.empty))
        self.assertEqual(row["review"], [])
        self.assertEqual(row["reason"], "no JSON success model")
        self.op["responses"] = {"200": {}}
        self.assertIn("200 has no content declaration", next(inspect(self.spec, self.empty))["review"])

    def test_public_contract_wins_for_review(self):
        client = deepcopy(self.spec)
        self.op["description"] = ""
        self.op["responses"]["200"]["content"]["application/json"]["schema"]["properties"] = {"total": {"type": "number"}}
        self.assertEqual(next(inspect(self.spec, client))["review"],
                         ["missing description", "check numeric precision for total"])
