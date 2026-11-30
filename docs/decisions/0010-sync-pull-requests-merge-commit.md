# 0010: Sync pull requests from main merge into dev with a merge commit

Date: 2026-11-30.

## Context

The Sync main -> dev workflow opens a pull request from `main` to `dev` after each push to `main`.
The `dev` branch allowed only squash merges.

A squash merge puts the content of `main` on `dev`, but not the commits of `main`.
Pull request #31 used a squash merge, so the history of `dev` did not contain the 1.0.0 release commit.

## Decision

Sync pull requests from `main` merge into `dev` with a merge commit.
All other pull requests to `dev` merge with a squash merge.

The `merge-policy-dev` ruleset allows the merge and squash methods on `dev`.
The merge button shows both methods.

## Policy

`.github/branch-protection-baseline.json` records the merge methods of `dev` as `merge` and `squash`.

## Consequences

Each user who can merge a pull request to `dev` can select a merge commit.
Use a merge commit only for a sync pull request from `main`.
