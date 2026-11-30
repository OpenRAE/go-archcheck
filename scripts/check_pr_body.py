"""Validate the shared, repository-neutral parts of a pull request body."""

import json
import os
import re
import sys
from pathlib import Path


RELATED_ISSUES = "Related Issues"
REQUIRED_SECTIONS = ("Summary", RELATED_ISSUES, "ADR Impact", "Test Plan")
HEADING = re.compile(r"^## (.+)$", re.MULTILINE)
# A branch sync carries only commits that passed a pull request into dev, or the release commit.
# Each pair is the base branch and the head branch of a sync in this repository.
BRANCH_SYNCS = {
    ("main", "dev"),
    ("main", "release-please--branches--main--components--go-archcheck"),
    ("dev", "sync/main-to-dev"),
}


def is_branch_sync(pull_request: dict) -> bool:
    """Return true for a promotion, release or sync pull request between branches of this repository."""
    base, head = pull_request["base"], pull_request["head"]
    same_repository = (head["repo"] or {}).get("full_name") == base["repo"]["full_name"]
    return same_repository and (base["ref"], head["ref"]) in BRANCH_SYNCS


def check_pr_body(body: str, author: str) -> list[str]:
    """Return clear failures for missing or unfilled PR sections."""
    if author == "dependabot[bot]":
        return []

    headings = list(HEADING.finditer(body))
    sections = {}
    for index, heading in enumerate(headings):
        end = headings[index + 1].start() if index + 1 < len(headings) else len(body)
        content = re.sub(r"<!--.*?-->", "", body[heading.end():end], flags=re.DOTALL)
        sections[heading.group(1).strip()] = content.strip()

    failures = []
    for name in REQUIRED_SECTIONS:
        content = sections.get(name, "")
        if not content or content in {"-", "- [ ]"}:
            failures.append(f"Fill in ## {name}")

    related_issues = sections.get(RELATED_ISSUES, "")
    if related_issues and related_issues != "None" and not re.search(r"#\d+\b", related_issues):
        failures.append(f"## {RELATED_ISSUES} must link an issue number or say None")
    return failures


def main() -> None:
    """Read the PR event that GitHub names in GITHUB_EVENT_PATH and fail CI for an incomplete body."""
    event = json.loads(Path(os.environ["GITHUB_EVENT_PATH"]).read_text(encoding="utf-8"))
    pull_request = event["pull_request"]
    if is_branch_sync(pull_request):
        return
    failures = check_pr_body(pull_request.get("body") or "", pull_request["user"]["login"])
    if failures:
        sys.stderr.write("\n".join(failures) + "\n")
        sys.exit(1)


if __name__ == "__main__":
    main()
