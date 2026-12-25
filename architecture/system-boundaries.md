# System interface checks

This design specifies the local comparison in [decision 0016](../docs/decisions/0016-system-boundaries.md).
Each Go module keeps its own model and check result.

Each local check and the system check must pass in CI.
A system permission cannot change a local result.

## Components

```mermaid
flowchart TD
    C[cmd/starchart] -->|files and CI inputs| M[internal/model]
    C -->|validated inputs and context| K[internal/code]
    C -->|unit, revision, bindings and build directory| K
    M -->|document values| S[schema]
    K -->|types and native names| M
```

The command selects `system` before the module and reservation commands.
It controls file access, cancellation and output.
The comparison has no package loader, adapter, credential lookup, network request or subprocess.

The comparison accepts version 1 reports from separate producers.
`starchart inspect -report` is the [producer for Go](#go-report-producer).
The [Python producer](python-producer.md) supplies reports for Python packages.

The producers do not start the comparison.

The schema package compiles each embedded schema with its own identifier.
It shares the compiler and the sorted leaf errors with the module check.
The model package validates references.

The code package builds indexes for owners, public names and permissions.

The code package compares reports with these indexes.
Its result uses separate `Denial` and `Gap` types with structured evidence.

The local check keeps `finding.Finding` and its schema error conversion.
The system parsers return fixed `InputError` rules.
They do not copy schema error text into the result.

This boundary prevents input values and host paths in diagnostics.
The schema package shares validation logic, but the system path does not use the local finding conversion.

The comparison checks input counts before it builds indexes.
It bounds input gaps and service declarations before it adds results.

Owner indexes use native name segments for Go and Python.
The comparison builds these indexes once per check.

The checker keeps the packages, dependencies and process rules of [the architecture model](model.yaml).
[Design 0139](designs/0139-python-producer.md) adds the container for the Python producer.
The schema package has no process operations.

## Data flow

```mermaid
flowchart LR
    subgraph Build["Trusted CI boundary"]
        CI[CI operator] -->|approved policy| Policy[(System YAML)]
        Git[(Build inputs and checkout revisions)] -->|selections and commits| CI
        Go[Go command]
    end
    subgraph Evidence["Producer boundary"]
        G([starchart inspect -report]) -->|validated import observations| R[(Local JSON reports)]
        A[Python producer] -->|import observations| R
    end
    subgraph Local["Checker process boundary"]
        Read([Read and validate]) -->|units, grants and reports| Compare([Compare evidence and permissions])
        Embedded[(Embedded schemas)] -->|shape rules| Read
        Read -->|input gaps| Write([Format result])
        Compare -->|observations, declarations, gaps and denials| Write
    end
    CI -->|unit, revision and bindings| G
    Go -->|packages, module selections and directories| G
    Policy -->|intent| Read
    CI -->|paths, expected revisions and bindings| Read
    R -->|untrusted bytes| Read
    Write -->|stdout result and exit status| CI
    Write -->|stderr diagnostics| User[Local operator]
```

## Document conventions

Both schemas use [JSON Schema 2020-12](https://json-schema.org/draft/2020-12).
Each object has only the fields that its definition lists.
All fields are mandatory unless the definition specifies an alternative or an optional field.

Each scalar is a nonempty string unless the definition gives a different type.
Lists are arrays and can be empty unless a minimum applies.
Comparisons use exact case.

An ID matches `[a-z][a-z0-9_-]{0,62}` in full.
A repository or contract reference has one or more slash-separated ID segments.
A revision is a full Git object ID with 40 or 64 lowercase hexadecimal digits.

The null object ID is invalid.
All regular expressions apply to the complete string.
A version field for a document contains the string `"1"`.

Producer versions and dependency versions have separate meanings.

## System model

`schema/system.schema.json` specifies one YAML document.
This example gives the complete shape.

```yaml
version: "1"
units:
  - {id: shop, repo: team/shop, language: go, root: example.org/shop}
  - {id: stock, repo: team/stock, language: go, root: example.org/stock}
interfaces:
  - {owner: stock, id: read, imports: [example.org/stock/api]}
  - {owner: stock, id: http, service: contracts/stock/v1}
permissions:
  - {consumer: shop, provider: stock, interface: read}
services:
  - {consumer: shop, provider: stock, interface: http}
```

- `units` has at least one entry. Each ID identifies one unit. A repository reference can have several units.
- `language` is `go` or `python`. Each language and root pair has one owner.
- Each owner and interface ID pair occurs once. Exactly one of `imports` and `service` occurs.
- `imports` lists one or more exact public names. Each name occurs once per language across all interfaces. Wildcards give no access.
- `service` is an opaque contract reference. Each reference has one interface. The checker never opens it.
- Each grant list has unique triples. The consumer and provider IDs must differ. All units and provider interfaces must exist.
- `permissions` accepts only import interfaces in the consumer language. `services` accepts only service interfaces and permits different languages.
- A service grant declares intent only. It gives no import permission. Cycles between units are valid.

For Go, [module.CheckPath and module.CheckImportPath](https://pkg.go.dev/golang.org/x/mod/module) validate roots and import names respectively.
`model.Within` compares complete path segments.
The deepest declared root owns a public name.

A parent cannot publish a nested unit's package.
Public names exclude the Go path segment `internal`.

Python names use dots between [identifiers](https://docs.python.org/3/reference/lexical_analysis.html#identifiers).
Version 1 accepts the ASCII subset `[A-Za-z_][A-Za-z0-9_]*` except Python 3 hard keywords.
This subset avoids Unicode normalization conflicts.

[PEP 8](https://peps.python.org/pep-0008/#package-and-module-names) gives style guidance only.
Equal roots and roots that contain another root at a dot boundary cause an ownership error.
Public names must equal the owner root or start with that root and a dot.

## Import report

`schema/import-report.schema.json` specifies one JSON object per unit.
The example shows one complete Go build.

```json
{
  "version": "1",
  "producer": {"name": "inventory", "version": "0.1.0"},
  "unit": "shop",
  "revision": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
  "scope": {"language": "go", "goos": "linux", "goarch": "amd64",
            "tags": [], "cgo": false, "tests": true},
  "coverage": {"status": "complete", "gaps": []},
  "imports": [{
    "source": "example.org/shop",
    "target": "example.org/stock/api",
    "site": {"path": "main.go", "line": 8, "column": 2},
    "resolution": {"kind": "go", "module": "example.org/stock",
                   "version": "v1.2.0", "revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
  }]
}
```

The producer name is an ID.
Its version matches `[A-Za-z0-9][A-Za-z0-9._+-]{0,63}`.
The unit ID and scope language must agree with the model.

Each source belongs to the report unit.
Each target gives the absolute native import name after relative import resolution.

A site gives a unit-relative file and physical line and UTF-8 byte column.
Both numbers are integers from 1 through 2147483647.

For Python, the path starts at the directory that contains the root import package.

Go scope has OS and architecture IDs, distinct build tags, and Boolean `cgo` and `tests` fields.
Each tag matches `[A-Za-z0-9_.]+`.
Python scope has only `language: python`, `interpreter` (a producer version string), `platform` (an ID) and `tests` (Boolean).

Each report covers one configuration.
CI compares the scope with the expected configuration and runs separate comparisons for other configurations.
The host configuration has no effect.

`complete` means that the producer checked every applicable file and import in that scope.
It has an empty gap list.
`incomplete` has one or more gap IDs.

An incomplete report gives a gap even with no imports.
All units must have reports, including units with only service interfaces.
Only complete evidence can establish an empty import set.

### Resolution alternatives

| `kind` | Other fields | Meaning |
| --- | --- | --- |
| `go` | `module`, `version`, optional `replacement`, optional `revision` | Original module path and selected version |
| `standard` | None | Go standard library |
| `python` | `package`, `detail`, optional `revision` | Import package root and target detail |
| `unknown` | None | Coverage gap |

The resolution kind must agree with the language unless it is `unknown`.
A Go selection uses a canonical module version or `local` for a workspace or main module.
`module.Check` validates each version and path pair for a remote module.

A replacement has either `{local: ID}` or `{module: PATH, version: VERSION}`.
The local ID must equal the resolved provider unit ID.
CI maps that unit ID to the actual build input without a host path.

A remote replacement has a canonical version.

The [original module](https://go.dev/ref/mod#go-mod-file-replace) determines the import namespace.
The replacement determines the source selection for the binding.

The target must belong to the resolved root at a segment boundary.
A declared Go module must agree with the deepest matching unit.
A different selection under a declared root gives a gap.

A local replacement that names a different unit or an unknown ID gives an `unresolved-provider` gap.
A remote replacement that names a different declared unit also gives a gap.

For a standard import, `model.IsStandard` must return true without a matching unit.
For Python, `package` gives the import root, independent of the distribution name.

`detail` is `exact` or `collapsed`.
A collapsed target gives a gap when an interface rule needs its submodule.
This applies to a target that names a different unit or a parent of a declared Python root.

If the package and a unit overlap, their roots must agree.

Other collapsed targets stay with the local check, for example a standard library package.
A collapsed target in the same unit has no interface rule.

A missing or inconsistent resolution gives a gap.
An exact target outside all unit roots stays with the local check if its resolution is consistent.
Version 1 cannot verify a local replacement for an external module.

That selection gives an `unresolved-provider` gap.

A same-unit import uses the report revision.

Any supplied same-unit revision must agree.
Each cross-unit import must have a provider revision and a CI binding.

## Go report producer

`starchart inspect -report UNIT -revision REV [-bind JSON]...` gives the import report of one Go build.
[Inspection](inspection.md#command-interface) specifies the flags, messages and exit codes.
The command uses the load, inventory and source evidence of that design.

The caller supplies the facts that the build cannot prove.
These are the unit ID, the checkout revision and the provider revisions.
The build supplies all other facts.

### Bindings

The producer accepts the same JSON value as `starchart system -bind`.
Thus CI writes each binding once and gives it to both commands.
`model.ParseBinding` checks each value.

The producer also rejects these bindings before the load:

- A consumer that is not the report unit
- A resolution kind that is not `go`
- A second binding for the same original module

A binding adds a revision only if its full selection equals the selection from the build.
The comparison includes the original module, version and replacement.

The producer ignores a binding that agrees with no import.
The system check reports that binding as unused.

### Selection rules

The resolution comes from the module of the package that Go selected for the import.
A nested module thus keeps its own identity, although its path starts with the path of its parent.

| Build evidence | Resolution without a revision |
| --- | --- |
| Standard package | `standard` |
| Package of the report module | `go`, module path, version `local` |
| Workspace peer, which is a main module | `go`, module path, version `local` |
| Versioned module | `go`, module path, selected version |
| Module with a versioned replacement | As for a versioned module, plus the replacement module and version |
| Module with a local replacement | As for a versioned module, plus `local` with the provider ID of the binding |
| Unknown owner, or no version for a module that is not a main module | `unknown` |

Imports from the report module never use a binding.
The comparison uses the report revision for them.

For a local replacement, the module path in the `go.mod` file of the selected directory must equal the original path.
Go accepts a different path, but then the code comes from a different module.
The caller must make sure that the provider ID names that directory.

A selection without an equal binding stays in the report.

| Selection without an equal binding | Report entry | System result |
| --- | --- | --- |
| Version or workspace peer, with or without a versioned replacement | `go` without `revision` | `unresolved-provider` for a declared unit |
| Local replacement | `unknown` | `unresolved-provider` |

A report cannot give a local replacement without a unit ID.
Without its replacement, the entry gives a false selection. Thus the producer gives `unknown`.

The same rule applies if the `go.mod` file is missing or gives a different path.
In a vendored build, Go compiles the copy in `vendor` and gives no module directory.
Thus a vendored local replacement also gives `unknown`.

These entries are observed imports with their sites.
Coverage thus stays `complete`, and the system check can name each site.

### Report contents

The producer name is `starchart`.
Its version is the main module version in the Go build information.
An empty version or `(devel)` gives `devel`.

Each source is the path of the importing package.
An external test package gives the path of the package under test.
Its own path can be outside the module root.

Several test variants can contain one file.
The producer removes identical entries and uses the entry order of the [comparison result](#result-contract).
The report omits the pseudo-import `C`, because it names no package.

The scope needs explicit or proven `goos`, `goarch`, `tags` and `cgo` values.
An unknown value stops the report.

The producer reads no directory name into the report.
Sites are relative to the module root, and a local replacement gives only the unit ID.

The producer encodes the report once.
It gives these bytes and the final line feed to `model.ParseImportReport`, which is the parser of the system check.

Only accepted bytes go to standard output.
This applies the [report schema](../schema/import-report.schema.json), the native name rules and the size limits.

## Command and evidence

```text
starchart system -model FILE [-format text|json]
  [-report UNIT=FILE]... [-expect UNIT=REV]... [-bind JSON]...
```

The flags `-h` and `-help` show help.
Help lists these flags, the default text format, the local file boundary and all exit codes.
The main help lists `system`.


Each binding is one JSON argument.
For the example above, CI supplies this value.

```json
{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}
```

CI obtains each binding from the build inputs independently of the reports.
It maps local IDs to actual checkouts.
The binding contains the exact resolution object with the revision.

Only Go and exact Python resolutions qualify.
Each ordered unit pair has at most one selection per run.
Several imports can share that binding.

1. Validate the model before you index any reports.
2. Make sure that each unit has exactly one report path and one expected revision.
3. Reject unknown units, duplicate keys, repeated files and duplicate bindings.
4. Compare the report ID and revision with the CI unit and expected revision.
5. Compare the provider report with its own expected revision.
6. Compare the full selection and revision with the binding and the provider evidence.
7. For each verified cross-unit import, find the exact public name.
8. Make sure that a grant exists for that consumer, provider and interface.

Gap rules are `invalid-model`, `invalid-report`, `unsupported-version`, `missing-report`, `missing-expectation`, `duplicate-input`, `unknown-unit`, `revision-mismatch`, `incomplete-coverage`, `insufficient-detail`, `unresolved-provider`, `invalid-binding`, `missing-binding`, `input-error` and `resource-limit`.
A report with a different unit ID gives `invalid-report`.

A collapsed target that needs a submodule gives `insufficient-detail`.
The repair directs the user to a report with exact targets for the provider.

A missing provider revision gives `unresolved-provider`.
Its repair is `Give the exact provider selection and revision in the report. For a Go report, use starchart inspect -bind.`
A conflicting or unused binding also gives a gap.
Invalid policy stops comparison.

Invalid unit evidence blocks decisions that depend on that unit.
An invalid binding blocks only its ordered consumer and provider pair.
An unknown provider in a binding cannot block other pairs.

Other independent checks continue.
A private target gives `private-import`.

A public target without permission gives `missing-permission`.
For private imports, the repair directs the consumer to a public interface.
For missing grants, it identifies the necessary permission.

## Result contract

Text has four sections in order.
They are `Observed imports`, `Declared services`, `Findings` and `Coverage gaps`.
Empty sections show `none`.

Import and service entries use one line each.
Diagnostics use two lines each.

Import lines give both units and revisions, site, target and decision.
Service lines give the consumer, provider, interface and contract.

Diagnostics give a rule, location, message and repair.
Import gaps include the consumer, provider when known, and physical site.

The location format is `CONSUMER -> PROVIDER PATH:LINE:COLUMN`.
An unknown provider omits ` -> PROVIDER`.
For example:

```text
missing-report shop: The comparison lacks valid evidence.
fix: Supply -report shop=FILE.
```

JSON has the following closed shape.
Brackets indicate arrays in this type definition.
A question mark indicates an optional field.

```text
Result = {version:"1", reports:[ReportInfo], imports:[Observation],
          services:[Declaration], findings:[Denial], gaps:[Gap]}
ReportInfo = {unit, revision, producer, scope, coverage}
Observation = {consumer, provider, consumerRevision, providerRevision,
               source, target, site, resolution, interface?, decision}
Declaration = {consumer, provider, interface, service}
Denial = {observation:Observation, rule, message, fix}
Gap = {rule, unit?, provider?, site?, message, fix}
```

Fields with input names keep their input types.
Both revision fields use the revision type.
Other scalar fields are strings.

`reports` gives the valid report headers.
`imports` contains verified cross-unit observations with decision `allow` or `deny`.
Only private imports omit the interface.

Each denial contains its full observation.
Service declarations come only from valid policy.
Gaps identify the affected units and site when available.

Empty arrays stay present.
Sort each array by the byte order of its compact deterministic JSON entries, except for a final overflow gap.
Remove only identical result entries after input checks.

| Exit | Condition | Streams |
| --- | --- | --- |
| 0 | Complete evidence without denials | Result on stdout |
| 1 | Denial, gap, invalid data or operational failure | Result on stdout when possible |
| 2 | Help, missing model flag, bad flag syntax, format error or positional argument | Help or usage on stderr |

A repeated singleton flag gives a usage error.
A missing report or expectation gives status 1 even without any repeatable flags.
Data errors include malformed bindings.

JSON mode emits one result for data errors.
Operational errors use the `starchart:` prefix on stderr.
Examine the context between reads, during comparison and before and after output.

Cancellation and short or failed writes force status 1.
A broken stream can contain a partial result.
CI accepts only a complete result with status 0.

## Protection and verification

CI controls the working directory and keeps its files stable during comparison.
The checker treats all file contents as untrusted data.
It accepts only regular input files below the working directory.

Each path uses forward slashes and matches `[A-Za-z0-9_.-]+` per segment.
Empty segments, `.` and `..` are invalid.
Examine each component with `Root.Lstat` to reject symbolic links.

Use [os.OpenRoot](https://pkg.go.dev/os#OpenRoot) for confined access.
Report sites follow the same syntax without file access.

| Boundary and asset | Threat | Control | Verification |
| --- | --- | --- | --- |
| CI to checker, policy integrity | Duplicate or hidden fields | Strict decoding before indexing | Repeat escaped keys and add unknown fields |
| Producer to checker, evidence integrity | Wrong owner or stale selection | Independent expectations and bindings | Change a replacement, nested root or commit |
| Build to Go producer, evidence integrity | Local replacement by a different module | Comparison with the declared module path | Replace a module with a directory that declares a different path |
| Caller to Go producer, evidence integrity | Revision for a different selection | Equal full selections before a revision applies | Bind a different version |
| Go producer to report, host data | Absolute replacement or checkout path | No directory fields in the report type, relative sites and strict path syntax | Use an absolute replacement path and search the report |
| Files to checker, host data | Path escape or implicit access | Confined explicit reads only | Try links, drive paths, traversal and network paths |
| Files to checker, availability | Excessive work or output | Input and result limits | Test each limit and one more |
| Checker to log, confidentiality | Terminal commands or host paths | Fixed diagnostics and safe fields | Inject control codes and absolute paths |
| Checker to CI, result integrity | False success | Checked writes and context | Cancel and simulate a short write |

Use [encoding/json/v2](https://pkg.go.dev/encoding/json/v2) with strict defaults and `RejectUnknownMembers` for typed input.
The default decoder rejects duplicate names and invalid UTF-8.
Use `jsontext` tokens to measure depth before conversion.

For YAML, inspect one `yaml.Node` tree before conversion.
Use unique string keys and ordinary string scalars for the model.
Reject aliases, anchors, merge keys, explicit tags and extra documents.

These checks preserve information that a map conversion can lose.
Validate the resulting values against the embedded schemas before typed decoding.

The size limits are 1 MiB per model and 8 MiB per report.
The other limits are 4 KiB per binding and 32 MiB for all inputs together.
Read one extra byte to detect excess data.

Charge all bytes read, including the extra byte, before you return a size or read error.
Stop further reads when the aggregate budget is exhausted.

Allow 16 container levels, 256 units, 100000 imports in total and 512 bytes per string.
Allow a maximum of 1000 distinct entries.
Remove duplicates during comparison and sort once at the end.

If a 1001st distinct entry occurs, retain 999 entries and add a final overflow gap.

Resource limits force status 1.
Binding limits give `resource-limit`, as do model and report byte limits.

Use fixed messages without raw errors, unknown keys, environment values or file arguments.
Reject control characters and unsafe names before output.

A dishonest producer can omit imports.
CI must protect producers, policy, bindings and checkout contents.

The checker cannot authenticate revisions or detect dynamic imports, service traffic or API compatibility.
CI must isolate special files and prevent changes during file access.

## Acceptance test cases

Two offline Go repositories pass their independent module checks.
The same fixtures give a system denial for a private import.
A public import needs the exact grant even with a service declaration.

A system grant leaves a local denial intact.
Tests cover complete empty reports, missing evidence, Python detail and replacement identity.

The Go producer makes reports for two offline modules.
The system check allows the public package and denies the private package.
Tests cover a nested module, both replacement forms and a version without a binding.

Command tests compare both streams and all exit codes.
Parser fuzz tests verify strict decoding and bounded failure.
