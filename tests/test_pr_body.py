"""PR body checks protect required context while allowing dependency updates."""

import io
import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from scripts.check_pr_body import check_pr_body, is_branch_sync, main


VALID_BODY = """## Summary
Bootstraps repository checks.

## Related Issues
Refs #123

## ADR Impact
No ADR required.

## Test Plan
make check passed.
"""
REPOSITORY = {"full_name": "OpenRAE/go-archcheck"}


def pull_request(base, head, head_repository=REPOSITORY, body=""):
    """Return the pull request part of a GitHub event."""
    return {
        "body": body, "user": {"login": "contributor"},
        "base": {"ref": base, "repo": REPOSITORY}, "head": {"ref": head, "repo": head_repository},
    }


class PullRequestBodyTest(unittest.TestCase):
    """Exercise a completed body and the two common incomplete cases."""

    def test_complete_body_passes(self):
        self.assertEqual(check_pr_body(VALID_BODY, "contributor"), [])

    def test_no_linked_issue_passes(self):
        self.assertEqual(check_pr_body(VALID_BODY.replace("Refs #123", "None"), "contributor"), [])

    def test_empty_template_fails(self):
        body = "\n".join(f"## {name}\n<!-- Fill in -->" for name in ("Summary", "Related Issues", "ADR Impact", "Test Plan"))
        self.assertIn("Fill in ## Summary", check_pr_body(body, "contributor"))

    def test_issue_link_is_required(self):
        self.assertIn("## Related Issues must link an issue number or say None", check_pr_body(VALID_BODY.replace("Refs #123", "See issue"), "contributor"))

    def test_issue_link_in_comment_does_not_count(self):
        body = VALID_BODY.replace("Refs #123", "<!-- Refs #123 -->\nSee issue")
        self.assertIn("## Related Issues must link an issue number or say None", check_pr_body(body, "contributor"))

    def test_dependabot_body_uses_dependency_workflow(self):
        self.assertEqual(check_pr_body("", "dependabot[bot]"), [])

    def test_branch_syncs_in_this_repository_skip_the_body(self):
        for base, head in (
            ("main", "dev"),
            ("main", "release-please--branches--main--components--go-archcheck"),
            ("dev", "sync/main-to-dev"),
        ):
            with self.subTest(base=base, head=head):
                self.assertTrue(is_branch_sync(pull_request(base, head)))

    def test_other_pull_requests_need_the_body(self):
        for base, head, repository in (
            ("dev", "feature", REPOSITORY),
            ("main", "feature", REPOSITORY),
            ("dev", "main", REPOSITORY),
            ("main", "dev", {"full_name": "fork/go-archcheck"}),
            ("dev", "sync/main-to-dev", None),
        ):
            with self.subTest(base=base, head=head, repository=repository):
                self.assertFalse(is_branch_sync(pull_request(base, head, repository)))

    def test_event_cli_skips_a_branch_sync(self):
        with tempfile.TemporaryDirectory() as directory:
            event = Path(directory) / "event.json"
            event.write_text(json.dumps({"pull_request": pull_request("main", "dev")}))
            with patch.dict(os.environ, {"GITHUB_EVENT_PATH": str(event)}):
                main()

    def test_event_cli_checks_the_pr_body(self):
        with tempfile.TemporaryDirectory() as directory:
            event = Path(directory) / "event.json"
            event.write_text(json.dumps({"pull_request": pull_request("dev", "feature", body=VALID_BODY)}))
            with patch.dict(os.environ, {"GITHUB_EVENT_PATH": str(event)}):
                main()

    def test_event_cli_rejects_missing_sections(self):
        with tempfile.TemporaryDirectory() as directory:
            event = Path(directory) / "event.json"
            event.write_text(json.dumps({"pull_request": pull_request("main", "dev", {"full_name": "fork/go-archcheck"})}))
            with patch.dict(os.environ, {"GITHUB_EVENT_PATH": str(event)}):
                with patch.object(sys, "stderr", io.StringIO()):
                    with self.assertRaises(SystemExit) as result:
                        main()
            self.assertEqual(result.exception.code, 1)
