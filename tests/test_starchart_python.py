"""The Python producer maps Grimp imports to version 1 import reports."""

import io
import json
import logging
import os
import re
import shutil
import subprocess
import sys
import tempfile
import tomllib
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

from producers import starchart_python


ROOT = Path(__file__).resolve().parents[1]
CONSUMER, PROVIDER = "a" * 40, "b" * 40
MARK = "open({!r}, 'w').close()\n"


class ProducerCase(unittest.TestCase):
    """Run the producer in this process on temporary packages."""

    def setUp(self):
        self.root = Path(self.enterContext(tempfile.TemporaryDirectory())).resolve()
        self.enterContext(patch.object(sys, "path", sys.path.copy()))
        self.enterContext(patch.dict(sys.modules))
        self.addCleanup(logging.disable, logging.NOTSET)

    def write(self, files, source="src"):
        for name, text in files.items():
            path = self.root / source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")

    def run_main(self, *args):
        stdout, stderr = io.StringIO(), io.StringIO()
        with redirect_stdout(stdout), redirect_stderr(stderr):
            try:
                status = starchart_python.main(args)
            except SystemExit as stop:
                status = stop.code
        return status, stdout.getvalue(), stderr.getvalue()

    def produce(self, *extra, package="shop", sources=("src",)):
        args = ["--package", package, "--unit", "shop", "--revision", CONSUMER]
        for source in sources:
            args += ["--source", str(self.root / source)]
        return self.run_main(*args, *extra)

    def report(self, *extra, **options):
        status, stdout, stderr = self.produce(*extra, **options)
        self.assertEqual(status, 0, stderr)
        self.messages = stderr
        return json.loads(stdout)

    def provider_report(self, statement):
        """Give the report for one consumer statement and the stock provider."""
        self.write({"shop/__init__.py": statement, "stock/__init__.py": "", "stock/api.py": ""})
        return self.report("--provider", f"stock={PROVIDER}")

    def targets(self, report):
        return [(i["target"], i["resolution"]["package"], i["resolution"]["detail"]) for i in report["imports"]]

    def assert_failure(self, result, *words):
        status, stdout, stderr = result
        self.assertEqual((status, stdout), (1, ""), stderr)
        self.assertTrue(stderr.startswith("starchart_python: "), stderr)
        for word in words:
            self.assertIn(word, stderr)
        self.assertNotIn(str(self.root), stderr)
        self.assertNotIn("Traceback", stderr)


