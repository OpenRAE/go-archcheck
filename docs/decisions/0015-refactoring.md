# 0015: Evaluate proposed dependency and ownership changes

Date: 2026-12-19. Proposal for [issue #120](https://github.com/OpenRAE/go-archcheck/issues/120).

## User journeys

- A maintainer selects a component cycle and asks which package imports support each edge. They need all the sites to inspect before a change.
- A coding agent tries the removal of one package dependency. It needs to know if another import still closes the cycle.
- A supervising agent compares two ownership plans for the same source. It checks new violations as well as improvements before it approves a move.
- CI checks a proposed model against a fixed build. An invalid model or stale selection must fail the experiment without changing the ordinary check.

## Decision

Add one optional experiment to the [component report](https://github.com/OpenRAE/go-archcheck/issues/118).
Start with a validated model and one complete production build.
Select either one directed package import pair to omit or an alternative model for the same module.

```mermaid
flowchart LR
    build[Production imports] --> before[Current report]
    model[Current model] --> before
    build --> after[Trial report]
    input[Omission or proposed model] --> after
    before --> diff[cmd/archcheck]
    after --> diff
    diff --> review[Text or JSON comparison]
```

### Find candidates

Start with a prohibited import or a component edge on a cycle.
For each edge on the witness path, list its package pairs and all import sites.

Show the number of sites to inspect. A low count gives no estimate of repair cost.

For example, packages `a/client` and `a/jobs` both import `b/store`.
Removing the first dependency leaves the second in place.
If B still reaches A, the component cycle remains.

### Test one hypothesis

- For an omission, hide all direct imports from the selected package to the selected target in a temporary view.
  Require an existing internal pair. Keep the original sites in the explanation.
- For a change of ownership, read a separate local model through [model validation](../../internal/model/validate.go).
  Require the same model version, module and test support scope.
  Apply the proposed assignments and permissions to the same packages.

Use [internal/code](../../internal/code/check.go) to check layer, component, external and direct import constraints on both views.
Compare owner assignments, supporting sites, added and removed dependencies and violations.
Show permission changes separately so a wider grant cannot look like the removal of an import.

For a selected cycle, repeat the return path search after the change.
Check for another path between the affected owners, even if the original edge disappears.

Report a remaining cycle only with a witness. Limit conclusions to the selected owners.

Label both results with the build scope and the trial with its assumption.
List symbol use, compilation, tests and runtime behavior as unevaluated.
An omitted import can leave unresolved references.

The command returns the [inspection status](https://github.com/OpenRAE/go-archcheck/issues/116).
A valid comparison with new violations is still a result.

Reject incomplete ownership, stale selections or malformed input. Mark other rules outside the experiment as unevaluated.

## Alternatives and consequences

A [Go file overlay](https://pkg.go.dev/golang.org/x/tools/go/packages#Config) can check an actual source edit.
It needs replacement source before the maintainer can compare options.
A minimum cut of a graph cannot establish which import a developer can remove safely.

Reuse the report and the existing model format without a patch language or a source writer.
Keep both trials local and read-only.
After an edit, run the ordinary checker, record check and tests on the real files.

## Verification

Test a cycle with two supporting pairs, an alternate return path and the removal of the final supporting pair.
Move a package across owners and check both new and resolved findings.
Verify that the original input and report stay unchanged after success and failure.
