---
design: 63
issue: 63
title: Apply the process rules to the schema layer
---

# Design 0063: Apply the process rules to the schema layer

## Problem

The rules `process-globals` and `no-process-execution` do not list the `schema` layer.
Imports of the standard library need no permission, so no other check finds a prohibited use in that layer.

## Design

Add `schema` to the layer scope of the two rules.
Keep the prohibited symbols, the prohibited imports and the test file scope.
The `command` layer stays outside `process-globals`, because the main package owns the process.

A regression test applies the repository model to prohibited uses in the `schema` and `command` layers.

## Alternatives

A rule scope that includes all layers by default changes the model format.
The two explicit lists need only one more entry each.
