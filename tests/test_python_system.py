"""The system check accepts the reports of the Python producer."""

import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]
SHOP, STOCK, ORDERS = "a" * 40, "b" * 40, "c" * 40
MODEL = """\
version: "1"
units:
  - {id: shop, repo: team/shop, language: python, root: shop}
  - {id: stock, repo: team/stock, language: python, root: stock}
  - {id: orders, repo: team/orders, language: go, root: example.org/orders}
interfaces:
  - {owner: stock, id: read, imports: [stock.api]}
  - {owner: orders, id: http, service: contracts/orders/v1}
permissions:
  - {consumer: shop, provider: stock, interface: read}
services:
  - {consumer: shop, provider: orders, interface: http}
"""
# The Go producer is a separate part, so this report is a fixture.
ORDERS_REPORT = {
    "version": "1", "producer": {"name": "fixture", "version": "1"}, "unit": "orders", "revision": ORDERS,
    "scope": {"language": "go", "goos": "linux", "goarch": "amd64", "tags": [], "cgo": False, "tests": True},
    "coverage": {"status": "complete", "gaps": []}, "imports": [],
}
SERVICE = {"consumer": "shop", "provider": "orders", "interface": "http", "service": "contracts/orders/v1"}


class PythonSystemTest(unittest.TestCase):
    """Run both commands on two Python packages and one Go service."""

    @classmethod
    def setUpClass(cls):
        directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(directory.cleanup)
        cls.starchart = Path(directory.name) / "starchart"
        subprocess.run(["go", "build", "-o", cls.starchart, "./cmd/starchart"], cwd=ROOT, check=True)

    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        for package in ("shop", "stock"):
            (self.root / package).mkdir()
            (self.root / package / "__init__.py").touch()
        for module in ("api", "private"):
            (self.root / "stock" / f"{module}.py").touch()
        (self.root / "system.yaml").write_text(MODEL, encoding="utf-8")
        (self.root / "orders.json").write_text(json.dumps(ORDERS_REPORT), encoding="utf-8")

    def produce(self, package, commit, *args):
        result = subprocess.run(
            [sys.executable, ROOT / "producers/starchart_python.py",
             "--package", package, "--unit", package, "--revision", commit, *args],
            cwd=self.root, capture_output=True, text=True, check=False,
        )
        self.assertEqual((result.returncode, result.stderr), (0, ""))
        (self.root / f"{package}.json").write_text(result.stdout, encoding="utf-8")

    def check(self, client, *producer_args, bind=True):
        (self.root / "shop/client.py").write_text(client, encoding="utf-8")
        self.produce("shop", SHOP, *producer_args)
        self.produce("stock", STOCK)
        binding = {"consumer": "shop", "provider": "stock", "resolution": {
            "kind": "python", "package": "stock", "detail": "exact", "revision": STOCK}}
        args = ["-bind", json.dumps(binding)] if bind else []
        for unit, commit in (("shop", SHOP), ("stock", STOCK), ("orders", ORDERS)):
            args += ["-report", f"{unit}={unit}.json", "-expect", f"{unit}={commit}"]
        result = subprocess.run(
            [self.starchart, "system", "-model", "system.yaml", "-format", "json", *args],
            cwd=self.root, capture_output=True, text=True, check=False,
        )
        self.assertEqual(result.stderr, "")
        return result.returncode, json.loads(result.stdout)

    def test_public_import_and_declared_service(self):
        status, result = self.check("import json, urllib.request\nfrom stock import api\n", "--provider", f"stock={STOCK}")
        self.assertEqual((status, result["findings"], result["gaps"]), (0, [], []))
        self.assertEqual([(i["target"], i["interface"], i["decision"]) for i in result["imports"]],
                         [("stock.api", "read", "allow")])
        self.assertEqual(result["services"], [SERVICE])

    def test_private_import(self):
        status, result = self.check("\nfrom stock import private\n", "--provider", f"stock={STOCK}")
        self.assertEqual((status, result["gaps"]), (1, []))
        self.assertEqual([(f["rule"], f["observation"]["target"], f["observation"]["site"]) for f in result["findings"]],
                         [("private-import", "stock.private", {"path": "shop/client.py", "line": 2, "column": 1})])

    def test_collapsed_provider(self):
        status, result = self.check("import stock.api\n", bind=False)
        self.assertEqual((status, result["imports"]), (1, []))
        self.assertEqual(result["gaps"], [{
            "rule": "insufficient-detail", "unit": "shop", "provider": "stock",
            "site": {"path": "shop/client.py", "line": 1, "column": 1},
            "message": "The comparison lacks valid evidence.",
            "fix": "Supply a report with exact import targets for the provider.",
        }])

    def test_stale_provider(self):
        status, result = self.check("import stock.api\n", "--provider", f"stock={'d' * 40}")
        self.assertEqual((status, result["imports"]), (1, []))
        self.assertIn("revision-mismatch", [gap["rule"] for gap in result["gaps"]])

    def test_http_import_is_no_service_evidence(self):
        client = "import http.client\nimport importlib\nimportlib.import_module('stock.private')\n"
        status, result = self.check(client, bind=False)
        self.assertEqual((status, result["imports"], result["findings"], result["gaps"]), (0, [], [], []))
        self.assertEqual(result["services"], [SERVICE])


if __name__ == "__main__":
    unittest.main()