class EvidenceTest(ProducerCase):
    """Check the targets, sites and detail of the import evidence."""

    def test_exact_provider_import(self):
        self.write({"shop/__init__.py": "", "shop/client.py": "x = 'é'; import stock.api\n",
                    "stock/__init__.py": "", "stock/api.py": ""})
        report = self.report("--provider", f"stock={PROVIDER}")
        self.assertEqual(report["imports"], [{
            "source": "shop.client", "target": "stock.api",
            "site": {"path": "shop/client.py", "line": 1, "column": 11},
            "resolution": {"kind": "python", "package": "stock", "detail": "exact", "revision": PROVIDER},
        }])
        self.assertEqual(report["producer"], {"name": "starchart-python", "version": starchart_python.VERSION})
        self.assertEqual((report["version"], report["unit"], report["revision"]), ("1", "shop", CONSUMER))
        self.assertEqual(report["scope"], {
            "language": "python", "interpreter": sys.version.split()[0], "platform": sys.platform, "tests": True})

    def test_two_source_directories(self):
        self.write({"shop/__init__.py": "from stock import api, VALUE\n"})
        self.write({"stock/__init__.py": "", "stock/api.py": ""}, source="other")
        report = self.report("--provider", f"stock={PROVIDER}", sources=("src", "other"))
        self.assertEqual(self.targets(report), [("stock", "stock", "exact"), ("stock.api", "stock", "exact")])

    def test_same_unit_import_has_no_revision(self):
        self.write({"shop/__init__.py": "from . import util, VALUE\n", "shop/util.py": "from .util import x\n"})
        report = self.report()
        self.assertEqual({t for t in self.targets(report)},
                         {("shop", "shop", "exact"), ("shop.util", "shop", "exact")})
        self.assertFalse(any("revision" in i["resolution"] for i in report["imports"]))

    def test_external_packages_are_collapsed(self):
        self.write({"shop/__init__.py": "import json, urllib.request\n"})
        self.assertEqual(self.targets(self.report()),
                         [("json", "json", "collapsed"), ("urllib", "urllib", "collapsed")])

    def test_provider_without_flag_is_collapsed(self):
        self.write({"shop/__init__.py": "import stock.api\n", "stock/__init__.py": "", "stock/api.py": ""})
        self.assertEqual(self.targets(self.report()), [("stock", "stock", "collapsed")])

    def test_absent_submodule_is_collapsed(self):
        for statement in ("import stock.absent.deep", "from stock.absent import x"):
            with self.subTest(statement):
                self.assertEqual(self.targets(self.provider_report(statement)), [("stock", "stock", "collapsed")])

    def test_extension_module_is_collapsed(self):
        self.write({"stock/fast.so": "", "stock/api.so": "", "stock/data/x.py": ""})
        for statement, target in (("from stock import fast", "stock"), ("from stock import data", "stock"),
                                  ("from stock import api", "stock.api")):
            with self.subTest(statement):
                self.assertEqual(self.targets(self.provider_report(statement)), [(target, "stock", "collapsed")])

    def test_star_import_is_collapsed(self):
        report = self.provider_report("from stock import *\nfrom stock.api import *\n")
        self.assertEqual(self.targets(report), [("stock", "stock", "collapsed"), ("stock.api", "stock", "exact")])

    def test_star_import_of_unscanned_submodule_is_collapsed(self):
        self.write({"stock/sub/__init__.py": "", "stock/sub/fast.so": ""})
        report = self.provider_report("from stock.sub import *\n")
        self.assertEqual(self.targets(report), [("stock.sub", "stock", "collapsed")])

    def test_namespace_package(self):
        self.write({"team/shop/__init__.py": "from team.stock import api\nfrom ..stock import api\n",
                    "team/stock/__init__.py": "", "team/stock/api.py": ""})
        report = self.report("--provider", f"team.stock={PROVIDER}", package="team.shop")
        self.assertEqual(self.targets(report), [("team.stock.api", "team.stock", "exact")] * 2)
        self.assertEqual(report["imports"][0]["site"]["path"], "team/shop/__init__.py")

    def test_omitted_import_is_collapsed(self):
        self.write({"team/shop/__init__.py": "import team\nfrom team import *\nfrom team import absent\n",
                    "team/stock/__init__.py": ""})
        for extra in ((), ("--provider", f"team.stock={PROVIDER}")):
            with self.subTest(extra):
                report = self.report(*extra, package="team.shop")
                self.assertEqual([(i["target"], i["site"]["line"], i["resolution"]["detail"]) for i in report["imports"]],
                                 [("team", 1, "collapsed"), ("team", 2, "collapsed"), ("team.absent", 3, "collapsed")])

    def test_dynamic_import_is_not_reported(self):
        self.write({"shop/__init__.py": "import importlib\nimportlib.import_module('stock.api')\n__import__('stock')\n"})
        self.assertEqual(self.targets(self.report()), [("importlib", "importlib", "collapsed")])


