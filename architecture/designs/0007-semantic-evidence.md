---
design: 7
issue: 125
title: Identify direct calls in Go inspection
---

# Design 0007: Identify direct calls in Go inspection

## Problem

A reference to a function can store its value or call it.
An interface call does not identify the function that runs.

## Design

Permit `golang.org/x/tools/go/types/typeutil` in the code layer.
The code component already permits the module.
Use `StaticCallee` with the typed build for [semantic evidence](../semantic-evidence.md).

## Alternatives

A second resolver duplicates Go rules for methods and generic instances.
A permission for the full package tree gives access to packages that inspection does not need.
