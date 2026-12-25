---
design: 139
issue: 139
title: Supply Python import reports
---

# Design 0139: Supply Python import reports

## Problem

The system check reads Python import reports, but no part of Starchart supplies them.
The model shows only the Go checker.

## Design

Add the container `python-producer`.
A developer or CI runs it on a Python checkout.
The checker reads its reports as local JSON files.

The container has no Go packages, so the layers and components stay the same.
The [detailed design](../python-producer.md) specifies the command and the evidence.

## Alternatives

- Keep the producer out of the model. The model then does not show a deployable part of Starchart.
- Add a Go component for the producer. The Go module then needs a Python process.
