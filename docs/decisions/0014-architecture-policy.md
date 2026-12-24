# 0014: Extend model rules to paths and API use

Date: 2026-12-19. Decision for [issue #119](https://github.com/OpenRAE/go-archcheck/issues/119). See the [detailed design](../../architecture/architecture-policy.md).

## User journeys

- A maintainer permits a service to import a facade. They need a finding if that facade reaches a prohibited storage package through another package.
- A coding agent replaces a prohibited method use. It needs the receiver, source line and repair advice without a match on an unrelated method.
- A supervising agent reviews a test exception. It checks which callers the exception covers and whether the change needs a design record.
- CI checks both old and new models. An unsupported rule or missing evidence must stop enforcement with a diagnostic.

## Decision

Keep [one model](0001-one-model-for-structure-and-checks.md).
Add two optional prohibitions to rules in model version 2.
Keep the [version 1 contract](../model.md) and its schema valid and unchanged.

| Proposed field | Input | Evidence of a violation |
| --- | --- | --- |
| `forbid_reachable` | Package patterns in this module | A nonempty import path from a package in scope to a matching package. |
| `forbid_methods` | Entries with package path, named receiver type and exported method name | A typed reference to that declaration, including a method value. |

For example, the service layer can list the facade layer in `uses`.
A rule for the service can forbid reachability of `example.com/m/internal/store/...`.
A service import of the facade then fails if the facade imports the store in the same build.

Existing layer, component and external permissions still apply to each direct import.
All applicable restrictions must pass. Any matching prohibition produces a finding.

An exception removes only its own rule for the source component.

### Validation and enforcement

```mermaid
flowchart LR
    yaml[(Model)] --> schema[Versioned schema]
    schema --> model[internal/model]
    model --> records[internal/record]
    model --> check[internal/code]
    facts[Active build facts] --> check
    check --> result[Sorted findings]
```

Use the [schema validator](0002-schema-validation.md) for field types, nonempty lists, duplicates and the requirement for at least one prohibition.
Validate paths, identifiers, layers and component references in `internal/model`.
Reject unknown versions, fields and invalid scopes before any package load.

Include version, selectors, scope and exceptions in [structural comparison](../../internal/model/model.go).
Keep descriptions and repair text outside that comparison.
A version upgrade or changed permission needs a record when the caller supplies the base inputs.

Run existing checks as today.
Evaluate new prohibitions on [inspection facts](https://github.com/OpenRAE/go-archcheck/issues/116) for the active build only.

CI must select each target it needs. Never join files from the ordinary multi-port check into a path.

Apply the existing [rule filter](../../internal/code/check.go) at the source file of the first edge or method use.
Exclude test files and test support sources throughout a production path.
With `test_files` enabled, also check compatible test variants separately.

Follow actual package imports inside the module, even through an intermediate component outside the rule scope.
Use the declaration receiver for promoted methods and normalize pointer and value receivers to the named type.
An interface reference identifies its declared member only.

For each rule, source and matching target, show one shortest path with stable tie order and the physical import sites.
Report method uses at their source sites.
Reuse the rule ID, description, fix and [finding order](../../internal/finding/finding.go).

A load failure or incomplete required evidence gives status 1.
An absent target in a complete build gives no match.
Keep `-code=false` for model and record validation only.

## Alternatives and consequences

[CEL](https://cel.dev/overview/cel-overview) evaluates expressions over supplied data.
It still needs a representation of import paths and source sites.
[OPA](https://www.openpolicyagent.org/docs/policy-reference/builtins/graph) offers graph operations but adds a policy language and an evaluator.

Two data fields reuse the path search, typed references and existing rule scope.
They need no evaluator for user code, network service or separate policy file.
They cannot express arbitrary queries or prove runtime dispatch.

## Verification

Run the version 1 command fixtures unchanged.
Check direct and indirect paths, incompatible targets, a test support exception, a promoted method and a same-name method on another receiver.
Compare repeated findings and test invalid selectors, missing facts and the record check across versions.
