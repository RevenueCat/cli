from copy import deepcopy
import unittest

from api_coverage import changes


class CoverageTest(unittest.TestCase):
    def setUp(self):
        ref = {"$ref": "#/components/schemas/Note"}
        self.old = {
            "client": ["create", "show"],
            "public": ["create", "show"],
            "operations": {"create": {"requestBody": ref}, "show": {"responses": {"200": ref}}},
            "components": {"schemas": {"Note": {"properties": {
                "description": {"type": "string", "maxLength": 255}, "parent": ref,
            }}}},
        }
        self.new = deepcopy(self.old)

    def test_shared_recursive_component_and_description_field(self):
        field = self.new["components"]["schemas"]["Note"]["properties"]["description"]
        field.update(description="New wording", example="Launch")
        self.assertEqual(list(changes(self.old, self.new)), [])
        field["maxLength"] = 512
        self.assertEqual(list(changes(self.old, self.new)),
                         [("create", "contract changed"), ("show", "contract changed")])

    def test_operation_lifecycle(self):
        self.new["operations"]["list"] = {"method": "GET"}
        del self.new["operations"]["create"]
        self.new["public"].remove("show")
        self.assertEqual(list(changes(self.old, self.new)),
                         [("create", "removed"), ("list", "new"), ("show", "availability changed")])
