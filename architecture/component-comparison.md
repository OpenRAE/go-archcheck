# Component comparison and return paths

This design compares two component reports and explains one component dependency.
It applies the rules in [decision 0013](../docs/decisions/0013-structural-metrics.md).

[Inspection](inspection.md) defines the build, the [component report](inspection.md#component-report-version-2), the common streams and the help text.
The [model](model.yaml) gives the component boundaries.

## Command interface

| Command | Result |
| --- | --- |
| `starchart inspect -components -base base.json` | The changes from the base report to the current build |
| `starchart inspect -components -edge api:store` | The dependency of `api` on `store`, with its return path |

Both commands accept `-json`.
`-edge` needs `-components`.
`-base` needs `-components`, or `-impact` for a [package snapshot](package-impact.md).

The command rejects each of them with the other and with `-component`.
`-edge` can also select the cycle of a [component trial](component-trial.md).

A comparison already explains each new edge and shows all components.

A colon separates the two component IDs of `-edge`.
An empty file name, an empty ID or an absent colon is a usage error.
These argument checks precede file access and give status 2.

The base file is the unchanged JSON output of `starchart inspect -components -json` in the base checkout.
The caller copies it below the current directory.

The command writes no file and never starts a build of the base revision.
A complete comparison gives status 0, also when it shows a new cycle.
[Decision 0013](../docs/decisions/0013-structural-metrics.md) sets no threshold.

## Components and interfaces

| Component | Responsibility |
| --- | --- |
| `command` | Reads the flags, the model and the bytes of the base file. Writes the reports and diagnostics. |
| `code` | Validates the base report, measures the current build, compares the reports and finds return paths. |

`code.CompareComponents(ctx, dir, m, base)` accepts the base bytes and gives one comparison or an error category.
`code.ExplainComponentEdge(ctx, dir, m, from, to)` gives one edge report or an error category.
The command keeps the file access, so the code package receives no file name.

Both functions use the complete current measurement of `code.InspectComponents`.
The dependencies between components and layers stay the same.

## Base report

### Read

The command reuses `systemReader` from the [system command](system-boundaries.md).

- The name must be a relative path with forward slashes.
  Each segment has only letters, digits, `_`, `.` and `-`, and must differ from `.` and `..`.
- Each parent must be a directory and the target must be a regular file. The reader rejects symbolic links.
- `os.Root` keeps the open operation below the current directory.
- The limit is `model.ReportLimit`, 8 MiB. The reader stops one byte after the limit.

The command opens only the name from `-base`.
File and package names in the report are data for comparison and output.

### Validation

The producer writes one canonical byte sequence for each result.
Thus, validation can rebuild the report and compare bytes.

1. Decode the JSON into the version 2 report type. Ignore unknown fields until the last step.
2. Check the query name and the version.
3. Check that the evidence is complete.
4. Check the values that no other part of the report repeats.
   - The module path and each package path are valid Go import paths, and each package is in the module.
   - The Go version is valid, and the target is a known Go target.
   - Each component ID occurs once, and each owner has a component row.
   - No package matches a test support pattern.
   - Each import joins two different assigned packages.
   - Each site has a file name, and a line and a column of at least one.
5. Build the report again from these values with the code that measures a build.
   This gives the sorted tags and patterns, the owners of each edge, the neighbors and the counts.
6. Encode the new report. It must equal the input, byte for byte.

The last step rejects unknown, missing, repeated and reordered fields, a second JSON value, invalid UTF-8, repeated items and false counts.
A separate JSON schema cannot check the counts or the owners, so it adds nothing here.
The byte check also rejects a report after a tool changes its format.

### Completeness

A report is complete when all these conditions are true.

- No scope field is null.
- `gaps` has no items.
- `component` is null, because a filtered report omits edges.

The current report must also be complete.
The caller sets `GOOS`, `GOARCH` and `CGO_ENABLED` explicitly, because host defaults leave gaps.
[Build settings](inspection.md#build-settings) gives the conditions for a known Go version and tag list.

### Compatibility

Both reports must agree on each item that decision 0013 names.

| Item in decision 0013 | Evidence | Control |
| --- | --- | --- |
| Report semantics | `query`, `version` | Exact values |
| Module | `scope.module` | Equal values |
| Go toolchain | `scope.goVersion` | Equal values |
| Target | `scope.goos`, `scope.goarch` | Equal values |
| Build tags | `scope.tags` | Equal lists |
| Cgo | `scope.cgo` | Equal values |
| Test scope | `scope.tests` | Equal values |
| Test support patterns | `testSupport` | Equal lists |
| Workspace and dependency selection | Not in the report | The caller uses the same procedure for both builds |

The command cannot verify the last item.
The report excludes workspace peers and external modules.
A different workspace or dependency version thus adds no import to the report.

A workspace can select a different toolchain, but `goVersion` records that change.

Settings such as `-race`, `GOEXPERIMENT` and `GOAMD64` add build tags that are not in a `-tags` list.
Each of them leaves `tags` unknown, so the command refuses the comparison.

## Comparison

The command compares the complete reports in this order.

1. Compare the assignments by package path.
   A package is added, removed or reassigned to a different component.
2. Compare the package pairs in `edges` and `internal` together, without their owners.
   A pair is an added or a removed import.
   A new position or one more site for the same pair is not a change.
3. Compare the component edges by their two IDs.
   An edge is new or removed.
4. Find a return path in the current report for each new edge.
5. Compare the neighbors and the counts of each component.

An ownership change without a code change gives reassigned packages and no changed imports.
It can still give new edges, removed edges and return paths.

### Withheld trends

The trend of a component is the difference of its two counts.
An ownership change affects these components:

- The old owner and the new owner of each reassigned package.
- The owner at each end of each import from or to a reassigned package, in each report.

The second rule includes a component that only imports the reassigned package.
Its count can change without a change in its code.

For an affected component, `ownershipChanged` is true and `trend` is null.
The report still shows both counts and the changed neighbors, because each count is correct for its revision.
Added and removed packages do not withhold a trend.

A component ID that occurs in only one report is an addition or a removal.
The absent side is null, and `trend` is null.
A new ID for the same packages thus gives one removed component, one added component and reassigned packages.

## Return paths

An edge from A to B closes a cycle when B also has a path to A in the graph.
The search uses `edges` of the complete current report and never `internal`.

It reuses the shortest path search of the [import path query](inspection.md#shortest-path) without a change.
Each component ID takes the place of a package path.
The edges are in ID order, so the first ID sequence in UTF-8 byte order wins between equal paths.

Each step gives the complete component edge with all its package pairs and sites.
The reader needs all the sites, because one remaining import keeps the dependency.
Several steps can repeat an edge in different return paths, so the output grows with the number of new edges.

A return path through components does not prove a Go import cycle.
Two packages of one component can supply the two ends.

```mermaid
flowchart LR
    subgraph api
        A1[api/v1]
        A2[api/types]
    end
    subgraph store
        S[store]
    end
    A1 -->|Selected edge| S
    S -->|Return path| A2
```

## Reports

`Scope`, `Assignment`, `Edge`, `Pair`, null values, escaping, order and line endings follow the [component report](inspection.md#output).
All fields are mandatory.
Empty lists are `[]`.

### Component comparison version 1

```text
Report     = {query: "component-comparison", version: "1", scope: Scope, gaps: [string],
              testSupport: [string],
              packages: {added: [Assignment], removed: [Assignment], reassigned: [Reassigned]},
              imports: {added: [Pair], removed: [Pair]},
              edges: {added: [Explained], removed: [Edge]},
              components: [Change]}
Reassigned = {package: string, from: string, to: string}
Explained  = {edge: Edge, returnPath: [Edge]}
Change     = {id: string, base: Count?, current: Count?, trend: Count?,
              ownershipChanged: bool, incoming: Neighbors, outgoing: Neighbors}
Count      = {incoming: integer, outgoing: integer}
Neighbors  = {added: [string], removed: [string]}
```

One `scope` applies to both builds.
`gaps` is always empty.
Removed items give the sites of the base report, and added items give the current sites.

The first step of `returnPath` starts at the target of `edge`, and the last step ends at its source.
An empty list means that no return path exists.

`components` has a row only for a component that has a changed neighbor, has an ownership change or occurs in one report.
All other components have equal counts and neighbors.

```text
query "component-comparison" version="1"
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=false
gaps []
testSupport <testSupport>
package added <package> <component>
package removed <package> <component>
package reassigned <package> from=<from> to=<to>
import added <from> <to>
    site <file>:<line>:<column>
import removed <from> <to>
    site <file>:<line>:<column>
edge added <from> <to>
  import <from> <to>
    site <file>:<line>:<column>
returnPath found=<found>
return <from> <to>
  import <from> <to>
    site <file>:<line>:<column>
edge removed <from> <to>
  import <from> <to>
    site <file>:<line>:<column>
component <id> base=<base> current=<current> trend=<trend> ownershipChanged=<ownershipChanged> incomingAdded=<added> incomingRemoved=<removed> outgoingAdded=<added> outgoingRemoved=<removed>
```

The first four lines always occur.
`returnPath` follows each new edge, and one `return` line follows for each step.

### Component edge version 1

```text
Report = {query: "component-edge", version: "1", scope: Scope, gaps: [string],
          testSupport: [string], edge: Edge, returnPath: [Edge]}
```

Text starts with the same four lines.
The `edge`, `returnPath` and `return` lines follow in the same form, without the word `added`.

This query needs one build only, so unknown settings stay in `gaps` and permit status 0.

## Failures

The first failure stops the command with status 1 and no report.
Each message has the prefix `starchart inspect: ` and one line feed.
The errors of the [component report](inspection.md#failures) also apply.

The model check comes first.
The base checks follow in the order below and precede the load.

| Class | Condition | Message |
| --- | --- | --- |
| Read | Unsafe name, absent file, link, special file or read error | `cannot read base report` |
| Read | More than 8 MiB | `base report exceeds 8 MiB` |
| Malformed | Text that does not decode into the report type | `base report is malformed; write it again with starchart inspect -components -json` |
| Incompatible | Other query name or version | `base report is incompatible: not component report version 2` |
| Incomplete | Filter | `base report is incomplete: component filter` |
| Incomplete | Null scope field | `base report is incomplete: unknown <field>` |
| Incomplete | Other gap | `base report is incomplete: evidence gap` |
| Malformed | Failure of a later validation step | The same message as above |

The other new messages follow.

| Condition | Message |
| --- | --- |
| Null scope field in the current build of a comparison | `current report is incomplete: unknown <field>` |
| Other gap in the current build of a comparison | `current report is incomplete: evidence gap` |
| Different scope value or test support list | `base report is incompatible: different <item>` |
| No current edge between the two components of `-edge` | `component dependency not found` |

`<field>` is the first unknown field in the order `goVersion`, `goos`, `goarch`, `tags`, `cgo`.
`<item>` is the first difference in this fixed list: `module`, `goVersion`, `goos`, `goarch`, `tags`, `cgo`, `tests`, `testSupport`.
An unknown ID in `-edge` gives `component not in model` before the load.

No message contains a file name, an argument or report data.
Cancellation gives `inspection canceled` at each stage.

## Data flow and protection

```mermaid
flowchart LR
    Caller[Developer or CI]
    BaseJob[Base checkout job]
    subgraph Workspace[Workspace boundary]
        BaseFile[(Base report)]
        Model[(Model file)]
        Source[(Module files)]
    end
    subgraph Process[Starchart process]
        CLI[Command]
        Reader[Bounded reader]
        Validate[Base validation]
        Measure[Current measurement]
        Compare[Comparison]
        Search[Component path search]
    end
    Go[Go toolchain]
    BaseJob -->|Component report| BaseFile
    Caller -->|Flags and base name| CLI
    CLI -->|Base name| Reader
    BaseFile -->|Bytes up to the limit| Reader
    Reader -->|Bytes| Validate
    Validate -->|Complete base report| Compare
    Model -->|YAML| CLI
    CLI -->|Valid model| Measure
    Source -->|Source| Measure
    Go -->|Build evidence| Measure
    Measure -->|Complete current report| Compare
    Measure -->|Edges| Search
    Compare -->|New edges| Search
    Search -->|Return paths| Compare
    Compare -->|Comparison or error category| CLI
    CLI -->|Report on stdout| Caller
    CLI -->|Diagnostics on stderr| Caller
```

For an `-edge` query, the measurement supplies the search directly and no base file exists.

The protected assets are the integrity of the comparison, the files outside the workspace and the private names in reports.
The base report crosses a trust boundary, because a different job or revision writes it.

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| The base name selects a private or special file | Safe relative names, no links, regular files only, `os.Root` | Parent paths, absolute paths, links, directories and pipes give the read error |
| Report data selects a file | The code package receives bytes and opens no name from them | A report with an outside file name gives the same result without that file |
| A large report exhausts memory | Read limit before the decoder | One byte over the limit stops the command |
| A changed or partial report gives a false result | Repeated measurement and byte comparison | Changes to counts, owners, order, fields and length all stop the command |
| Unknown settings hide a different build | Complete evidence in both reports and equal scope | Each null field and each different item stops the command |
| A boundary change looks like a code change | Imports compared without owners, trends withheld | An ownership change alone gives no import change and no trend for affected components |
| A filter hides evidence | A base report with a filter is incomplete, and a comparison has no filter | A filtered base report stops the command |
| Report names add terminal lines or leak through errors | JSON fields and fixed messages | Control characters stay escaped, and marker text never reaches standard error |

A valid report can still state false facts, because it has no signature.
The caller must take the base report from a trusted job.
The caller also controls the match between the report and its revision.

The base file must stay unchanged while the command reads it.
Reports disclose package names, file names and ownership, so the caller must protect both files and the output.