class CoverageTest(ProducerCase):
    """Check that ignored files and statements never give complete coverage."""

    def test_complete_coverage(self):
        self.write({"shop/__init__.py": "", "shop/data.txt": "", "shop/__pycache__/x.cpython-314.pyc": "",
                    "shop/a.py": "import os\nif os:\n  from typing import Any\ndef f():\n  import re\n"})
        report = self.report()
        self.assertEqual(report["coverage"], {"status": "complete", "gaps": []})
        self.assertEqual([i["target"] for i in report["imports"]], ["os", "typing", "re"])
        self.assertEqual(self.messages, "")

    def test_unscanned_files_give_a_gap(self):
        for name in ("fast.so", "a.b.py", "é.py", "class.py", "my-script.py", "plain/x.py"):
            with self.subTest(name), tempfile.TemporaryDirectory(dir=self.root) as source:
                self.write({"shop/__init__.py": "", f"shop/{name}": "import os\n"}, source=source)
                with patch.object(sys, "path", sys.path.copy()):
                    report = self.report(sources=(source,))
                self.assertEqual(report["coverage"], {"status": "incomplete", "gaps": ["unscanned-file"]})
                self.assertEqual(report["imports"], [])
                shown = f"shop/{name}".encode("unicode_escape").decode()
                self.assertIn(f"starchart_python: unscanned-file: {shown}", self.messages)

    def test_source_below_cache_directory_is_not_skipped(self):
        for name in ("hidden.py", "hidden.pyc", "hidden.so"):
            for init in ("shop/__pycache__/__init__.py", "shop/a.py"):
                with self.subTest(name, init=init), tempfile.TemporaryDirectory(dir=self.root) as source:
                    self.write({"shop/__init__.py": "", init: "", f"shop/__pycache__/{name}": "import stock.private\n"},
                               source=source)
                    with patch.object(sys, "path", sys.path.copy()):
                        report = self.report(sources=(source,))
                    seen = name == "hidden.py" and init != "shop/a.py"
                    self.assertEqual(self.targets(report), [("stock", "stock", "collapsed")] if seen else [])
                    self.assertEqual(report["coverage"]["gaps"], [] if seen else ["unscanned-file"])

    def test_unusual_attribute_name_is_supported(self):
        report = self.provider_report("from stock.api import café\n")
        self.assertEqual(self.targets(report), [("stock.api", "stock", "exact")])
        self.assertEqual(report["coverage"]["status"], "complete")

    def test_unusual_submodule_name_is_collapsed(self):
        # The second name has a combining accent, which Python normalizes in the statement only.
        for name in ("café", "cafe\u0301"):
            with self.subTest(ascii(name)):
                self.write({f"stock/{name}.py": ""})
                self.assertEqual(self.targets(self.provider_report("from stock import café\n")),
                                 [("stock", "stock", "collapsed")])
                (self.root / f"src/stock/{name}.py").unlink()

    def test_unusual_subpackage_name_is_collapsed(self):
        self.write({"stock/café/__init__.py": ""})
        for statement in ("from stock import café, VALUE\n", "from stock import VALUE; from stock import café\n"):
            with self.subTest(ascii(statement)):
                self.assertIn(("stock", "stock", "collapsed"), self.targets(self.provider_report(statement)))

    def test_files_with_one_module_name_give_a_gap(self):
        for names in (("x.y.py", "x/__init__.py", "x/y.py"), ("x.y/__init__.py", "x/__init__.py", "x/y.py"),
                      ("x.py", "x/__init__.py")):
            with self.subTest(names), tempfile.TemporaryDirectory(dir=self.root) as source:
                self.write({"shop/__init__.py": "", **{f"shop/{name}": "import os\n" for name in names}}, source=source)
                with patch.object(sys, "path", sys.path.copy()):
                    report = self.report(sources=(source,))
                self.assertEqual(report["coverage"]["gaps"], ["unscanned-file"])
                self.assertIn(f"starchart_python: unscanned-file: shop/{names[0]}\n", self.messages)

    def test_unsupported_submodule_names_give_a_gap(self):
        for files in ({}, {"stock/café.py": ""}):
            self.write(files)
            for statement in ("import stock.café", "from stock.café import x"):
                with self.subTest(statement, files=files):
                    report = self.provider_report(statement)
                    self.assertEqual((report["imports"], report["coverage"]["gaps"]), ([], ["unsupported-import"]))

    def test_unsupported_imports_give_a_gap(self):
        self.write({"shop/__init__.py": "", "shop/a.py": "import os\n\nimport café\nfrom ... import x\n"})
        report = self.report()
        self.assertEqual(report["coverage"], {"status": "incomplete", "gaps": ["unsupported-import"]})
        self.assertEqual([i["target"] for i in report["imports"]], ["os"])
        self.assertIn("starchart_python: unsupported-import: shop/a.py:3", self.messages)
        self.assertIn("starchart_python: unsupported-import: shop/a.py:4", self.messages)

    def test_diagnostic_escapes_file_name(self):
        self.write({"shop/__init__.py": "", "shop/a\x1b[31m.b.py": ""})
        self.report()
        self.assertEqual(self.messages, "starchart_python: unscanned-file: shop/a\\x1b[31m.b.py\n")


