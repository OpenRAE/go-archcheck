# Decision records

Each record explains one decision about the checker. It gives the context, options, and consequences.

Each new decision gets the next number. A change to a decision gets a new record that replaces the earlier one.
The [architecture design records](../../architecture/designs) explain changes to this repository's model.

| Record | Decision |
| --- | --- |
| [0001](0001-one-model-for-structure-and-checks.md) | One model states the architecture and configures the checks. See the [initial model](../../architecture/designs/0001-initial-model.md). |
| [0002](0002-schema-validation.md) | The JSON schema validates the structure of each model. See the [schema and components](../../architecture/designs/0002-schema-and-components.md). |
| [0003](0003-custom-mechanisms.md) | Four small mechanisms stay custom, because no maintained library fits them. |
| [0004](0004-dev-merge-queue.md) | Pull requests to `dev` merge through a merge queue. Replaced by 0009. |
| [0005](0005-design-number-reservations.md) | Annotated tags in GitHub reserve design numbers. Replaced by 0020. See the [reservation design](../../architecture/designs/0004-github-reservations.md). |
| [0006](0006-optional-maintainer-workflows.md) | Forks and contributors need no maintainer services. |
| [0007](0007-rename-to-go-archcheck.md) | The repository and the module are `go-archcheck`. Replaced by 0019. See the [module rename](../../architecture/designs/0005-rename-module.md). |
| [0008](0008-documentation-by-reader-need.md) | The documentation has a separate page for each reader need. |
| [0009](0009-strict-dev-without-merge-queue.md) | Pull requests to `dev` merge with strict status checks and no merge queue. |
| [0010](0010-sync-pull-requests-merge-commit.md) | Sync pull requests from `main` merge into `dev` with a merge commit. |
| [0014](0014-architecture-policy.md) | Model version 2 forbids import paths and method uses in the active build. See the [detailed design](../../architecture/architecture-policy.md). |
| [0016](0016-system-boundaries.md) | Separate system models compare local import reports and preserve local authority. See the [detailed design](../../architecture/system-boundaries.md). |
| [0019](0019-starchart.md) | The project and command use the name Starchart. See the [model changes](../../architecture/designs/0006-starchart.md). |
| [0020](0020-issue-numbers-as-design-numbers.md) | The number of a new design record is its GitHub issue number. |

## Proposals

See the [numbered proposals in this directory](./) for designs under review, starting with [Go semantic evidence](0011-semantic-evidence.md).
The table and module map list adopted decisions.

## Module map

The repository has one module, at the root path `.`.
The records below apply to that module.

| Path | Implementation files | Records |
| --- | --- | --- |
| `.` | [`architecture/model.yaml`](../../architecture/model.yaml), [`Makefile`](../../Makefile), [`.github/workflows/ci.yml`](../../.github/workflows/ci.yml), [`scripts/check_config.py`](../../scripts/check_config.py), [`cmd/starchart/reserve.go`](../../cmd/starchart/reserve.go), [`cmd/starchart/system.go`](../../cmd/starchart/system.go), [`internal/code/policy.go`](../../internal/code/policy.go), [`schema/model-v2.schema.json`](../../schema/model-v2.schema.json), [`schema/system.schema.json`](../../schema/system.schema.json), [`schema/import-report.schema.json`](../../schema/import-report.schema.json) | 0001, 0002, 0003, 0004, 0005, 0006, 0007, 0008, 0009, 0010, 0014, 0016, 0019, 0020 |
