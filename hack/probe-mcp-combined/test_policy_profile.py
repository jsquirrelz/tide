from copy import deepcopy
import unittest
from policy_profile import gateway_config
from configuration import render_gateway


class CombinedProfileTests(unittest.TestCase):
    def test_component_admission_and_resource_controls_survive_derivation(self):
        for suffix in ("a", "b"):
            base = render_gateway(suffix)
            combined = gateway_config(suffix, "00000000-0000-4000-8000-000000000001")
            route = combined["binds"][0]["listeners"][0]["routes"][0]
            original = base["binds"][0]["listeners"][0]["routes"][0]
            # The combined scope and MCP destinations differ deliberately;
            # the authenticated processor, token preservation, time checks,
            # byte/deadline/retry and frontend limits retain their pinned shape.
            projected = deepcopy(combined)
            p = projected["binds"][0]["listeners"][0]["routes"][0]
            p["backends"] = original["backends"]
            p["policies"]["authorization"] = original["policies"]["authorization"]
            p["policies"]["mcpAuthorization"] = original["policies"]["mcpAuthorization"]
            self.assertEqual(projected, base)
            self.assertIn("timestamp(int(jwt.exp)) > request.startTime", route["policies"]["authorization"]["rules"][0])
            targets = route["backends"][0]["mcp"]["targets"]
            self.assertNotEqual(targets[0]["policies"]["transformations"], targets[1]["policies"]["transformations"])
            for target in targets:
                self.assertTrue(target["mcp"]["host"].startswith("https://"))
                self.assertEqual(target["policies"]["backendTLS"]["root"], "/secrets/ca.crt")

    def test_scope_cannot_inject_policy(self):
        for identity in ('x" || true', "", "00000000-0000-4000-8000-000000000001/other"):
            with self.assertRaises(ValueError):
                gateway_config("a", identity)


if __name__ == "__main__":
    unittest.main()
