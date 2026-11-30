# 0010: Sync pull requests from main merge into dev with a merge commit

Date: 2026-11-30.

## Context

The Sync main -> dev workflow opens a pull request from `main` to `dev` after each push to `main`.
The `dev` branch allows only squash merges.

A squash merge puts the content of `main` on `dev`, but not the commits of `main`.
Pull request #31 used a squash merge, so the history of `dev` did not contain the 1.0.0 release commit.

## Decision

Sync pull requests from `main` merge into `dev` with a merge commit.
All other pull requests to `dev` merge with a squash merge.

The `merge-method-dev` ruleset holds the merge methods of `dev`.
Repository administrators can bypass that ruleset in a pull request, but not in a direct push.
An administrator merges a sync pull request with `gh pr merge <number> --merge --admin`.

The `merge-policy-dev` ruleset holds the CodeQL code scanning rule of `dev`.
That ruleset has no bypass, so the bypass of the merge methods does not bypass code scanning.

## Policy

`.github/branch-protection-baseline.json` records the merge method bypass of each branch.
`scripts/check_config.py` fails when the bypass of `dev` is not the administrator role in pull requests only.
It also fails when `main` has a merge method bypass.

## Consequences

An administrator can merge any pull request to `dev` with a merge commit.
Use a merge commit only for a sync pull request from `main`.