class ProtectionTest(ProducerCase):
    """Check the package lookup and the failure output."""

    def test_source_code_does_not_run(self):
        marker = self.root / "marker"
        run = MARK.format(str(marker))
        self.write({"shop/__init__.py": run + "import stock\n", "shop/__main__.py": run, "stock/__init__.py": run,
                    "json.py": run, "conftest.py": run, "sitecustomize.py": run})
        report = self.report("--provider", f"stock={PROVIDER}")
        self.assertEqual(self.targets(report), [("stock", "stock", "exact")])
        self.assertFalse(marker.exists())

    def test_files_beside_the_script_do_not_run(self):
        self.write({"src/shop/__init__.py": "import os\n"}, source=".")
        run = MARK.format(str(self.root / "marker"))
        self.write({name: run for name in ("json.py", "argparse.py", "grimp.py")}, source=".")
        script = self.root / "starchart_python.py"
        shutil.copyfile(ROOT / "producers/starchart_python.py", script)
        result = subprocess.run(
            [sys.executable, script, "--package", "shop", "--unit", "shop", "--revision", CONSUMER, "--source", "src"],
            cwd=self.root, capture_output=True, text=True, check=False,
        )
        self.assertEqual((result.returncode, result.stderr), (0, ""))
        self.assertEqual(self.targets(json.loads(result.stdout)), [("os", "os", "collapsed")])
        self.assertFalse((self.root / "marker").exists())

    def test_unreadable_directory_writes_no_report(self):
        self.write({"shop/__init__.py": "", "shop/hidden/__init__.py": "import stock\n"})
        hidden = str(self.root / "src/shop/hidden")
        scan = os.scandir

        def deny(path):
            if os.fspath(path) == hidden:
                raise PermissionError(13, "denied", hidden)
            return scan(path)

        with patch.object(os, "scandir", deny):
            self.assert_failure(self.produce(), "shop/hidden")
        with patch.object(Path, "is_file", side_effect=PermissionError(13, "denied", hidden)):
            self.assert_failure(self.produce(), "source directories")

    def test_regular_parent_is_rejected(self):
        marker = self.root / "marker"
        for parent in ("team/__init__.py", "team.py"):
            with self.subTest(parent), tempfile.TemporaryDirectory(dir=self.root) as source:
                self.write({parent: MARK.format(str(marker)), "team/shop/__init__.py": ""}, source=source)
                self.assert_failure(self.produce(package="team.shop", sources=(source,)), "team.shop", "namespace")
                self.assertFalse(marker.exists())

    def test_symbolic_link_is_rejected(self):
        self.write({"secret.py": "import os\n", "stock/__init__.py": ""}, source="outside")
        for link, target in (("shop/link.py", "secret.py"), ("shop/link", "stock"), ("stock", "stock")):
            with self.subTest(link), tempfile.TemporaryDirectory(dir=self.root) as source:
                self.write({"shop/__init__.py": ""}, source=source)
                (self.root / source / link).symlink_to(self.root / "outside" / target)
                extra = ("--provider", f"stock={PROVIDER}") if link == "stock" else ()
                self.assert_failure(self.produce(*extra, sources=(source,)), link, "symbolic link")

    def test_installed_package_is_rejected(self):
        self.write({"shop/__init__.py": "", "json/__init__.py": ""})
        self.assert_failure(self.produce("--provider", f"json={PROVIDER}"), "json", "another copy")
        self.assert_failure(self.produce("--provider", f"email={PROVIDER}"), "email", "__init__.py")

    def test_package_needs_one_source(self):
        self.write({"shop/__init__.py": ""})
        self.write({"shop/__init__.py": ""}, source="other")
        self.assert_failure(self.produce(sources=("src", "other")), "shop", "one source directory")

    def test_syntax_error_writes_no_report(self):
        for name in ("shop", "stock"):
            for text in ("import os\nSECRET = = 1\n", "x = '\0'\n"):
                with self.subTest(name=name, text=text), tempfile.TemporaryDirectory(dir=self.root) as source:
                    self.write({"shop/__init__.py": "", "stock/__init__.py": "", f"{name}/bad.py": text}, source=source)
                    with patch.object(sys, "path", sys.path.copy()):
                        result = self.produce("--provider", f"stock={PROVIDER}", sources=(source,))
                    self.assert_failure(result, f"{name}/bad.py")
                    self.assertNotIn("SECRET", result[2])

    def test_invalid_encoding_writes_no_report(self):
        self.write({"shop/__init__.py": ""})
        (self.root / "src/shop/bad.py").write_bytes(b"x = '\xff'\n")
        self.assert_failure(self.produce(), "shop/bad.py")

    @unittest.skipUnless(Path("/dev/full").exists(), "needs /dev/full")
    def test_write_failure_is_reported(self):
        self.write({"shop/__init__.py": ""})
        with open("/dev/full", "w", encoding="utf-8") as full:
            result = subprocess.run(
                [sys.executable, ROOT / "producers/starchart_python.py", "--package", "shop", "--unit", "shop",
                 "--revision", CONSUMER, "--source", self.root / "src"],
                stdout=full, stderr=subprocess.PIPE, text=True, check=False,
            )
        self.assertEqual((result.returncode, result.stderr), (1, "starchart_python: cannot write the report\n"))


