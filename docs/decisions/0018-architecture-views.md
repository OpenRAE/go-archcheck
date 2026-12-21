# 0018: Explore intent, imports and findings locally

Date: 2026-12-19. Proposal for [issue #123](https://github.com/OpenRAE/go-archcheck/issues/123).

## User journeys

- A developer opens the system context, selects a container and follows a component to its layer and packages. They need a way back.
- A reviewer compares permitted and observed edges. They expand a violation to see the rule, repair advice and source location without relying on color.
- A coding agent requests a path between two packages. It needs ordered sites in JSON and an explicit answer when no path exists.
- A supervising agent checks that a diagram and its findings use the same build. CI must produce a local artifact even without a browser or network.

## Decision

Generate one local HTML report with linked views and expandable evidence.
Give agents the same nodes, edges, findings and scope as versioned JSON.

Add a view command in `cmd/archcheck` that reads the [validated model](../model.md#contents).
Add observed data only on request. Write the selected format to standard output.

```mermaid
flowchart LR
    intent[internal/model] --> view[cmd/archcheck]
    build[internal/code] --> view
    findings[Findings for this build] --> view
    view --> html[Local HTML]
    view --> json[JSON]
```

### Navigation

Use the [C4 levels](https://c4model.com/diagrams) that the model supports.
Show each relationship as a row with a linked source, a labeled arrow and a linked target.
Group rows under their source so readers can scan one neighborhood at a time.

| View | Selection and result |
| --- | --- |
| Context | Start at the system. Show people, external systems and the declared connections, including the actual container endpoints. |
| Container | Follow a container to its declared relationships and components. Preserve all memberships when a component has several containers. |
| Layer | Select a directory to see its owners, permitted layer uses and external grants with reasons. |
| Component | Select an owner to see package patterns, dependency permissions and its layer. Show observed packages and import sites when available. |
| Path | Select two packages at report generation. Show the ordered steps of one directed path with links to each endpoint and its evidence. |

Use internal links, a contents list and browser history for navigation.
Use native [disclosure controls](https://developer.mozilla.org/en-US/docs/Web/HTML/Reference/Elements/details) for the import sites and findings.
Keep the summary visible and keyboard accessible.

For example, select the checker container, then the code component and its dependency on the model component.
Expand the edge to see the importing files.
Follow the target to inspect the model component or return to the code component.

### Intent and evidence

Use one [inspection build](https://github.com/OpenRAE/go-archcheck/issues/116) for the whole report.
Show the module, target, test scope and revision label when available.
Never mix ordinary multi-port findings with a single-build view.

Distinguish a declaration, an observed import and a violation with text.
A permission without an observation means only that this build shows no use.
A C4 service connection alone gives no evidence of an import.

Use [checker results](../../internal/code/check.go) for the selected scope and [finding fields](../../internal/finding/finding.go) for the explanation.
Keep the rule ID, location, message and fix together.

Keep module-wide coverage checks outside the selected build. A package on another target can satisfy a pattern.

Link a finding through its source site and owner. Keep unassigned findings in a separate list.

For a missing path, distinguish unreachable packages from missing evidence.
Keep model-only views available without Go loading.

Report unavailable observations as such and fail an incomplete inspection. Report generation never replaces the ordinary check.

### Output boundary

Use [html/template](https://pkg.go.dev/html/template) with fixed templates, generated local anchors and plain text values.
Show module-relative file and line references for editor use.

Treat model strings, paths and diagnostics as untrusted text. Generate no scripts, external resources or arbitrary links.

## Alternatives and consequences

[Mermaid](https://mermaid.js.org/syntax/flowchart.html) fits the diagrams in decision records.
An offline report with interactive diagrams needs a renderer.
[Graphviz SVG](https://graphviz.org/docs/outputs/svg/) also needs a rendering step.

[Structurizr navigation](https://docs.structurizr.com/ui/diagrams/navigation) supports movement between views.
This task needs neither a second workspace nor a model editor.
Linked HTML gives readers a directed view and source evidence without a server or a layout engine.

## Verification

Trace the example with the keyboard in an offline browser.
Check internal links and compare the selected edges, paths and findings with JSON.
Test empty components, missing owners, multiple containers, escaped labels, a forbidden edge and an unreachable pair.
