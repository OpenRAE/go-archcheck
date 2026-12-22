# Design of the local architecture report

This design specifies the model views in [decision 0018](decisions/0018-architecture-views.md).
The report shows the declarations in one [model](model.md#contents).
It gives no evidence of code conformance.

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

The existing command and model components have all necessary permissions.
Only descriptions in the system, checker container, command layer and command component need a change.

`Model.Structure` removes these descriptions.
The model format, package owners, dependencies, grants and process rules stay the same.
Thus no new design record, reservation or decision is necessary.

## Data flow

The subgraph is the program boundary.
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
        A -->|Format| W
        T[(Embedded HTML template)] -->|Fixed markup| W
        W -->|Complete bytes| O[Write stdout]
        A -->|Usage| E[Write stderr]
        B -->|Errors and findings| E
        W -->|Report errors| E
        O -->|Write errors| E
    end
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
usage: starchart view [-model path] [-format html|json]
Show the declared architecture on standard output.
-model path    Model path from the module root (default architecture/model.yaml)
-format format Output format: html or json (default html)
No Go packages or design records are necessary.
```

The command uses `flag.ContinueOnError` and the supplied context, file system and writers.
The last value of a flag applies.
The format names are case-sensitive.

The model path must pass `fs.ValidPath` and must differ from `.`.
The command accepts no positional arguments.

| Result | Status | Standard error |
| --- | --- | --- |
| One complete report on standard output | 0 | Empty |
| `-h` or `-help` | 2 | View help |
| Unknown flag or missing value | 2 | Go flag diagnostic and view help |
| Extra argument | 2 | `starchart view: unexpected argument` and view help |
| Incorrect format | 2 | `starchart view: -format must be html or json` and view help |
| Incorrect path | 2 | `starchart view: -model must be a relative file path` and view help |
| File or decoder error | 1 | `starchart: <readModel error>` |
| Model findings | 1 | Sorted, distinct `Finding.String` messages and `starchart: N finding(s)` with the correct plural |
| Cancellation | 1 | `starchart: <context error>` |
| Missing layer | 1 | `starchart: cannot determine the component layer` |
| Template or encoder error | 1 | `starchart: prepare <format> report: <error>` |
| Output error | 1 | `starchart: write report: <error>` |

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

JSON version 1 has one UTF-8 object and a final line feed.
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
The HTML scope message is “Declared architecture. Observations are unavailable.”

Both formats show isolation, layer permissions, external grants with reasons, component permissions and module permissions.
Each permission gives only one condition for an import.
The report excludes test policy and custom rules.

The validator still examines these fields.
The [inspect command](model.md#inspection) reports build information and observations separately.
An empty list of observations can incorrectly suggest a completed inspection.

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

The fixed targets are `contents`, `context`, `containers`, `layers` and `components`.
Each object has one target with the form `kind-id`.
The kinds are `system`, `person`, `external`, `container`, `layer` and `component`.

Only the fixed kind and the schema ID supply the fragment.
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
| Host, access to private data | Only the selected model through the supplied file system | A file system with only the model and no environment access gives both reports |
| Browser, active content or remote requests | Fixed embedded `html/template`, plain text values and local fragments only | Hostile labels stay text. Each link has one target. No scripts, event attributes or resource requests occur. |
| Terminal, control characters | Escape control characters in diagnostics. Use character references in HTML and Unicode escapes in JSON. | Report and check tests cover C0, DEL and C1 controls. JSON strings keep their original values. |
| Report, loss of data | Complete preparation and write length test | Short writes, failed writes and cancellation give failure |
| Local storage, disclosure | The caller selects the destination and file permissions | No automatic files, network access, telemetry or environment values |
| Memory, large models | ID indexes and references for membership and relationship lists | Large repeated groups keep their counts and order |

The command uses no Go loader, record reader, external process or GitHub client.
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