class CommandTest(ProducerCase):
    """Check the help, the usage errors and the declared versions."""

    def test_help(self):
        status, stdout, stderr = self.run_main("--help")
        self.assertEqual((status, stderr), (0, ""))
        for text in ("--package", "--unit", "--revision", "--source", "--provider", "exit status", "dynamic imports"):
            self.assertIn(text, stdout)

    def test_usage_errors(self):
        self.write({"shop/__init__.py": ""})
        valid = {"--package": "shop", "--unit": "shop", "--revision": CONSUMER, "--source": str(self.root / "src")}
        for flag, value in (
            ("--package", "sh-op"), ("--package", "class"), ("--package", "shop."), ("--package", "é"),
            ("--unit", "Shop"), ("--unit", "shop\n"), ("--unit", "s" * 64),
            ("--revision", "a" * 39), ("--revision", "0" * 40), ("--revision", CONSUMER + "\n"), ("--revision", "A" * 40),
            ("--source", str(self.root / "absent")),
            ("--provider", "stock"), ("--provider", "stock=main"), ("--provider", f"-x={PROVIDER}"),
            ("--provider", f"shop={PROVIDER}"), ("--provider", f"shop.sub={PROVIDER}"),
        ):
            with self.subTest(flag=flag, value=value):
                status, stdout, stderr = self.run_main(*(f"{k}={v}" for k, v in {**valid, flag: value}.items()))
                self.assertEqual((status, stdout), (2, ""), stderr)
                self.assertIn("usage: ", stderr)
        self.assertEqual(self.run_main()[0], 2)
        self.assertEqual(self.produce("--provider", f"stock={PROVIDER}", "--provider", f"stock={PROVIDER}")[0], 2)

    def test_grimp_versions_agree(self):
        source = (ROOT / "producers/starchart_python.py").read_text(encoding="utf-8")
        block = re.search(r"(?m)^# /// script\n((?:#.*\n)+?)# ///$", source)[1]
        script = tomllib.loads("".join(line[2:] for line in block.splitlines(keepends=True)))
        project = tomllib.loads((ROOT / "pyproject.toml").read_text(encoding="utf-8"))["project"]
        self.assertEqual(script["dependencies"], [d for d in project["dependencies"] if d.startswith("grimp")])

    def test_release_updates_producer_version(self):
        manifest = json.loads((ROOT / ".release-please-manifest.json").read_text(encoding="utf-8"))
        config = json.loads((ROOT / "release-please-config.json").read_text(encoding="utf-8"))
        source = (ROOT / "producers/starchart_python.py").read_text(encoding="utf-8")
        self.assertIn(f'VERSION = "{manifest["."]}"  # x-release-please-version\n', source)
        self.assertIn("producers/starchart_python.py", config["packages"]["."]["extra-files"])


if __name__ == "__main__":
    unittest.main()
