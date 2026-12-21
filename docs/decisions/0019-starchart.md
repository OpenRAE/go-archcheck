# 0019: Use Starchart for the project and command

Date: 2026-12-19.

This decision replaces [0007](0007-rename-to-go-archcheck.md).

## Context

The public repository moved to [autarchy-ai/starchart](https://github.com/autarchy-ai/starchart).
Releases v1.0.0 and v1.1.0 install the command as `archcheck`.

## Decision

Use `github.com/autarchy-ai/starchart` for the Go module and `starchart` for the command.
Use the same repository path for the tools module and schema ID.
[Design 0006](../../architecture/designs/0006-starchart.md) updates the model.

## Alternatives and consequences

A second command under the old name adds another installation path for the same checks.
Keep one command. Users must update install paths, scripts and checks of the output prefix.

The model format, flags, exit codes and design tags stay the same.
The repository ID and SonarCloud project key also stay the same.
