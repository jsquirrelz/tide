import unittest

from third_party import (LEARN_RESULT_BYTES, LEARN_TOOL, LEARN_URL, learn_captures_clean,
                         learn_catalog, learn_gateway_config, learn_world_egress)

PINNED = {"negotiated": "2025-06-18",
          "input": {"schema": {"type": "object"}, "digest": "a" * 64},
          "output": {"schema": {"type": "object"}, "digest": "b" * 64}}
UID = "0" * 8 + "-0000-4000-8000-" + "0" * 12


class LearnCatalogTests(unittest.TestCase):
    def test_catalog_pins_live_schemas_and_larger_route_class(self):
        catalog = learn_catalog(PINNED, "img@sha256:" + "c" * 64, UID, "mcp-work")
        binding = catalog[0]
        self.assertEqual(binding["protocol"], "2025-06-18")
        tool = binding["tools"][0]
        self.assertEqual((tool["server"], tool["name"]), ("learn", LEARN_TOOL))
        self.assertEqual(tool["schemaDigest"], "a" * 64)
        self.assertEqual(tool["outputSchemaDigest"], "b" * 64)
        self.assertEqual(binding["limits"], {"maxCalls": 2, "maxResultBytes": LEARN_RESULT_BYTES, "timeoutSeconds": 15})
        self.assertEqual(binding["permissions"], [{"namespace": "mcp-work", "projectUID": UID,
                                                   "role": "executor", "tools": ["learn_" + LEARN_TOOL]}])


class LearnGatewayConfigTests(unittest.TestCase):
    def test_route_authorizes_only_the_pinned_learn_tool(self):
        config = learn_gateway_config("a", UID)
        route = config["binds"][0]["listeners"][0]["routes"][0]
        rules = route["policies"]["mcpAuthorization"]["rules"]
        self.assertEqual(len(rules), 1)
        self.assertIn('mcp.tool.target == "learn"', rules[0])
        self.assertIn(LEARN_TOOL, rules[0])
        self.assertNotIn("alpha", rules[0])

    def test_route_uses_the_assessed_response_and_deadline_class(self):
        route = learn_gateway_config("b", UID)["binds"][0]["listeners"][0]["routes"][0]
        self.assertEqual(route["policies"]["buffer"]["response"]["maxBytes"], LEARN_RESULT_BYTES)
        self.assertEqual(route["policies"]["timeout"], {"requestTimeout": "15s", "backendRequestTimeout": "15s"})
        targets = route["backends"][0]["mcp"]["targets"]
        self.assertEqual([t["name"] for t in targets], ["learn"])
        self.assertEqual(targets[0]["mcp"]["host"], LEARN_URL)
        self.assertIn("2025-06-18", targets[0]["policies"]["transformations"]["request"]["replace"])
        self.assertNotIn("backendTLS", targets[0]["policies"])

    def test_project_scope_remains_pinned(self):
        route = learn_gateway_config("a", UID)["binds"][0]["listeners"][0]["routes"][0]
        self.assertIn(UID, route["policies"]["authorization"]["rules"][0])


class LearnWorldEgressTests(unittest.TestCase):
    def test_only_gateway_pods_get_bounded_public_egress(self):
        policies = learn_world_egress("mcp-ledger")
        self.assertEqual([p["metadata"]["name"] for p in policies], ["gateway-world-a", "gateway-world-b"])
        for policy in policies:
            self.assertEqual(policy["spec"]["podSelector"]["matchLabels"]["app"], policy["metadata"]["name"].replace("-world", ""))
            egress = policy["spec"]["egress"][0]
            self.assertEqual(egress["ports"], [{"protocol": "TCP", "port": 443}])
            self.assertIn("10.0.0.0/8", egress["to"][0]["ipBlock"]["except"])


class LearnCaptureTests(unittest.TestCase):
    def test_any_local_fixture_call_raises(self):
        clean = [{"method": "initialize", "mode": "alpha"}]
        self.assertTrue(learn_captures_clean(clean, []))
        with self.assertRaises(AssertionError):
            learn_captures_clean(clean + [{"method": "tools/call", "mode": "alpha"}], [])


if __name__ == "__main__":
    unittest.main()
