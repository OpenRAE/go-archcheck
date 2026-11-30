"""Reject branch protection regressions and compare live protection outside CI."""

import copy
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import yaml

from scripts import check_config


ROOT = Path(__file__).resolve().parents[1]
REPOSITORY = "OpenRAE/go-archcheck"


# The settings of the merge queue that decision 0004 used, for mutation fixtures.
QUEUE = {
    "merge_method": "SQUASH",
    "max_entries_to_build": 5,
    "min_entries_to_merge": 1,
    "max_entries_to_merge": 5,
    "min_entries_to_merge_wait_minutes": 5,
    "grouping_strategy": "ALLGREEN",
    "check_response_timeout_minutes": 60,
}


def settings():
    """Return the committed protection baseline for mutation fixtures."""
    return json.loads((ROOT / check_config.BASELINE).read_text())


class PolicyTest(unittest.TestCase):
    def test_existing_producers_and_declared_protection_pass(self):
        check_config.check_branch_settings(ROOT, settings())

    def test_invalid_branch_settings_fail(self):
        mutations = [
            ("dev queue", lambda value: value["dev"].update(merge_queue=QUEUE)),
            ("main queue", lambda value: value["main"].update(merge_queue=QUEUE)),
            ("relaxed dev", lambda value: value["dev"]["required_status_checks"].update(strict=False)),
            ("relaxed main", lambda value: value["main"]["required_status_checks"].update(strict=False)),
            ("lost dev check", lambda value: value["dev"]["required_status_checks"]["contexts"].remove("SonarCloud")),
            ("lost gate", lambda value: value["dev"]["required_status_checks"]["contexts"].remove("maintainer-gate")),
            ("lost main check", lambda value: value["main"]["required_status_checks"]["contexts"].remove("CodeQL")),
            ("unknown dev check", lambda value: value["dev"]["required_status_checks"]["contexts"].append("Unknown")),
            ("unknown main check", lambda value: value["main"]["required_status_checks"]["contexts"].append("Unknown")),
            ("integer strict", lambda value: value["dev"]["required_status_checks"].update(strict=1)),
            ("unknown field", lambda value: value["dev"].update(ignored_setting=True)),
            ("duplicate check", lambda value: value["dev"]["required_status_checks"]["contexts"].append("Check")),
            ("no merge methods", lambda value: value["dev"].update(allowed_merge_methods=[])),
            ("unknown merge method", lambda value: value["dev"].update(allowed_merge_methods=["fast-forward"])),
            ("duplicate merge method", lambda value: value["dev"].update(allowed_merge_methods=["squash", "squash"])),
            ("undeclared merge methods", lambda value: value["main"].pop("allowed_merge_methods")),
            ("undeclared bypass", lambda value: value["dev"].pop("merge_method_bypass")),
            ("no dev bypass", lambda value: value["dev"].update(merge_method_bypass=[])),
            ("main bypass", lambda value: value["main"].update(merge_method_bypass=[check_config.ADMIN_BYPASS])),
            ("push bypass", lambda value: value["dev"]["merge_method_bypass"][0].update(bypass_mode="always")),
            ("other actor", lambda value: value["dev"]["merge_method_bypass"][0].update(actor_id=4)),
        ]
        for name, mutate in mutations:
            with self.subTest(mutation=name):
                value = settings()
                mutate(value["branches"])
                with self.assertRaises(AssertionError):
                    check_config.check_branch_settings(ROOT, value)

    def test_missing_or_malformed_data_fails(self):
        for value in ({}, {"branches": {}}, {"errors": [{"message": "denied"}]}, None):
            with self.subTest(value=value), self.assertRaises((AssertionError, TypeError)):
                check_config.check_branch_settings(ROOT, value)

    def test_offline_check_needs_no_api_access(self):
        with patch.object(check_config, "read_branch_settings") as read, \
                patch.object(sys, "stdout", io.StringIO()):
            check_config.main()
        read.assert_not_called()

    def test_live_check_compares_the_baseline(self):
        with patch.object(check_config, "read_branch_settings", return_value=settings()) as read, \
                patch.object(sys, "stdout", io.StringIO()) as output:
            check_config.main(live=REPOSITORY)
        read.assert_called_once_with(REPOSITORY)
        self.assertIn("Live GitHub protection matches the baseline", output.getvalue())
        for change in (
            lambda value: value["dev"].update(allowed_merge_methods=["merge", "squash"]),
            lambda value: value["main"].update(allowed_merge_methods=["merge"]),
        ):
            drift = settings()
            change(drift["branches"])
            with patch.object(check_config, "read_branch_settings", return_value=drift):
                with self.assertRaisesRegex(AssertionError, "Live protection differs"):
                    check_config.main(live=REPOSITORY)

    def test_each_required_producer_rejects_missing_triggers_and_nonblocking_jobs(self):
        for context, (filename, job_id) in check_config.PRODUCERS.items():
            original = yaml.safe_load((ROOT / ".github/workflows" / filename).read_text())
            mutations = [
                ("missing pull request", lambda value: value[True].pop("pull_request")),
                ("wrong branch", lambda value: value[True].update(pull_request={"branches": ["main"]})),
                ("path filter", lambda value: value[True].update(pull_request={"paths-ignore": ["CHANGELOG.md"]})),
                ("ignored branch", lambda value: value[True].update(pull_request={"branches-ignore": ["dev"]})),
                ("renamed context", lambda value: value["jobs"][job_id].update(name="Different check")),
                ("skip job", lambda value: value["jobs"][job_id].update({"if": "false"})),
                ("skip pull request", lambda value: value["jobs"][job_id].update(
                    {"if": "github.event_name != 'pull_request'"})),
                ("other repository", lambda value: value["jobs"][job_id].update(
                    {"if": "github.repository_id == '1'"})),
                ("allow failure", lambda value: value["jobs"][job_id].update({"continue-on-error": True})),
                ("allow step failure", lambda value: value["jobs"][job_id]["steps"][0].update(
                    {"continue-on-error": True})),
            ]
            for name, mutate in mutations:
                with self.subTest(context=context, mutation=name), tempfile.TemporaryDirectory() as directory:
                    root = Path(directory)
                    path = root / ".github/workflows" / filename
                    path.parent.mkdir(parents=True)
                    value = copy.deepcopy(original)
                    mutate(value)
                    path.write_text(yaml.safe_dump(value))
                    with self.assertRaises(AssertionError):
                        check_config.check_producers(root, {context}, "dev")


    def test_each_guarded_producer_requires_its_exact_condition(self):
        for context, condition in check_config.JOB_CONDITIONS.items():
            self.assertTrue(condition.startswith(check_config.UPSTREAM))
            filename, job_id = check_config.PRODUCERS[context]
            original = yaml.safe_load((ROOT / ".github/workflows" / filename).read_text())
            for name, value in (("no guard", None), ("always", "always()")):
                with self.subTest(context=context, mutation=name), tempfile.TemporaryDirectory() as directory:
                    root = Path(directory)
                    path = root / ".github/workflows" / filename
                    path.parent.mkdir(parents=True)
                    mutated = copy.deepcopy(original)
                    mutated["jobs"][job_id].pop("if", None)
                    if value is not None:
                        mutated["jobs"][job_id]["if"] = value
                    path.write_text(yaml.safe_dump(mutated))
                    with self.assertRaisesRegex(AssertionError, "must not skip its check"):
                        check_config.check_producers(root, {context}, "dev")

    def test_each_upstream_job_requires_its_exact_guard(self):
        check_config.check_upstream_jobs(ROOT)
        for (filename, job_id), condition in check_config.UPSTREAM_JOBS.items():
            self.assertTrue(condition.startswith(check_config.UPSTREAM))
            original = yaml.safe_load((ROOT / ".github/workflows" / filename).read_text())
            for name, value in (("no guard", None), ("other repository", "github.repository_id == '1'"),
                                ("always", "always()")):
                with self.subTest(job=job_id, mutation=name), tempfile.TemporaryDirectory() as directory:
                    root = Path(directory)
                    for other in {f for f, _ in check_config.UPSTREAM_JOBS}:
                        path = root / ".github/workflows" / other
                        path.parent.mkdir(parents=True, exist_ok=True)
                        path.write_text((ROOT / ".github/workflows" / other).read_text())
                    mutated = copy.deepcopy(original)
                    mutated["jobs"][job_id].pop("if", None)
                    if value is not None:
                        mutated["jobs"][job_id]["if"] = value
                    (root / ".github/workflows" / filename).write_text(yaml.safe_dump(mutated))
                    with self.assertRaisesRegex(AssertionError, "must run only upstream"):
                        check_config.check_upstream_jobs(root)


class LiveReaderTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        root = Path(temporary.name)
        stub = root / "gh"
        stub.write_text('''#!/usr/bin/env python3
import json
import os
import sys
assert sys.argv[sys.argv.index("--hostname") + 1] == "github.com"
assert sys.argv[sys.argv.index("--method") + 1] == "GET"
path = next(value for value in sys.argv if value.startswith("repos/"))
snapshot = json.loads(os.environ["TEST_SNAPSHOT"])["branches"]
if "/rulesets/" in path:
    # Rulesets 11 and 12 apply to dev, and 21 and 22 apply to main. Only ruleset 11 has the extra actor.
    ruleset = int(path.rsplit("/", 1)[1])
    actors = list(snapshot["dev" if ruleset < 20 else "main"]["merge_method_bypass"])
    if ruleset == 11:
        actors.append({"actor_type": "Integration", "actor_id": 1, "bypass_mode": "always"})
    print(json.dumps({"bypass_actors": actors}))
    sys.exit(0)
branch = "dev" if "/dev" in path else "main"
rules = "/rules/" in path
target = branch + ("_rules" if rules else "_protection")
if target == os.environ.get("FAIL_API"):
    sys.exit(1)
value = snapshot[branch]
mutation = os.environ.get("RULE_MUTATION")
if not rules:
    checks = dict(value["required_status_checks"])
    if mutation == "relaxed" or (mutation == "classic relaxed" and branch == "dev"):
        checks["strict"] = False
    checks["contexts"] = [context for context in checks["contexts"] if context != "maintainer-gate"]
    print(json.dumps({"required_status_checks": checks}))
else:
    assert "--paginate" in sys.argv and "--slurp" in sys.argv
    data = []
    if branch == "dev":
        data.append({"type": "required_status_checks", "parameters": {
            "strict_required_status_checks_policy": 1 if mutation == "malformed" else mutation == "classic relaxed",
            "required_status_checks": [{"context": "maintainer-gate"}],
        }})
        queue = json.loads(os.environ["TEST_QUEUE"])
        for _ in range({"queue": 1, "duplicate": 2}.get(mutation, 0)):
            data.append({"type": "merge_queue", "parameters": queue})
    if value["allowed_merge_methods"] is not None:
        first = 11 if branch == "dev" else 21
        data.append({"type": "pull_request", "ruleset_id": first,
                     "parameters": {"allowed_merge_methods": ["merge", "rebase", "squash"]}})
        data.append({"type": "pull_request", "ruleset_id": first + 1,
                     "parameters": {"allowed_merge_methods": value["allowed_merge_methods"]}})
    print(json.dumps([data[:1], data[1:]]))
''')
        stub.chmod(0o700)
        environment = patch.dict(os.environ, {
            "PATH": f"{root}{os.pathsep}{os.environ['PATH']}", "TEST_SNAPSHOT": json.dumps(settings()),
            "FAIL_API": "", "RULE_MUTATION": "", "TEST_QUEUE": json.dumps(QUEUE),
        })
        environment.start()
        self.addCleanup(environment.stop)
        output = patch.object(sys, "stdout", io.StringIO())
        output.start()
        self.addCleanup(output.stop)

    def test_reader_combines_classic_and_paginated_rules(self):
        self.assertEqual(check_config.read_branch_settings(REPOSITORY), settings())

    def test_each_api_failure_blocks_the_live_check(self):
        for failure in ("dev_protection", "dev_rules", "main_protection", "main_rules"):
            with self.subTest(api=failure), patch.dict(os.environ, {"FAIL_API": failure}):
                with self.assertRaises(subprocess.CalledProcessError):
                    check_config.main(live=REPOSITORY)

    def test_strict_ruleset_counts_when_classic_protection_is_relaxed(self):
        with patch.dict(os.environ, {"RULE_MUTATION": "classic relaxed"}):
            self.assertEqual(check_config.read_branch_settings(REPOSITORY), settings())

    def test_relaxed_live_protection_fails(self):
        with patch.dict(os.environ, {"RULE_MUTATION": "relaxed"}):
            with self.assertRaisesRegex(AssertionError, "dev must require strict status checks"):
                check_config.main(live=REPOSITORY)

    def test_live_merge_queue_fails(self):
        with patch.dict(os.environ, {"RULE_MUTATION": "queue"}):
            with self.assertRaisesRegex(AssertionError, "dev must stay outside the merge queue"):
                check_config.main(live=REPOSITORY)

    def test_ambiguous_or_malformed_rules_fail(self):
        for mutation in ("duplicate", "malformed"):
            with self.subTest(mutation=mutation), patch.dict(os.environ, {"RULE_MUTATION": mutation}):
                with self.assertRaises(AssertionError):
                    check_config.read_branch_settings(REPOSITORY)

    def test_invalid_repository_fails_before_api_access(self):
        with patch.object(check_config, "github_json") as read:
            with self.assertRaisesRegex(AssertionError, "Invalid repository"):
                check_config.read_branch_settings("/another/host")
        read.assert_not_called()

    def test_non_integer_ruleset_id_fails_before_api_access(self):
        with patch.object(check_config, "github_json") as read:
            with self.assertRaisesRegex(AssertionError, "Ruleset IDs must be integers"):
                check_config.merge_method_bypass(REPOSITORY, [{"type": "pull_request", "ruleset_id": "1/../2"}])
        read.assert_not_called()

    def test_invalid_json_and_timeouts_are_failures(self):
        with patch.object(check_config.subprocess, "check_output", return_value="not JSON"):
            with self.assertRaises(json.JSONDecodeError):
                check_config.github_json(f"repos/{REPOSITORY}")
        with patch.object(check_config.subprocess, "check_output", side_effect=subprocess.TimeoutExpired("gh", 30)):
            with self.assertRaises(subprocess.TimeoutExpired):
                check_config.github_json(f"repos/{REPOSITORY}")


if __name__ == "__main__":
    unittest.main()
