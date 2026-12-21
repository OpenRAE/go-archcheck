# 0013: Measure changes in component dependencies

Date: 2026-12-19. Proposal for [issue #118](https://github.com/OpenRAE/go-archcheck/issues/118).

## User journeys

- A reviewer sees one new component dependency in a pull request. They need the import sites and the return path if it closes a cycle.
- A coding agent selects a component before a move. It needs to see which owners depend on it and which owners it uses.
- A supervising agent compares two revisions. It must distinguish a boundary change from a new import and question a change in build scope.
- CI keeps the two reports with the review. An incomplete report or a different target must stop the comparison.

## Decision

Measure the observed dependencies of components in one production build.
Use the [inspection inventory](https://github.com/OpenRAE/go-archcheck/issues/116) with a validated [model](../model.md#contents).
Keep conformance in the ordinary checker.

```mermaid
flowchart LR
    facts[Imports and sites] --> code[internal/code]
    model[Component ownership] --> code
    code --> cli[cmd/archcheck]
    cli --> report[Component report]
    base[(Local base report)] --> cli
```

### Measurement

Map package paths to components with the [existing ownership rules](../../internal/code/check.go).
Exclude test files, test support packages, standard library packages and external modules.
Require a unique owner for every included package.

Keep one directed edge per distinct pair of different owners.
Retain all supporting package imports and their source sites.
Show a component filter after the calculation so that it cannot hide neighbors.

| Measure | Calculation | Review question |
| --- | --- | --- |
| Incoming coupling | Count distinct source owners for this target. | Which other components depend directly on this one? |
| Outgoing coupling | Count distinct target owners for this source. | Which dependencies must a move preserve? |
| Cycle | For an edge from A to B, look for a return path from B to A. | Which sites keep this dependency circular? |

For a selected or new edge, reuse the inspection path search on component IDs.
Return one shortest witness with stable tie order.

A component cycle can contain edges between different packages in each component. It does not prove a Go import cycle.

For example, three files in A that import B add one outgoing neighbor to A.
Removal of two sites leaves that count unchanged.
A reverse edge from B to A creates a cycle even if both counts stay small.

### Change over time

CI runs inspection in each checkout and labels the results with the commit IDs.
The command accepts an optional local base report and produces text or versioned JSON.

Validate the report before comparison. Never open paths from report data.

Require complete evidence, the same report semantics, module, Go toolchain, target, build tags, cgo and test scope, including test support patterns.
Use the same workspace and dependency selection procedure.
Reject incompatible results with a diagnostic and status 1.

Compare package pairs and owner assignments before component edges.
Report new and removed edges, changed neighbors and a cycle witness for each new edge that has a return path.
List added, removed and reassigned packages separately.

If a shared package changes owner, show both assignments and withhold the numerical trend for affected components.
Treat changed component IDs as removal and addition.
An absent component has no measurement.

## Alternatives and consequences

The [instability ratio](https://www.ndepend.com/docs/code-metrics#Instability) divides outgoing coupling by total coupling.
It hides the difference between one neighbor and ten and has no value for an isolated component.
Keep the counts and names instead.

Internal import density cannot establish a shared responsibility.
Leave cohesion to review of the package list.

Treat a new cycle or unexplained dependency as a reason to investigate erosion. Set no score or threshold.

[ArchUnit](https://www.archunit.org/userguide/html/000_Index.html) checks cycles between package groups in Java.
Here, the [model cycle check](../../internal/model/validate.go) finds the first cycle in declarations.
A return path answers the review question for a specific observed edge without another graph library.

## Verification

Compare hand-counted fixtures with duplicate imports, an isolated component and a cycle across owners.
Change ownership alone, then change one import.
Check stable results, incompatible targets, incomplete inputs and a malformed base report.
