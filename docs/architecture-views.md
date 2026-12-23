# Design of the local architecture report

This design specifies the local views in [decision 0018](decisions/0018-architecture-views.md).
The report shows the declarations in one [model](model.md#contents).

On request, it also shows imports and findings for one build.
The ordinary check remains necessary.

## Components

The arrows show dependencies in the Go program.

```mermaid
flowchart TD
    subgraph Command["cmd/starchart"]
        V[View command] --> R[Model reader]
        C[Ordinary check] --> R
        V --> P[Report builder]
        V --> H[HTML writer]
        V --> J[JSON writer]
        H --> P
        J --> P
    end
    R --> M[internal/model]
    M --> S[Embedded schema]
    M --> F[internal/finding]
    V --> F
    V -->|On request| I[Inspection in internal/code]
    I --> G[Import graph and path search]
    I --> K[Package and import checks]
    K --> M
    K --> F
    P --> M
    H --> T["html/template and embedded template"]
    J --> E["encoding/json"]
```

The command has responsibility for presentation.
Both writers use one report type to keep the same facts in each format.

The model types have YAML field names and no component layer field.
The report type supplies the JSON field names and the layer reference.

The reader uses `readModel` and then `model.Validate` for each model that passes `model.Parse`.
The parser accepts one YAML document and uses the embedded schema and strict field decoder.

The reader keeps the model and the findings separate.
Thus the ordinary check can continue its design record checks.
Only a model with no findings can go to the report builder.

The builder and the validator use the same `model.ComponentLayer(model, component)` function.
This function uses the logic of `componentLayer` before the change.

It removes the final `/...` from each package pattern before the call to `LayerOf`.
All patterns must give the same layer.

The function gives the layer and a Boolean result.
A false result stops report generation.

The command, code and model components have all necessary permissions.
The command and code descriptions include the build evidence.

`Model.Structure` removes these descriptions.
The model format, package owners, dependencies, grants and process rules stay the same.
Thus no new design record, reservation or decision is necessary.

## Data flow

The Starchart and Go subgraphs show the process and toolchain boundaries.
The model file and command arguments are untrusted inputs.
The caller has control of both output streams and any report file.

```mermaid
flowchart LR
    U[Caller] -->|Arguments and cancellation| A
    D[(Local model)] -->|YAML bytes| B
    subgraph Program["Local Starchart process"]
        A[Read flags] -->|Relative path| B[Read and validate]
        S[(Embedded schema)] -->|Format rules| B
        B -->|Valid model| C[Make report]
        C -->|Declarations and ownership| W[Prepare output]
        A -->|Test selection and optional endpoints| I[Inspect one build on request]
        B -->|Valid model| I
        I -->|Scope, imports, findings and optional path| W
        I -->|Error category| E
        A -->|Format| W
        T[(Embedded HTML template)] -->|Fixed markup| W
        W -->|Complete bytes| O[Write stdout]
        A -->|Usage| E[Write stderr]
        B -->|Errors and findings| E
        W -->|Report errors| E
        O -->|Write errors| E
    end
    subgraph Toolchain[Go toolchain boundary]
        G[Go driver] <-->|Build data| K[(Go caches)]
    end
    U -->|Build environment| I
    F[(Workspace)] -->|Module and source files| I
    F -->|Build inputs| G
    I -->|Fixed queries and environment| G
    G -->|Package data| I
    G <-->|Dependency requests and files| P[Dependency services]
    E -->|Diagnostic text| U
    O -->|HTML or JSON| U
    U -->|Redirected bytes| R[(Local report)]
    R -->|HTML| H[Offline browser]
    R -->|JSON| J[Local consumer]
```

## Command interface

The main help and the usage message include the view usage line.
The view help gives this information.

```text
usage: starchart view [-model path] [-format html|json] [-observed [-tests] [-path FROM TO]]
Show the declared architecture on standard output.
-model path    Model path from the module root (default architecture/model.yaml)
-format format Output format: html or json (default html)
-observed      Add imports and findings for the current Go build (JSON version 2).
-tests         Include test variants with -observed.
-path FROM TO  Show one shortest directed import path with -observed.
Put both package selectors after all flags. Use an import path for production.
With -tests, use PATH:VARIANT:FORTEST for internal, external or recompiled variants.
FROM must be in the module. TO can also be a direct import except C.
By default, the command reads only the model.
No Go packages or design records are necessary for the default report.
```

The command uses `flag.ContinueOnError` and the supplied context, file system and writers.
The last value of a flag applies.
The format names are case-sensitive.

The model path must pass `fs.ValidPath` and must differ from `.`.
Only `-path` takes positional arguments.
The [inspection selector rules](model.md#import-path-reports) apply.

The command examines the flags before the model.
With `-path`, it examines the argument count before the selectors.
It validates the model before inspection.

| Result | Status | Standard error |
| --- | --- | --- |
| One complete report on standard output | 0 | Empty |
| `-h` or `-help` | 2 | View help |
| Unknown flag or missing value | 2 | Go flag diagnostic and view help |
| Extra argument | 2 | `starchart view: unexpected argument` and view help |
| Tests or path without observations | 2 | `starchart view: -tests and -path require -observed` and view help |
| Incorrect path argument count | 2 | `starchart view: -path requires FROM and TO` and view help |
| Incorrect selector | 2 | `starchart view: invalid package selector` and view help |
| Incorrect format | 2 | `starchart view: -format must be html or json` and view help |
| Incorrect path | 2 | `starchart view: -model must be a relative file path` and view help |
| File or decoder error | 1 | `starchart: <readModel error>` |
| Model findings | 1 | Sorted, distinct `Finding.String` messages and `starchart: N finding(s)` with the correct plural |
| Cancellation | 1 | `starchart: <context error>` |
| Different module | 1 | `starchart: model module does not match go.mod` |
| Inspection error | 1 | `starchart: observations unavailable: <inspection diagnostic>` |
| Missing layer | 1 | `starchart: cannot determine the component layer` |
| Template or encoder error | 1 | `starchart: prepare <format> report: <error>` |
| Output error | 1 | `starchart: write report: <error>` |

The inspection diagnostic is one of these messages.

- `check go.mod in the current directory`
- `check the Go build and its dependencies`
- `incomplete package inventory`
- `source package not in module inventory`
- `target package not in import graph`
- `inspection canceled`

The command tests the context before input, between phases and after the output operation.
Cancellation cannot interrupt a blocked reader or writer.

The command prepares the selected format in memory before the first output byte.
An earlier failure leaves standard output empty.
A short write without an error gives `io.ErrShortWrite`.

The command makes no second attempt.
A write failure or late cancellation can leave some or all bytes on the stream.
Only status 0 identifies a usable report.

A broken pipe can cause process termination by a signal.
A diagnostic failure cannot give status 0.

## Report format

The default JSON report (version 1) has one UTF-8 object and a final line feed.
All fields are mandatory.
The field order in an object has no meaning.

Lists keep model order and use `[]` for zero items.
The same input and program give the same bytes.
A change that breaks compatibility needs a new report version.

| Object | Fields |
| --- | --- |
| Root | `report_version` (integer 1), `model_version` (model integer), `scope` (string `declared`), `module`, `system`, `people`, `external_systems`, `relationships`, `containers`, `layers`, `components` |
| System, person or external system | `id`, `name`, `description` |
| Relationship | `from`, `to`, `description`, `technology` (empty string if absent) |
| Container | `id`, `name`, `description`, `technology`, `components` |
| Layer | `id`, `directory`, `description`, `isolated` (Boolean, default false), `uses`, `external`, `components` |
| External grant | `path`, `reason` |
| Component | `id`, `description`, `packages`, `containers`, `layer`, `depends_on`, `modules` |

The system is one object.
The other root collections are lists of objects.

The layer field `external` is a list of grant objects.
Package patterns and module paths are lists of strings in `packages` and `modules`.
All other scalar values are strings.

Each object with an ID keeps its model ID.
Relationship endpoints use the common namespace of systems, people and containers.

The scalar `layer` and the list `uses` refer to layer IDs.
The component list `containers` refers to container IDs.
Nested `components` and `depends_on` refer to component IDs.

The builder adds each component ID to its layer and all its containers in component order.
Thus the reference field identifies the namespace even when two IDs are equal.

Both formats give the module, scope and versions.
The default HTML scope message is “Declared architecture. Observations are unavailable.”

Both formats show isolation, layer permissions, external grants with reasons, component permissions and module permissions.
Each permission gives only one condition for an import.
The declaration fields exclude test policy and custom rules.

The validator still examines these fields.
Version 1 has no fields for observations.

## Selected build

The command gives `internal/code` the validated model, model path, module directory, context and test selection.
A path query also gives two selectors.
The [inspection loader](../architecture/inspection.md#load-boundary) supplies one typed build and its source graph.

The optional standard library query supplies only ownership evidence.
The model module must agree with the inventory module before comparison.

The checker uses the package owner, layer, test support, test file and import rules of the ordinary check.
This includes external grants, component permissions, exceptions and custom import rules.

The report concerns dependencies.
The ordinary check also examines symbols, path and method rules, and design records.

Only the ordinary check examines other ports, unread files and patterns without packages.
The selected check does not use a filter on rule IDs.
A custom rule can have the same ID as a built-in rule.

Each package keeps its path, variant and package under test.
For an external test, the owner and layer come from the package under test.

For all other variants, they come from the package path.
The suffix `_test.go` of the file name in the package identifies test files.
The target of a symbolic link does not change this status.

The checker examines one original import at a time.
It keeps the findings with the occurrence before the next import.

The source variant, module-relative file, physical line and byte column identify the occurrence.
The position is that of the import path literal.

The [path search](../architecture/inspection.md#shortest-path) uses the same target objects and sites.
Only inventory packages give outgoing edges.

The pseudo-import `C` has a site but no package endpoint.
The caller keeps the revision label with the report.

### JSON version 2

The root keeps the declaration fields.
It has integer `report_version` 2, string `scope` equal to `observed` and one additional object, `observations`.

| Object | Fields |
| --- | --- |
| Observations | `build`, `gaps`, `packages`, `path` |
| Build | Inspection scope with `module`, `goVersion`, `goos`, `goarch`, `tags`, `cgo`, `tests` |
| Package | `source` (endpoint), `owner` (component ID or null), `findings`, `imports` |
| Import | `to` (endpoint or null for C), `module` (string or null), `file`, `line`, `column`, `findings` |
| Endpoint | `path`, `variant`, `forTest` (string or null), `kind` |
| Finding | `location`, `rule`, `message`, `fix` (strings) |
| Path | Null without a query. Otherwise the inspection path object with `version`, `scope`, `gaps`, `from`, `to`, `found`, `steps` |
| Step | `to` (endpoint), `file`, `line`, `column` |

All fields are mandatory.
The [inspection formats](../architecture/inspection.md#report-version-1) define scope, gaps, endpoint kinds and path version "2".

The path and the observations have the same scope and gaps.
File names are strings. Lines and byte columns are integers that start at 1.

The lists `gaps` and `packages` keep inspection order.
Each list of imports uses physical file, line and column order.
Each list of findings uses `finding.Sort` within its package or site.

Empty lists are `[]`.
Unknown scope fields can be null.

Package findings give the model location for missing ownership or the first file for a missing layer.
Without component declarations, all owners are null and no ownership rule applies.

Import findings identify prohibited imports.
An empty list of findings gives no general permission.

A scope gap or an unknown module owner can give status 0.
An unknown target has kind `unknown` and a null module.

Only rules with sufficient evidence apply.
Missing required evidence stops both formats before output.

A complete report with findings gives status 0.
For two known endpoints without a path, `found` is false and `steps` is empty.
For one endpoint at both ends, `found` is true and `steps` is empty.

### Build navigation

The “Observed build” section gives the build scope and gaps.
Unknown values show “Unavailable”.

The declaration sections keep the label “Declared”.
“No observed import” means only that this build shows no such import.

Contents links to the build, packages, unassigned findings, terminal targets and the requested path.
Each component links to its observed packages or shows “No packages observed in this build.”
Each declared component dependency links to its observed import sites.

Without such a site, it shows “No observed import in this build.”
Each package links back to its owner if available.

Each import links to its source and target packages when available.
Packages without owners show “Owner unavailable”.

Each import summary shows “Observed”, its direction and its target.
A summary with import findings also shows “Prohibited”.
The native `details` control gives the site and target module.

Each finding has a `summary` with the rule and location.
The open control shows the message and repair advice.
A link gives access to the source site and its owner when available.

Findings without a source owner appear in the unassigned list with links to their packages and applicable sites.
Each path step links both endpoints and the exact import site.

A terminal target has a local heading.
The path gives “Unreachable in this build” or “Same package” for zero steps.

Generated numeric fragments with fixed prefixes identify packages, sites and terminal targets.
Each fragment target is outside closed controls.

The browser gives keyboard access to [disclosure controls](https://html.spec.whatwg.org/multipage/interactive-elements.html#the-details-element).
Tab selects a summary. Enter or Space changes its state.

## HTML navigation

```mermaid
flowchart LR
    I[Contents] --> X[System context]
    I --> C[Container]
    I --> L[Layer directory]
    I --> P[Component]
    X -->|All containers| C
    X -->|Both endpoints| E[Element or container]
    C -->|Context| X
    C -->|Each member| P
    P -->|All memberships| C
    P -->|Owner layer| L
    L -->|Each owner| P
    L -->|Permitted use| L
    P -->|Permitted dependency| P
```

Every section has a Contents link.
The document has English language metadata, UTF-8, a title, one main heading, a navigation list and subordinate headings.

The fixed targets for observations are `build`, `observed-packages`, `unassigned`, `path` and `observed-targets`.
The fixed declaration targets are `contents`, `context`, `containers`, `layers` and `components`.

Each declaration with an ID has one target with the form `kind-id`.
The declaration kinds are `system`, `person`, `external`, `container`, `layer` and `component`.

Only the fixed kind and the schema ID supply a declaration fragment.
Link text gives the kind and ID.
Layer links also show the directory.

Each target heading has `tabindex="-1"`.
Native links keep keyboard order, visible focus, underlines and browser history.

The context starts with the system, people and external systems.
It has links to all containers, including containers without relationships.

Each container shows all incoming and outgoing relationships.
The context shows every relationship.
Each list groups rows by source in order of first occurrence in that list.

Rows in a group keep declaration order.
Each row has a linked source, description, technology if present, direction arrow and linked target.
Text labels identify the source and target without color.

Parallel rows stay separate, even with identical text.
Rows need no fragment IDs.
Each list without items shows “None” under its heading.

The empty component section shows “No components declared.”

## Protection and verification

| Boundary and threat | Control | Evidence of correct operation |
| --- | --- | --- |
| File input, incorrect architecture | Full schema and semantic validation | Incorrect YAML, ownership, rule and endpoint cases give no report |
| Host, default report, access to private data | Only the selected model through the supplied file system | A file system with only the model and no environment access gives both reports |
| Browser, active content or remote requests | Fixed embedded `html/template`, plain text values and local fragments only | Hostile labels stay text. Each link has one target. No scripts, event attributes or resource requests occur. |
| Terminal, control characters | Escape control characters in diagnostics. Use character references in HTML and Unicode escapes in JSON. | Report and check tests cover C0, DEL and C1 controls. JSON strings keep their original values. |
| Report, loss of data | Complete preparation and write length test | Short writes, failed writes and cancellation give failure |
| Local storage, disclosure | The caller selects the destination and file permissions | The report writer creates no files and makes no network requests |
| Memory, large models | ID indexes and references for membership and relationship lists | Large repeated groups keep their counts and order |

The default report uses no Go loader, record reader, external process or GitHub client.
The observed report uses the [inspection controls](../architecture/inspection.md#data-flow-and-protection) for workspace, toolchain and dependency access.

| Boundary and threat | Control | Evidence of correct operation |
| --- | --- | --- |
| Model and build, incorrect attribution | Module equality and one typed load | A different module stops output. Opposite targets give separate findings. |
| Source and checker, incorrect site | Exact variant and physical position | Two imports on one line keep separate findings after a line directive. |
| Caller and Go driver, query injection | Fixed patterns and exact selectors | Flags and patterns in selectors stop before inspection. |
| Toolchain and caller, disclosure | Fixed inspection errors and an isolated job without credentials | A private marker in a load error stays off both streams. |
| Browser, unsafe source text | Fixed templates and numeric fragments | Hostile paths and fixes stay text. Each step reaches the correct site. |

Go can update caches and contact dependency services.
An untrusted build needs an isolated workspace with restricted network access.
The caller must keep the source stable.

The typed graph and report can exhaust host memory.
Indexes by endpoint and site avoid a search of all imports for each link.
A symbolic link can point outside the working directory.

The caller must trust the selected file location.
Reports can contain private paths and descriptions.
JSON consumers must treat strings as untrusted data.

The schema gives no general size limit.
An additional size limit can exclude a valid model.

Each relationship occurs once in context and in at most two containers.
The writer uses no recursive expansion of dependencies.
Memory for the report includes the indexes and the selected output bytes.

Large models can exhaust host memory.
Host resource limits apply.

Keyboard evidence requires a local HTML file in an offline Chromium browser.
The evidence includes the browser version, file identity, key sequence, target IDs, focus and network log.

Tab, Shift+Tab and Enter must give access to both containers of one component and its layer.
The route includes the context, both relationship endpoints, owner links, Contents and the empty component section.
Alt+Left and Alt+Right must give the previous and next history targets on Linux.

The network log must show no external requests.
The decoded JSON and HTML must give the same declarations, directions, counts and memberships.

For an observed report, the comparison includes build settings, gaps, owners, import sites, findings and path steps.
The keyboard route includes the import summary, finding, path endpoints and source site.
