import json
import re
import unittest

import catalog


class CatalogTest(unittest.TestCase):
    def test_credential_names_are_sensitive(self):
        for key in ("TOKEVO_BILLING_OPS_TOKEN", "OPS_TOKENS", "SERVICE_TOKEN",
                    "API_KEY", "API_KEYS", "TOKEN_CURRENT", "TOKEN_PREVIOUS",
                    "TOKEN_NEXT", "INTERNAL_TOKEN", "INTERNAL_TOKENS"):
            with self.subTest(key=key):
                self.assertTrue(catalog.is_sensitive(key))
        for key in ("TOKEN_LIMIT", "TOKEN_TTL_SECONDS", "MAX_TOKENS_PER_REQUEST", "TOKEVO_ROUTING_EXPECTED_OUTPUT_TOKENS"):
            with self.subTest(key=key):
                self.assertFalse(catalog.is_sensitive(key))

    def test_routing_budget_is_a_public_integer(self):
        entry = next(e for e in catalog.build()["entries"]
                     if e["key"] == "TOKEVO_ROUTING_EXPECTED_OUTPUT_TOKENS")
        self.assertEqual("int", entry["type"])
        self.assertFalse(entry["sensitive"])

    def test_compose_passes_every_billing_setting_through(self):
        compose = (catalog.ROOT / "ee/infra/docker/compose.yml").read_text(encoding="utf-8")
        passed = set(re.findall(r"^      (TOKEVO_BILLING_[A-Z0-9_]+):", compose, re.MULTILINE))
        read = {e["runtime"] for e in catalog.build()["entries"]
                if e["service"] == "billing" and e["key"].startswith("TOKEVO_BILLING_")}
        # Only compose.dev.yml points a provider at a stand-in.
        read -= {"TOKEVO_BILLING_STRIPE_BASE_URL", "TOKEVO_BILLING_AIRWALLEX_BASE_URL"}
        self.assertEqual(set(), read - passed, "add these to tokevo-billing in compose.yml")

    def test_retirement_manifest_and_core_credentials_generate_runtime_list(self):
        contract = catalog.build()
        generated = catalog.artifacts(contract)[catalog.SERVICES / "core/internal/domain/platform/adminconfig/retired.go"]
        manifest = json.loads((catalog.ROOT / "tokevo-services/config/retired-keys.json").read_text())
        expected = set(manifest["core"] + manifest["admin"] + contract["forbidden"]["core"])
        for entry in contract["entries"]:
            if entry["service"] == "core" and entry["sensitive"]:
                expected.update((entry["key"], entry["runtime"]))
        for key in expected:
            self.assertIn(json.dumps(key), generated)


if __name__ == "__main__":
    unittest.main()
