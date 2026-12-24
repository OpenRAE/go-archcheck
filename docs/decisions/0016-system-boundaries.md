# 0016: Check relationships across modules and languages

Date: 2026-12-19. Decision for [issue #121](https://github.com/OpenRAE/go-archcheck/issues/121). See the [detailed design](../../architecture/system-boundaries.md).

## User journeys

- A system owner reviews two Go modules in separate repositories. They need to check which consumer imports a provider outside its public packages.
- A coding agent adds a Python tool that calls a Go service over HTTP. It needs to declare the API and distinguish the call from a Python import.
- A supervising agent follows a boundary finding to the consumer revision. It rejects a provider report for a different version.
- CI combines reports from separate checkouts without repository credentials in the checker. A missing producer must leave an explicit gap.

## Decision

Keep the [version 1 model](../model.md) and checks local to one Go module.
Add a separate, versioned system model for boundaries between units.
A unit is one Go module or one Python import package in a named repository.

The root [Go module](../../go.mod) and [tools module](../../tools/go.mod) illustrate separate Go scopes.
The [Python tools](../../pyproject.toml) give a second language for the first integration.

Start with imports and declared service use. Leave method resolution to the native tools.

### Intent and evidence

| Input | Minimum content |
| --- | --- |
| System intent | Unit ID, repository ID, language and native root. Each unit owns its interfaces. |
| Interface | Owner and local ID, with either explicit public import names or a declared service contract reference. |
| Permission | Consumer unit and provider interface. A service relationship states intent only. |
| Evidence | Producer version, unit, revision, build scope, coverage, native source and target names, import site and resolved provider identity when available. |

Keep local layer, component and external permissions in their [existing model](0001-one-model-for-structure-and-checks.md).
System permission cannot override a local finding.

A service reference can identify an existing API description. The checker never downloads it.

For example, the Go unit `orders` exposes the service interface `orders/http`.
A Python client can declare use of that interface.
An import of an HTTP library proves neither the endpoint nor a request.

### Local comparison

```mermaid
flowchart LR
    go[Go checkout] --> inspect[Go inspection]
    py[Python checkout] --> grimp[Grimp adapter]
    inspect --> files[(Local reports)]
    grimp --> files
    files --> check[archcheck system]
    intent[(System model)] --> check
    check --> result[Findings and gaps]
```

CI supplies explicit report paths and expected revisions.
It binds resolved versions or local replacements to checkout revisions from the build inputs.

The command reads local data only. It never clones repositories or runs an adapter.

Use the [schema validator](0002-schema-validation.md) for document shape and `internal/model` for ownership and reference checks.

In `internal/code`, match native import targets to the declared units before checking interface access.
Use resolved Go module identity, including nested modules and replacements.

For Python, require an unambiguous package owner. Leave dependencies outside the declared system to local checks.

Report a known cross-unit import without an exposed name or consumer permission at the consumer site.
Include both unit IDs, revision, target and repair advice.
Show declared service links separately from import evidence in text and JSON.

Reject duplicate owners, stale or missing reports and unsupported formats.
An unresolved provider revision or insufficient target detail gives a coverage gap, never a pass.

Use the ordinary check exit codes with status 1 for a gap or violation. Treat paths in reports as data.

### Producers and alternatives

- Reuse the [Go inventory](https://github.com/OpenRAE/go-archcheck/issues/116) with module selection data.
  [Go workspaces](https://go.dev/ref/mod#workspaces) can resolve several local modules. They do not establish which commit CI checked.
- Use [Grimp](https://grimp.readthedocs.io/en/stable/usage.html) in a separate Python job for import edges and locations.
  It can collapse external packages to one name. Check only that granularity unless the producer has finer evidence.
- [SCIP](https://github.com/sourcegraph/scip) supports symbol exchange but needs indexers and ownership mapping.
  [Structurizr](https://docs.structurizr.com/dsl) describes intended relationships but cannot supply import evidence on its own.

Keep adapters outside the comparison logic.
Use the same small JSON input for both producers.
No result establishes dynamic Python imports, runtime traffic or compatibility of API versions.

## Verification

Use two local repositories with an allowed public import, a private import, a replaced Go module and a Python client.
Check a declared service without static evidence and a collapsed Python target.
Change a revision and omit one report to verify that both gaps prevent success.
