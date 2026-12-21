# 0017: Trace changes to consumers and tests

Date: 2026-12-19. Proposal for [issue #122](https://github.com/OpenRAE/go-archcheck/issues/122).

## User journeys

- A developer proposes removing an exported method before editing code. They select its declaration in the base revision to find current consumers.
- A coding agent receives changed files and two revisions. It needs the owners of deleted files and tests that import an affected package.
- A supervising agent asks which consumers actually reference a changed API. It needs source evidence and separate lists for possible effects and unknowns.
- CI compares the merge base with the proposed revision. A stale report or failed build must never justify a smaller test run.

## Decision

Use [inspection](https://github.com/OpenRAE/go-archcheck/issues/116) for a single proposed change and for comparison of two local reports.
The unit of analysis is a package in one Go module and build.
Map each side to its own validated [component model](../model.md#contents) when available.

```mermaid
flowchart LR
    caller[Developer or CI] --> diff[Git file list]
    base[(Base inspection)] --> code[internal/code]
    head[(Head inspection)] --> code
    diff --> cli[cmd/archcheck]
    cli --> code
    code --> review[Evidence by revision]
```

### Inputs

Before an edit, select a package or declaration in one report.
Show its present references and reverse import paths.

Label the selection as a proposal. It establishes no actual change.

For a pull request, CI supplies both commit IDs and the file list from [Git diff](https://git-scm.com/docs/git-diff).
Use `--name-only -z --no-renames` between those commits so moves give both paths.
CI produces a report for each checkout under the same build settings.

The caller binds each report to a revision when it captures the data.
Validate both formats and revision labels and require compatible module, toolchain, target, tags, cgo and test scope.
Compare the owner maps by package path, as in the [component report](https://github.com/OpenRAE/go-archcheck/issues/118).

Treat file names as data. Never open a path from a report.
Keep Git, checkout selection and execution of tests outside the checker.

### Evidence

| Class | Result and reason |
| --- | --- |
| Known | A changed file belongs to this package and owner at the indicated revision. A typed reference identifies a consumer site. |
| Possible | A package imports an affected package directly or through other packages. Show one shortest path and the import sites. |
| Unknown | Evidence is missing for an owner, build, dynamic target, external consumer or file outside the inventory. Give the reason. |

Look up removed files and declarations on the base side and additions on the head side.
Compare both sides of a modification. Keep each witness within its revision.

Report a reassignment even when the file itself stays unchanged.

For exported functions and methods, compare declaration identities and [Go signatures](https://pkg.go.dev/go/types#TypeString) with package paths as qualifiers.
Include added and removed exported types.

A parameter rename can change the printed signature without changing the function type.
Report differences as declaration changes. Leave behavioral compatibility and unsupported type changes unknown.

For example, deletion of a method leaves its old callers visible in the base report.
A test file with a reference is a known use.
A test package with only an import path is a candidate for execution.

Give the revision, build, owner when available, evidence class and reason in stable text and JSON.
Return status 1 for invalid, incompatible or incomplete inputs and 2 for usage errors.

If the head fails to load, allow a base-only proposal with an explicit gap. The comparison still fails. Keep existing CI tests mandatory.

## Alternatives and consequences

[apidiff](https://pkg.go.dev/golang.org/x/exp/apidiff) compares public Go APIs and estimates compatibility.
Use it separately when a release needs that assessment.
This review needs source references and package paths even for changes to private code.

A line diff alone loses deleted declarations and omits unchanged consumers.
Reuse the typed inventory and path search without a revision database.

The report prioritizes review and tests. It cannot prove a runtime effect or safe test omission.

## Verification

Check a deletion, a move, a signature change, a body-only edit and a component reassignment.
Include a direct caller, an indirect importer and a test-only consumer.

Reject mixed revisions and different targets. Exercise a broken head with usable base evidence.
