# 0009: Pull requests to dev merge with strict status checks

Date: 2026-11-29.

This record replaces [0004](0004-dev-merge-queue.md).

## Context

Decision 0004 merged pull requests to `dev` through a GitHub merge queue, with no strict status checks.
The maintainer turned off the merge queue of `dev` and made `dev` require strict status checks.

## Decision

Pull requests to `dev` merge without a merge queue.
`dev` requires strict status checks, so a pull request must be up to date with `dev` before it merges.

`main` also has no merge queue and requires strict status checks.
The maintainer merges into `main`.

Each required context of `dev` comes from a workflow job in this repository:

| Context | Producer |
| --- | --- |
| `Analyze (go)` | `codeql.yml` job `analyze` |
| `Check` | `ci.yml` job `check` |
| `GitGuardian Security Checks` | `secret-scan.yml` job `ggshield` |
| `Lint PR title` | `pr-title-lint.yml` job `lint-title` |
| `SonarCloud` | `ci.yml` job `sonar` |
| `maintainer-gate` | `maintainer-gate.yml` job `maintainer-gate` |

Each producer runs on the `pull_request` event with no path or branch filter that skips `dev`.

## Policy

`.github/branch-protection-baseline.json` records the protection of `dev` and `main`.
`scripts/check_config.py` checks the baseline and the producers in CI.
The check fails in these conditions:

- A required producer of `dev` has no `pull_request` trigger, or a filter skips `dev`.
- A producer job has a different name, a skip condition, or `continue-on-error`.
- `dev` or `main` has a merge queue or no strict status checks.
- `main` has a changed set of required checks.

The job condition of `SonarCloud` skips pull requests from other repositories, which get no token.
The upstream condition of [0006](0006-optional-maintainer-workflows.md) also applies.
Each condition is true on each upstream pull request, so each required check gets a real result.

The built-in GitHub token cannot read classic branch protection, so CI does not compare the live settings.
After a change to the branch rules, an operator runs `python scripts/check_config.py --live OpenRAE/go-archcheck`.
That command reads the classic protection and the active rulesets with the GitHub CLI, and fails when they differ from the baseline.

## Consequences

Each merge into `dev` makes the other open pull requests out of date.
Each of these pull requests must merge the latest `dev` and pass its checks again before it merges.

A change to the branch rules also changes the baseline in the same pull request.
A new required check of `dev` needs a producer in `PRODUCERS` in `scripts/check_config.py`.
