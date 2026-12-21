---
design: 6
issue: 147
title: Rename the checker to Starchart
---

# Design 0006: Rename the checker to Starchart

## Problem

The repository moved from OpenRAE/go-archcheck to autarchy-ai/starchart.
The checker uses its own model to verify package ownership.

## Design

Set the system ID to `starchart` and the module path to `github.com/autarchy-ai/starchart`.
Move the command layer to `cmd/starchart` and update each component package path.
Keep the layer and component IDs, permissions and rules.

## Alternatives

Keeping the old module path makes a new installation depend on a repository redirect.
Decision [0019](../../docs/decisions/0019-starchart.md) explains the change for users.
