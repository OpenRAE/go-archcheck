# Component trial of an import removal or an ownership change

This design tries one change on a production build in memory.
It applies the rules in [decision 0015](../docs/decisions/0015-refactoring.md).

[Component comparison](component-comparison.md) defines the comparison, the edge query and the return path search.
[Inspection](inspection.md) defines the build, the common streams and the help text.
The [model](model.yaml) gives the component boundaries.

## Command interface

```text
starchart inspect -components [-edge FROM:TO] (-omit PATH:PATH | -model path) [-json]
```

| Command | Result |
| --- | --- |
| `starchart inspect -components -edge api:store` | The import sites of the selected cycle, without a trial |
| `starchart inspect -components -edge api:store -omit example.com/m/a:example.com/m/b` | The same build without the imports of the second package in the first package |
| `starchart inspect -components -edge api:store -model proposed.yaml` | The same build with the owners and permissions of a second model |

`-omit` or `-model` selects a trial. `-edge` is optional and selects a cycle.
The first component ID of `-edge` is the source of the dependency.

A colon separates the two package paths of `-omit`. Each path obeys the [selector path rules](inspection.md#command-interface).
`-model` obeys the path rules of [model input](inspection.md#model-input).

These conditions are usage errors with status 2 before file access:

- An incorrect package path, model path or `-edge` value.
- `-omit` without `-components`.
- `-omit` with `-model`.
- `-omit` or `-model` with `-component` or `-base`.
- `-components` with `-tests` or another query, as before.

A complete comparison gives status 0, also when it shows a new cycle or a new finding.
The command writes only the report. It writes no project file and no model.

## Components and interfaces

| Component | Responsibility |
| --- | --- |
| `command` | Reads the flags and the two models. Writes the report and diagnostics. |
| `code` | Loads the build once, makes the second view and compares the two views. |

`code.TryComponents(ctx, dir, m, trial)` accepts the current model and one trial.
The trial has the optional component IDs, and a package pair or a valid second model with its name.
The function gives one report or an error category.

| Existing part | Use |
| --- | --- |
| `Inspect`, `addBuildSettings` | One load supplies both views |
| `measureComponents` | Measures each view with its model |
| `compareComponentReports` | Compares the views and checks that the evidence is complete |
| Return path search of `explainEdges` | Finds the paths of the selected cycle in each view |
| `checker.checkPackage` | Gives the direct findings of each view |
| `confinedModel` | Reads and validates the second model |

The dependencies between components and layers stay the same.
Only descriptions change in the model, so the change needs no design record.

## Two views

The first view is the inventory with the current model.
The second view differs in one input.

- For `-omit`, a copy of the inventory has no import of the target package in the source package.
  All sites of the pair are absent from the copy. The model stays the same.
- For `-model`, the inventory stays the same and the second model replaces the current model.

The first view never changes, because the omission copies each list that it shortens.

The pair must be a direct import between two packages of the module in the production build.
It can join two packages of one component, or include a test support package.
The component comparison excludes both cases from `edges`, but a direct finding can still change.

### Stale and incomplete input

The report uses the current files only. No saved report is an input.
A selection from an earlier build is stale when the current build does not contain it.

| Input | Control |
| --- | --- |
| `-edge` | The dependency must exist in the first view. |
| `-omit` | The import must exist in the first view. |
| Second model, structure | The schema and semantic checks must give no finding. |
| Second model, scope | The version, the module and the test support patterns must equal the values in the current model. |
| Second model, owners | Each production package outside test support must have a component. |
| Build evidence | No scope field is null and `gaps` is empty, as in a [comparison](component-comparison.md#completeness). |

A second model can name a package that the production build does not contain.
That package can have only tests or files for another target.
The report thus lists this check as unevaluated and does not refuse the model.

## Comparison

The report has these parts:

1. The [component comparison](component-comparison.md#comparison) from the first view to the second view.
2. The changed support of each dependency that both views contain.
3. The selected cycle in each view.
4. The changed permissions and restrictions.
5. The changed direct findings.

### Changed support

A dependency can stay in both views while different package imports support it.
`support` has each such dependency with its added and removed package pairs.
A pair with a changed owner can leave one dependency and join a different one, without a change of an import.

### Selected cycle

The selected cycle joins the two components of `-edge`.
For each view, the search finds a shortest path from the source to the target and a shortest path back.

`found` is true only when both paths exist. The two paths are then the witness.

`sites` is the number of different import sites on the two paths. It gives no estimate of repair cost.

In the first view, the forward path is the selected edge.
In the second view, a longer forward path shows an alternate path after the edge disappears.

A result without a witness applies only to these two components.
New edges with a return path show other new cycles in the comparison.
Without `-edge`, `cycle` is null.

### Permissions and restrictions

The report compares the policy of the two models as two sets of entries.
A permission permits a dependency. A restriction forbids a dependency, or applies a rule to more code.

| Change | Effect on the policy |
| --- | --- |
| Added permission, removed restriction | Wider |
| Removed permission, added restriction | Narrower |

Each entry has the name of the model field, the ID of its layer, component or rule, and one value.

| Permission `field` | `id` | `value` |
| --- | --- | --- |
| `layers.directory` | Layer | Directory |
| `layers.uses` | Layer | Layer ID |
| `layers.external` | Layer | Path |
| `components.depends_on` | Component | Component ID |
| `components.modules` | Component | Module path |
| `test_modules` | Empty | Module path |
| `rules.except_components`, for a rule in both models | Rule | Component ID |

| Restriction `field` | `id` | `value` |
| --- | --- | --- |
| `layers.isolated` | Layer | `true` |
| `rules.scope.layers` | Rule | Layer ID |
| `rules.scope.test_files` | Rule | `true` |
| `rules.forbid_imports` | Rule | Pattern |
| `rules.forbid_symbols` | Rule | Symbol |
| `rules.forbid_reachable` | Rule | Pattern |
| `rules.forbid_methods` | Rule | Method |
| `rules.except_components`, for a rule in one model | Rule | Component ID |

A `false` value restricts nothing, so it has no entry.
A layer directory permits packages below it. A directory change can thus move packages to other permissions.

An exception permits nothing without its rule.
When only one model has a rule ID, all entries of that rule are restrictions, with its exceptions.
Read these entries as one unit: the exceptions name the components that the rule does not restrict.

The lists also include fields that only an unevaluated check uses.
A wider policy thus stays visible when a finding disappears.

For `-omit`, all these lists are empty.

### Direct findings

Each view uses the import checks of the ordinary checker.
These checks cover layers, test support, components, external modules and `forbid_imports`.

The report compares complete findings.
A finding that names a changed owner is thus a removed finding and an added finding.
A finding that both views contain is not in the report.

### Unevaluated checks

`unevaluated` has these values in this order in each report:

| Value | Reason |
| --- | --- |
| `compilation` | An omitted import can leave unresolved references. |
| `tests` | The trial runs no tests. |
| `runtime behavior` | The trial runs no code. |
| `symbol rules` | The inventory has no symbol uses. |
| `import path rules` | `forbid_reachable` applies to paths. |
| `method rules` | The inventory has no method uses. |
| `test files` | The inventory has production files only. |
| `files outside this build` | The trial uses one target. |
| `component patterns without a package` | One production build cannot show that a package does not exist. |
| `owners of test support packages` | The component report excludes these packages. |
| `design records` | The trial reads no design record. |

## Report

`Scope`, `Edge`, `Pair`, null values, escaping, order and line endings follow the [component report](inspection.md#output).
`Packages`, `Imports`, `Edges` and `Change` are the types of the same fields in a [comparison](component-comparison.md#component-comparison-version-1).

All fields are mandatory. Empty lists are `[]`.

```text
Report     = {query: "component-trial", version: "1", scope: Scope, gaps: [string],
              testSupport: [string], packages: Packages, imports: Imports, edges: Edges,
              components: [Change], assumption: Assumption, unevaluated: [string],
              support: [Support], cycle: Cycle?, permissions: Policy, restrictions: Policy,
              findings: {added: [Finding], removed: [Finding]}}
Assumption = {omitted: Pair?, model: string?}
Support    = {from: string, to: string, added: [Pair], removed: [Pair]}
Cycle      = {from: string, to: string, before: Witness, after: Witness}
Witness    = {found: bool, sites: integer, forwardPath: [Edge], returnPath: [Edge]}
Policy     = {added: [Entry], removed: [Entry]}
Entry      = {field: string, id: string, value: string}
Finding    = {location: string, rule: string, message: string, fix: string}
```

One `scope` applies to both views.
In each `Change`, `base` is the first view and `current` is the second view.

Exactly one field of `assumption` is not null.
`omitted` keeps the original sites. `model` is the path from the command.

Permissions and restrictions are in the order of `field`, `id` and `value`.
Findings are in the order of the ordinary checker.

```text
query "component-trial" version="1"
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=false
gaps []
testSupport <testSupport>
assumption omitted <from> <to>
    site <file>:<line>:<column>
assumption model <model>
unevaluated <unevaluated>
support <from> <to>
  import added <from> <to>
    site <file>:<line>:<column>
  import removed <from> <to>
    site <file>:<line>:<column>
cycle <from> <to>
before found=<found> sites=<sites>
forward <from> <to>
  import <from> <to>
    site <file>:<line>:<column>
return <from> <to>
  import <from> <to>
    site <file>:<line>:<column>
after found=<found> sites=<sites>
permission added <field> <id> <value>
permission removed <field> <id> <value>
restriction added <field> <id> <value>
restriction removed <field> <id> <value>
finding added <location> <rule> <message> <fix>
finding removed <location> <rule> <message> <fix>
```

One `assumption` line occurs.
The lines of the comparison, from `package added` to `component`, come between `unevaluated` and `support`.
The `forward` and `return` lines also follow `after`.

In this example, `client` and `jobs` in component `api` import `store`, and `store` imports `types` in `api`.
The trial omits the import in `client`. The import in `jobs` keeps the cycle.

```text
query "component-trial" version="1"
scope "example.com/m" go="go1.27.5" goos="linux" goarch="amd64" tags=[] cgo=false tests=false
gaps []
testSupport []
assumption omitted "example.com/m/client" "example.com/m/store"
    site "client/client.go":3:10
unevaluated ["compilation","tests","runtime behavior","symbol rules","import path rules","method rules","test files","files outside this build","component patterns without a package","owners of test support packages","design records"]
import removed "example.com/m/client" "example.com/m/store"
    site "client/client.go":3:10
support "api" "store"
  import removed "example.com/m/client" "example.com/m/store"
    site "client/client.go":3:10
cycle "api" "store"
before found=true sites=3
forward "api" "store"
  import "example.com/m/client" "example.com/m/store"
    site "client/client.go":3:10
  import "example.com/m/jobs" "example.com/m/store"
    site "jobs/jobs.go":3:10
return "store" "api"
  import "example.com/m/store" "example.com/m/types"
    site "store/store.go":3:10
after found=true sites=2
forward "api" "store"
  import "example.com/m/jobs" "example.com/m/store"
    site "jobs/jobs.go":3:10
return "store" "api"
  import "example.com/m/store" "example.com/m/types"
    site "store/store.go":3:10
```

## Failures

The first failure stops the command with status 1 and no report.
Each message has the prefix `starchart inspect: ` and one line feed.
The errors of the [component report](inspection.md#failures) also apply to the current model and the build.

| Order | Condition | Message |
| --- | --- | --- |
| Before the load | Unsafe, absent, linked or invalid second model | `check the proposed model; run starchart with -model for its findings` |
| Before the load | Unknown ID in `-edge` | `component not in model` |
| Before the load | Different `version`, `module` or `test_support` in the second model | `proposed model is incompatible: different <item>` |
| After the load | Null scope field | `current report is incomplete: unknown <field>` |
| After the load | Other gap | `current report is incomplete: evidence gap` |
| After the load | No current edge between the components of `-edge` | `component dependency not found` |
| After the load | No current import for `-omit` | `package import not found` |
| After the load | Production package without a component in the second model | `proposed model is incomplete: package has no component` |

`<item>` is the first difference in the order `version`, `module`, `test_support`.
The order of test support patterns has no effect.

No message contains a file name, an argument or model data.
Cancellation gives `inspection canceled` at each stage.

## Independence of the ordinary checker

The ordinary check does not call the trial and reads no trial model.
The trial calls the import checks of the checker and does not change them.

The trial has no saved state. After an edit, the ordinary checker loads the real files.
A trial thus cannot give permission for a change.

## Data flow and protection

```mermaid
flowchart LR
    Caller[Developer, agent or CI]
    subgraph Workspace[Workspace boundary]
        Current[(Current model)]
        Proposed[(Second model)]
        Source[(Module files)]
    end
    subgraph Process[Starchart process]
        CLI[Command]
        Validate[Model validation]
        Load[Production inspection]
        Views[Two views]
        Compare[Comparison and path search]
        Check[Direct import checks]
    end
    Go[Go toolchain]
    Caller -->|Flags, package pair and model path| CLI
    CLI -->|Confined model path| Validate
    Current -->|YAML| Validate
    Proposed -->|YAML| Validate
    Validate -->|Valid models or an error| CLI
    CLI -->|Models and trial| Views
    Source -->|Source| Load
    Load -->|Package query| Go
    Go -->|Build evidence| Load
    Load -->|Inventory and gaps| Views
    Views -->|Two measurements| Compare
    Views -->|Packages and imports| Check
    Compare -->|Changes and witnesses| CLI
    Check -->|Findings of each view| CLI
    CLI -->|Report on stdout| Caller
    CLI -->|Diagnostics on stderr| Caller
```

The protected assets are the project files, the ordinary check result, the integrity of the report and files outside the workspace.
The second model crosses a trust boundary, because a different person or agent can write it.

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| The model path selects a file outside the module | Safe relative names, no links, regular files only, `os.Root` | Parent paths, absolute paths, links and directories fail |
| A package path adds a Go flag or pattern | The path rules apply, and only the comparison receives the pair | A flag, a pattern or traversal gives status 2 |
| A stale selection gives a false result | Both selections must exist in the current build | An absent edge or import stops the command |
| An incomplete model or build hides a dependency | Complete owners and complete build evidence | A package without an owner and each null field stop the command |
| A wider grant looks like a repair | Separate permissions, restrictions and import changes | A grant or a dropped rule removes a finding. The report shows the wider policy and no removed import |
| A trial changes the first view or a file | The omission copies its lists, and the command writes only its streams | The inventory, the files and the component report stay equal after success and failure |
| A trial result replaces the ordinary check | The ordinary check has no connection to the trial, and the report names its limits | The ordinary check gives the same result before and after a trial |
| Model or source names add terminal lines or leak through errors | JSON fields and fixed messages | Control characters stay escaped, and marker text never reaches standard error |

The second model has no size limit, as with `-suggest`. A large model can exhaust job resources.
The files must stay unchanged while the command reads them.

The report discloses package names, file names, ownership and rule text, so the caller must protect it.
Go can run build tools during the load. The [inspection design](inspection.md#data-flow-and-protection) gives those risks.
