# Architecture model, versions 1 and 2

The model describes one Go module. The default model is `architecture/model.yaml`.

The `version` field selects the JSON schema that defines the format: [version 1](../schema/model.schema.json) or [version 2](../schema/model-v2.schema.json).

Version 2 has all the version 1 fields and two more prohibitions for rules. The checker also applies the semantic rules on this page.
For steps to create a model, see the [task guide](check-module.md#set-up-the-model).

## Contents

| Element | Content |
| --- | --- |
| `version` | The model format version. The value is the integer `1` or `2`. |
| `module` | The Go module path. |
| `system`, `people`, `external_systems` | The C4 context. Each element has an `id`, a `name`, and a `description`. |
| `relationships` | Connections between elements and containers. Each has `from`, `to`, `description`, and optional `technology` fields. |
| `containers` | Deployable or runtime units. Each has an `id`, a `name`, a `technology`, and a `description`. |
| `layers` | Package groups. Each has an `id`, a `directory`, a `description`, a `uses` list, and an `external` list. Each external entry has a `path` and a `reason`. The optional `isolated` field prohibits dependencies between components in the same layer. |
| `components` | Package owners. Each has an `id`, a `description`, a list of `containers`, and a list of `packages`. The optional `depends_on` and `modules` lists permit dependencies on other components and external modules. |
| `test_modules` | External modules that test files can import. |
| `test_support` | Optional list of test support package patterns. Examples include shared fakes and conformance suites. |
| `rules` | Rules for imports, symbols, import paths, and methods. Each rule has an `id`, a `description`, a `scope`, and a `fix` message. The `scope` selects `layers` and has a `test_files` flag. Each rule has one or more [prohibitions](#prohibitions). The optional `except_components` list excludes components from the rule. |

## Prohibitions

Each prohibition is a list with one or more different entries.

| Field | Version | Entry | Finding |
| --- | --- | --- | --- |
| `forbid_imports` | 1 and 2 | Import pattern | A direct import that matches the pattern. |
| `forbid_symbols` | 1 and 2 | Builtin function or `importpath.Name` | A use of the symbol. |
| `forbid_reachable` | 2 | Package pattern in this module | An import path from a package in the scope to a package that matches the pattern. |
| `forbid_methods` | 2 | `package`, `receiver` and `method` | A use of the method. |

This version 2 rule has the two new prohibitions.

```yaml
- id: service-storage
  description: The service must use the public API.
  scope:
    layers: [service]
    test_files: false
  forbid_reachable: [example.com/m/internal/store/...]
  forbid_methods:
    - package: example.com/m/api
      receiver: Client
      method: Delete
  fix: Use the public read operation.
```

In a method entry, `package` is the exact import path of the package that declares the type.
The package can be in this module, in a dependency or in the standard library.

The `receiver` is the name of the type, without a pointer star or type arguments.
The `method` is an exported name.

## Matching

- A package pattern or import pattern matches its base path. A pattern that ends in `/...` also matches each path below the base path.
- An external pattern stops at a module boundary. Each nested module or `/vN` version needs its own external entry.
- A path match ends at a path segment boundary. The path `k8s.io/apiserver` is outside `k8s.io/api/...`.
- A forbidden symbol matches an exact name. The code check reads uses of builtin functions and package-level functions and variables from other packages. It names a function of the `unsafe` package by its qualified name, for example `unsafe.Sizeof`.
- A forbidden method matches one declaration. A method with the same name on a different type does not match.
- A use of a promoted method matches the type that declares the method. A type alias or a type that only embeds the method matches nothing.
- An interface method matches uses through that interface. It does not match the methods that implement it.

## Model checks

The model must contain one YAML document. The checker reports schema findings by JSON pointer.
It checks the rules below when the model meets the schema.

- The system, people, external systems, containers, and components have unique IDs in one group. Layers and rules each have their own group of unique IDs.
- Each relationship connects two different elements or containers. Each other reference uses an ID from the applicable group.
- Layer directories cannot overlap. Layer uses and component dependencies cannot contain cycles or references to themselves.
- Module paths, package patterns, and forbidden import patterns must have valid Go paths. Component and test support package patterns must name paths in the module.
- External entries in a layer have distinct paths outside the Go standard library.
- All package patterns for a component must belong to one layer. Component package patterns cannot overlap.
- A component in an isolated layer cannot depend on another component in the same layer.
- If a component depends on a component in a different layer, its layer must list that layer in `uses`.
- A forbidden symbol must name a builtin function or use `importpath.Name` with an exported `Name`.
- A `forbid_reachable` pattern must name paths in the module. Only a final `/...` can contain `...`.
- A forbidden method must have a valid import path without `...`, a Go type name and an exported method name.

## Code checks

A model finding stops the check before the checker loads packages.
A design record finding does not. The checker reports record and code findings together.

The checker loads the module's packages and test files with `golang.org/x/tools/go/packages`. It checks the rules below.

- The module path in `go.mod` must match `module` in the model.
- Each package must belong to a layer. The schema permits only layer directories below the module root.
- To import a package in a different layer, the importing layer must list that layer in `uses`.
- To import a package from another module, the layer must have a matching `external` entry.
- If the model has components, each package must have a component. Each component package pattern must match at least one package.
- To import a package in a different component, the importing component must list that component in `depends_on`.
- To import a package from another module, the importing component must also list that module in `modules`.
- Test files can import packages from `test_modules` without a layer or component entry.
- Only test files and test support packages can import test support packages. Test files can import them without a component dependency. The layer check still applies.
- A rule applies to the layers in its `scope` unless `except_components` excludes the component. For test files and test support packages, `test_files` must also be `true`.

Import and symbol findings use file paths relative to the module root and physical line numbers.
Go `//line` directives do not change these locations.

The checker first loads packages for the operating system and architecture in its Go environment.
A build constraint or file name suffix can exclude a Go file from that load.

For an excluded file, the checker selects the first matching port from its Go 1.27 port list.
It gives priority to first-class ports. It loads the package for that port with cgo disabled.

The go command selects the files for each port with the effective build settings of that port.
These settings include the tags in `GOFLAGS` and the architecture feature tags of the port, for example `amd64.v1`.

Each excluded file can cause a maximum of one more load. The checker includes only new files from each load.

The checker reports files and directories that it cannot read.
Examples include a file with the `ignore` build tag and a file that needs cgo on a different port.

If all files of a package are excluded, the checker still checks the other packages.
It reports the excluded files as `unread-path` findings.
Syntax, type and import errors still stop the load.

### Path and method checks

The checker uses only the active build for `forbid_reachable` and `forbid_methods`.
The Go environment selects this build. The checker does not add files from other ports.

A model without these prohibitions needs no additional load.

The rule scope and the exceptions apply to the file with the first import or the method use.

The path can then go through any package in the module. It stops at packages of other modules.

With `test_files: false`, a path contains only production code.
A test support package can end such a path, but it cannot continue one.

With `test_files: true`, the checker also examines each test variant separately.

An external test package has the layer and the component of the package that it tests.

For each source and target, the finding shows one shortest path.
For equal lengths, the first path in package, file, line and column order applies.

Each step gives the import site. A method finding gives the site of the call, method value or method expression.

Sites have the form `file:line:column`, with byte columns that start at one.

```text
service/s.go:3: service-storage: path example.com/m/service -> example.com/m/api at service/s.go:3:8 -> example.com/m/internal/store at api/a.go:3:10 breaks the rule: The service must use the public API.
	fix: Use the public read operation.
service/s.go:7: service-storage: use of example.com/m/api.Client.Delete at service/s.go:7:4 breaks the rule: The service must use the public API.
	fix: Use the public read operation.
```

A package or method that the complete build does not contain gives no finding.
A call through a stored function value does not give a second finding.

The checker does not predict which method an interface call runs.

An error stops the check with status `1` and no findings.

| Diagnostic after `starchart: ` | Correction |
| --- | --- |
| `check go.mod in the current directory` | Run the command from the module root and correct `go.mod`. |
| `check the Go build and its dependencies` | Correct the build for the active target. |
| `incomplete package inventory` | Make the evidence complete. For example, a method rule cannot check a file that uses cgo. Exclude the component of that file, or set `CGO_ENABLED=0` if the file is not necessary. |

## Design records

Design records are Markdown files. The default directory is `architecture/designs`.

A record file name has the form `NNNN-slug.md`. `NNNN` has four digits.
The slug has lowercase letters and digits in groups separated by hyphens.

A record starts with YAML front matter between two `---` lines.
Each line ends with LF or CRLF. The closing line can also be the end of the file.

The `design` field must be an integer that matches the number in the file name. Each record has a different design number.

The `issue` field must be a positive integer. The `title` field must be a string that is not blank.

The checker does not convert other YAML types. For example, `1.0` is not an integer, and `true` is not a string.
Put quotation marks around a title that YAML reads as a different type, such as a number or a date.

With `-base-model` and `-base-designs`, the checker reports a structural change that adds no record with a new design number.
A new slug for an existing design number is not a new record.

The structural comparison ignores formatting, names, descriptions, technologies, reasons, and fix messages.
It includes the model version and the ID, scope, exceptions and prohibitions of each rule.

See [Number a design record](check-module.md#number-a-design-record) for the number of a new record.

## Design-number reservations

`starchart reserve` creates an annotated GitHub tag `design/NNNN` with the message `issue: N`.
The tag points to the commit that was at the tip of the default branch when the command read it.

The command starts with one more than the largest number in the local design record names and existing reservation tags.
It tries the next number if GitHub reports that the reference already exists. The maximum number is `9999`.

If the request to create a reference gets no response, the command stops and reports an unknown outcome.
Each successful call creates a new tag, keeps existing tags, and prints the number as four digits.

The `reserve` command reads a GitHub token from `GH_TOKEN`. The token needs write access to the repository contents.
See [Reserve a design number](check-module.md#reserve-a-design-number) for the procedure.

The optional `-reservations` check reads a local file and skips empty lines.
Each other line has the full tag reference, the object type, and the tag subject, separated by tabs.
The reference must have the form `refs/tags/design/NNNN` with a number from `0001` to `9999`.

The object type must be `tag` and the subject must be `issue: N` for the tag to match a record for issue `N`.

A record needs no tag when its design number is the same as its issue number.
The checker reports a finding for any other record without an annotated tag.
It also reports a finding when the tag of a record names a different issue or no issue.

A malformed line or duplicate tag reference is an error. An empty file enables the check with zero reservations.
See [Check reservation tags](check-module.md#check-reservation-tags) for the steps to write and use the file.

## Command

```sh
starchart [-model path] [-designs dir] [-base-model path -base-designs path] [-reservations path] [-code=false]
starchart view [-model path] [-format html|json] [-observed [-tests] [-path FROM TO]]
starchart reserve -repo owner/name -issue N [-designs dir]
starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector | -path FROM TO | -components [-component ID | -base FILE | [-edge FROM:TO] [-omit PATH:PATH | -model path]] | -suggest [-model path] | -snapshot REVISION [-model path] | -impact -base FILE (-package PATH | -symbol selector | -head FILE -revisions BASE:HEAD -changes FILE) | -report UNIT -revision REV [-bind JSON]...]
```

All forms use the module root as the working directory.
An interrupt cancels Go package loading. A canceled check exits with status `1`
and does not print `starchart: no findings`.

Paths for `-model` and `-designs` are relative to that root. Other path flags accept relative or absolute paths.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-model` | `architecture/model.yaml` | Current model file. `inspect` has no default. |
| `-designs` | `architecture/designs` | Current design record directory. This flag applies to checks and reservations. |
| `-base-model` | Empty | Model file from the base revision. Requires `-base-designs`. |
| `-base-designs` | Empty | File with the base revision's record names, one for each line, as `git ls-tree --name-only` prints them. Requires `-base-model`. |
| `-reservations` | Empty | Local file of reservation tags. |
| `-code` | `true` | When `false`, checks the model and design records and skips Go package loading and code checks. The path and method rules of version 2 use only the active build. |
| `-repo` | Required for `reserve` | GitHub repository in `owner/name` form. |
| `-issue` | Required for `reserve` | Positive issue number for the reservation. |

| Exit status | Check | Reserve | Inspect | View |
| --- | --- | --- | --- | --- |
| `0` | No findings. The checker prints `starchart: no findings` to standard output. | The command prints the reserved number to standard output. | A complete report on standard output. | A complete report on standard output. |
| `1` | Findings or an error on standard error. | An error. The command writes diagnostics to standard error. | A fixed diagnostic or, for `-components`, model findings on standard error. | An error or model finding on standard error. |
| `2` | Usage error or a request for help. | Usage error or a request for help. | Usage error or a request for help. | Usage error or a request for help. |

## Inspection

`starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector | -path FROM TO | -components [-component ID | -base FILE | [-edge FROM:TO] [-omit PATH:PATH | -model path]] | -suggest [-model path] | -snapshot REVISION [-model path] | -impact -base FILE (-package PATH | -symbol selector | -head FILE -revisions BASE:HEAD -changes FILE) | -report UNIT -revision REV [-bind JSON]...]` reads one active build without design records.

Only `-components`, `-suggest -model path` and `-snapshot REVISION -model path` read an architecture model.
With `-model path`, `-components` reads a second model for a [trial](#component-trial).

`-impact` reads reports and loads no build.

It preserves the build environment and disables external package drivers.
It does not combine files from other targets as the ordinary checker does.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-tests` | `false` | Include separate test variants. |
| `-json` | `false` | Write compact JSON. Path reports, component reports, snapshots and impact reports have version `"2"`. All other reports have version `"1"`. |
| `-symbol` | Empty | Select a declaration and its uses in this module. With `-impact`, propose a change to one exported function, method or type. |
| `-type` | Empty | Select the type for an interface check. Requires `-interface`. |
| `-interface` | Empty | Select the interface for `-type`. |
| `-path` | `false` | Show one shortest directed import path with a source site for each step. Requires two selectors. |
| `-components` | `false` | Count the direct component dependencies of the production build. |
| `-component` | Empty | Show one component and its edges. Requires `-components` and a component ID from the model. |
| `-base` | Empty | Show the changes since the component report in this file. Requires `-components`. With `-impact`, read the base snapshot from this file. |
| `-edge` | Empty | Show one component dependency and its return path. Requires `-components` and `FROM:TO`. With a trial, select the cycle. |
| `-omit` | Empty | Try the build without the imports of the second package in the first package. Requires `-components` and `PATH:PATH`. |
| `-suggest` | `false` | Show candidate layers and component owners. |
| `-model path` | None | Use a validated model with `-suggest`, `-snapshot` or `-components` only. With `-components`, try this model on the same build. |
| `-snapshot` | Empty | Write a JSON snapshot with this commit ID. The snapshot always includes tests. |
| `-impact` | `false` | Show the owners, importers, candidate tests and declaration uses of a change. Requires `-base`. |
| `-package` | Empty | Propose a change to this package. Requires `-impact`. |
| `-head` | Empty | Read the head snapshot from this file. Requires `-impact`, `-revisions` and `-changes`. |
| `-revisions` | Empty | Give the expected commit IDs as `BASE:HEAD`. Requires `-impact`, `-head` and `-changes`. |
| `-changes` | Empty | Read the changed file names from this file. Requires `-impact`, `-head` and `-revisions`. |
| `-report` | Empty | Write the import report of this module for a unit ID. Requires `-revision` and always writes JSON. |
| `-revision` | Empty | Full Git object ID of the checkout. Requires `-report`. |
| `-bind` | None | Revision of one selected module as a [binding](system.md#report-and-binding). Requires `-report`. Repeat for each module. |

All six Boolean flags accept explicit values.
All flags accept any order, one or two hyphens, and repetition.
The last value applies.

`--` or the first operand ends flag processing.
Without `-path`, no operands are valid.
With `-path`, exactly two operands are required after the flags.

The command accepts `-suggest` with `-tests`, `-json` and an optional `-model path` or `-model=path`.
It rejects operands and combinations with an active `-path`, `-components`, `-symbol`, `-type` or `-interface`.
An explicit model requires a final true value for `-suggest` or `-components`, or `-snapshot`.

Each model argument must be a nonempty relative path with forward slashes.
Each segment must match `^[A-Za-z0-9_.-]+$` and must differ from `.` and `..`.
The path cannot start with a hyphen.

A syntax error in any occurrence gives status 2 before file access.

The command rejects `-path` with `-symbol`, `-type` or `-interface` before the load.
It also rejects `-components` with `-tests` or another query.
Only one of `-component`, `-base` and `-edge` is valid, and none of them permits an empty value.

Only one of `-omit` and `-model` is valid with `-components`. The command rejects both with `-component` and `-base`.

The command rejects `-snapshot` and `-impact` with `-tests` or another query.
`-impact` requires exactly one of `-package`, `-symbol`, and `-head` with `-revisions` and `-changes`.

A commit ID has 40 or 64 lowercase hexadecimal digits and is not all zeros.
The two IDs of `-revisions` must differ.

`-h` and `-help` write help to standard error and give status `2`.

Both formats use the same sorted evidence and end each line with a line feed.
Text fields use JSON escaping.

With no query flag, the inventory contract stays the same.
It has no `query` field.

JSON fields are mandatory.
Empty collections are arrays and unknown values are `null`.
The JSON version is independent of the model version.

| Report element | Fields |
| --- | --- |
| Report | `version` (`"1"`), `scope`, `gaps`, `packages`. |
| Scope | `module`, `goVersion`, `goos`, `goarch`, `tags`, `cgo`, `tests`. |
| Package | `path`, `name`, `variant`, `forTest`, `files`. |
| File | `path`, `imports`. |
| Import | `path`, `kind`, `module`, `replacement`, `line`, `column`. |

`goVersion` and `tags` are unknown, except in [component reports](#component-reports) and [snapshots](#package-impact).
`goos` and `goarch` report only validated explicit environment settings after a successful load.
`cgo` reports an explicit `CGO_ENABLED` value of `0` or `1`, or a selected source import of `C`.

Unknown settings do not prove that two builds agree.

Unknown scope fields add their names to `gaps`.
Unknown ownership adds `module`, and an unavailable physical source location adds `site`.
These gaps permit status `0` and do not remove source files or imports.

A package identity comprises `path`, `variant` and `forTest`.
The variants are `production`, `internal`, `external` and `recompiled`.

Production uses a null `forTest`.
Other variants name the package under test.

Synthetic test executables are excluded.
A genuine command whose path ends in `.test` remains in the report.

Files use paths relative to the physical module root, with slash separators.
Import coordinates point to the opening quote or backtick of the path literal.
Lines and byte columns start at one and ignore `//line` directives.

Source links that resolve outside the module stop inspection and ordinary checks.

Both commands reject source overlays in the effective `GOFLAGS`, including settings saved with `go env -w` and defaults of the Go installation.
Inspection also rejects conflicting active module declarations for the same physical root.

Test-only directories have no production entry.
With `-tests`, their test variants remain in the report.
Compiler-generated inputs that are absent from the source file list are excluded.

Import kinds are `main`, `dependency`, `standard`, `cgo` and `unknown`.
Dependencies include other workspace modules.

Replacements retain the original module identity: `replacement` is `none`, `local` or `module`.
Reports exclude replacement directories.

Unknown ownership has a null module and replacement.
Standard and cgo imports have a null module and replacement `none`.

Gaps use ascending name order.
Packages use identity order.
Files use path order, then the compact JSON of their sorted imports.

Imports use path, line, column, kind, module and replacement order.
Strings use UTF-8 byte order, numbers use numeric order, and null precedes known values.
The [inspection design](../architecture/inspection.md#report-version-1) defines the complete version `"1"` contract.

An invalid module, load error, incomplete inventory or cancellation produces no report.
Operational diagnostics exclude raw errors and arguments.
An output error can leave part of a report, so consumers must check the exit status.

See [safe operation](check-module.md#inspect-the-current-build) before inspecting an untrusted build.
Inventory reports disclose package names, module paths and relative file names, so control access to them.

### Ownership candidates

`starchart inspect -suggest` shows candidate layers and component owners for the active build.
It reads no default model.

With `-model path`, the file must be a regular file below the module root.
No segment can be a symbolic link.
The command checks the schema, semantic rules and module path before the build.

The report starts with `query` (`"suggest"`), `version` (`"1"`), `scope`, `gaps` and `model` (true for an explicit model).
The following lists complete the report.

| Field | Contents |
| --- | --- |
| `assignments` | Each observed package with its declared layer and component IDs |
| `ownershipGaps` | Packages without a layer or component in the explicit model |
| `candidates` | One directory, layer ID, exact package list and reason per group. A null ID indicates a new layer. |
| `unresolved` | Root packages, invalid directories or paths, and conflicts with declared layers |
| `packages` | The inventory with separate test variants and observed imports |

A gap or unresolved package permits status 0.
Invalid arguments give status 2 with `starchart inspect: invalid arguments` and help.

A model error gives status 1 with `starchart inspect: check the architecture model`.
A module mismatch gives status 1 with `starchart inspect: model module does not match go.mod`.
The common inventory errors apply.

See the [ownership report](../architecture/inspection.md#ownership-report-version-1) for grouping rules, reasons, field order and text output.

### Import reports

`starchart inspect -report UNIT -revision REV [-bind JSON]...` writes one import report for `starchart system`.
See [Make a Go import report](check-system.md#make-a-go-import-report) for the steps.
The [system reference](system.md#go-import-reports) gives the resolution rules.

`-report` accepts `-tests`. It rejects `-json` and each other query.

| Condition | Status | Message |
| --- | --- | --- |
| Binding that is not valid, for a different consumer or language, or for a module that already has one | `2` | `invalid binding` |
| Other usage error | `2` | `invalid arguments` |
| Unknown target, build tags or cgo setting | `1` | `set GOOS, GOARCH and CGO_ENABLED, clear GOEXPERIMENT, GOFIPS140 and settings such as GOAMD64, and omit -race, -msan, -asan and -compiler from GOFLAGS` |
| Name or size outside the report format | `1` | `a name or size does not fit import report version 1` |

Help follows each message with status `2`.
The common inventory errors apply.

### Declaration and type queries

A selector is `import/path.Name`.
Only `-symbol` also accepts `import/path.Receiver.Method`.
Use Go identifiers, including private names.

Do not use `_`, a pointer star or type arguments.
A package member cannot have the name `init`.
A method can.

A dot in an import path can give two symbol candidates.
The build must identify one declaration by path, kind, receiver and name.
Different declarations give an ambiguity error.

Matching test variants retain separate results, even at the same source site.

String flag values can follow a space or `=`.
Empty selectors, operands, mixed queries and incomplete comparison pairs give status `2` before loading.
Use `-type` and `-interface` together with tests disabled.

The final value `-tests=false` is permitted.

The symbol query accepts package functions, variables, constants, types and aliases.
It also accepts explicit concrete methods and explicit interface methods.
It excludes local objects, fields, promoted declarations and inherited interface members.

It rejects selectors that use an alias as a receiver.

A method declared through an alias belongs to the named base type.
Use that base type in the selector.
The declaration and its enclosing `from` context use the base type as the receiver.

Promoted uses refer to the actual declaring receiver.
Generic uses refer to the original declaration, without type arguments in the report.

Each reference uses typed object identity and an original module source file.
Its site points to the identifier, with the physical coordinates defined above.
A dependency or standard-library declaration has a null site and adds `site` to `gaps`.

References from dependencies stay out of the report.

| `use` | Evidence |
| --- | --- |
| `call` | A direct function or concrete method call that `StaticCallee` resolves |
| `dynamic-call` | A call through the selected function variable or interface member with an unknown runtime target |
| `value` | A function, concrete method or interface member used as a value |
| `reference` | Another use of a variable, constant or type, including a conversion |

A stored function value does not prove a later call to the original function.
Deferred calls and goroutines use the same rules.
The nearest function or method declaration supplies `from`, including inside function literals.

Name sites distinguish repeated `init` functions.
An initializer outside a function uses `package`, including its function literals.

The comparison keeps both selected names, including aliases.
It checks value and pointer satisfaction separately with `types.Implements` in one production build.
False is a complete answer.

Unresolved type parameters or an interface that is not a method set give two null results and the gap `types`.
An invalid or incomplete type stops the query, even for an empty interface.
Satisfaction proves no call or runtime target.

Original cgo files without typed original syntax add `syntax` and supply no references.
Declarations available only in compiler-generated inputs have a null site and add `site`.
An empty reference list with `syntax` cannot prove absence of uses in those files.

Each query has its own version `"1"` schema, identified by `query` and `version`.
All fields are mandatory, in the order below.
The common encoding and scope rules above apply.

| Report element | Fields in order |
| --- | --- |
| Symbol report | `version`, `query` (`"symbol"`), `scope`, `gaps`, `results` |
| Result | `declaration`, `references` |
| Comparison report | `version`, `query` (`"implements"`), `scope`, `gaps`, `type`, `interface`, `value`, `pointer` |
| Declaration | `package`, `kind`, `receiver`, `name`, `site` |
| Identity | `path`, `variant`, `forTest` |
| Site | `file`, `line`, `column` |
| Reference | `package`, `site`, `use`, `from` |
| From | `kind`, `receiver`, `name`, `line`, `column` |

Declaration kinds are `func`, `var`, `const`, `type`, `method` and `interface-method`.
Only methods and interface members have a non-null receiver.
Both comparison operands have kind `type`.

`value` and `pointer` are Boolean or null.

The `from` kind is `func`, `method` or `package`.
For `package`, all other `from` fields are null.
Functions and methods have a name, line and column.

Only a method has a non-null receiver.

Results sort by declaration identity, kind, receiver, name and site.
References sort by identity, site, use and all `from` fields in schema order.
Identities and sites compare in schema order, with the string, number and null rules above.

Equal records keep their multiplicity.
Gaps are unique and sorted.

Both text queries start with these lines.
Each placeholder is the compact JSON value of its field.

```text
query <query> version=<version>
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=<tests>
gaps <gaps>
```

A symbol result uses these lines, with one reference line for each use.

```text
declaration <package> <kind> <receiver> <name> <site>
  reference <package> <site> <use> from=<from>
```

A comparison uses these lines.

```text
type <type>
interface <interface>
value <value> pointer <pointer>
```

A valid selection with no uses gives status `0` and `references: []`.
Unsupported comparisons also give status `0` with the explicit gap.
The following selection errors give status `1` and no report.

Each diagnostic starts with `starchart inspect: ` and ends with a line feed.

| Condition | Diagnostic |
| --- | --- |
| No declaration, or a non-type for `-type` | `no matching declaration in the active build` |
| Different declarations match | `ambiguous declaration` |
| A selected interface name is not an interface | `interface selector names no interface` |

The type resolves before the interface.
Missing required semantic evidence uses `incomplete package inventory`.
Common load, cancellation and write rules stay the same.

Reports disclose private names, receivers, source sites, uses, enclosing declarations and satisfaction results.
They exclude source bodies, signatures, constant values, type arguments, environment values and absolute host paths.
Control access to both formats.

The queries keep no persistent index and make no call graph.

### Import path reports

The first selector is the source and the second is the target.
A path alone selects the production identity, even with `-tests`.
A test selector requires `-tests` and all fields in `PATH:VARIANT:FORTEST`.

The test variants are `internal`, `external` and `recompiled`.
`FORTEST` names the package under test.
Selectors compare exact bytes without normalization.

Each path must pass the inventory path checks.
Each slash-separated element contains only ASCII letters, digits, dot, underscore, tilde or hyphen.

An empty element or a final dot in an element is invalid.
A path that starts with a hyphen or contains `...` is invalid.

Patterns, traversal elements, controls and invalid UTF-8 are invalid.
Selectors never become loader patterns, flags or file paths.

Only selected-module inventory entries can be sources or supply outgoing edges.
Direct imports from those entries can also be targets, except `C` and synthetic packages.
These targets include dependencies, workspace peers, replacements, standard packages and imports with unknown ownership.

The search stops at such targets outside the inventory.
Packages that occur only behind these targets are absent from the graph.

The search follows actual typed imports from one build.
Each step must start at the exact preceding target identity.
Different test copies cannot exchange edges, and component membership supplies no edges.

The search selects one shortest directed path.
It orders neighbors by path, variant and `forTest`.
It then orders repeated sites by file, line and byte column.

The first discovered shortest identity sequence wins.
The inventory retains every import occurrence.

Both formats use one ordered result with the same scope and gaps as inventory version `"1"`.
Unknown build settings do not invalidate proven connectivity.
Missing or conflicting required evidence prevents both positive and negative reports.

| Report element | Fields in order |
| --- | --- |
| Report | `version` (`"2"`), `scope`, `gaps`, `from`, `to`, `found`, `steps`. |
| Endpoint | `path`, `variant`, `forTest`, `kind`. |
| Step | `to` (endpoint), `file`, `line`, `column`. |

Each site belongs to the source of that step.
The last step ends at `to`.
Physical coordinates, escaping, empty arrays and final line feeds follow the inventory contract.

Text starts with the scope and gaps lines, then uses these templates.
Each field in angle brackets uses compact JSON escaping.

```text
from <path> <variant> <forTest> <kind>
to <path> <variant> <forTest> <kind> found=<found>
  step <path> <variant> <forTest> <kind> at <file>:<line>:<column>
```

Present endpoints without a directed connection give `found=false` and `steps=[]`, with status `0`.
The same eligible identity gives `found=true` and `steps=[]`, with status `0`.
A real Go import cycle fails the load.

Diagnostics start with `starchart inspect: ` and use these fixed messages.
Operational errors give status `1`.
Invalid arguments give status `2`, then inspection help.

Help alone gives status `2`.
A failed diagnostic or help write gives status `1`.

| Condition | Message |
| --- | --- |
| Invalid arguments | `invalid arguments` |
| Root or module declaration error | `check go.mod in the current directory` |
| Go load or package error | `check the Go build and its dependencies` |
| Missing or conflicting evidence | `incomplete package inventory` |
| Missing or ineligible source | `source package not in module inventory` |
| Missing or ineligible target | `target package not in import graph` |
| Cancellation | `inspection canceled` |
| Report encoding or write error | `cannot write report` |

Evidence checks finish before endpoint selection.
The source check precedes the target check.
The [inspection design](../architecture/inspection.md#path-report-version-2) defines the version `"2"` contract.

### Component reports

`starchart inspect -components` reads and validates `architecture/model.yaml`, then loads one production build.
It measures the observed imports. It does not check them against the permitted dependencies.

The command assigns each production package to its component with the [ownership patterns](#matching).
It excludes test files, packages in `test_support`, the standard library, external modules and `C`.

Each pair of different components with an import gives one directed edge.
The edge keeps all its package pairs and import sites.

The incoming count is the number of components with an edge to this component.
The outgoing count is the number of components that this component has an edge to.
Repeated imports do not change a count.

An isolated component, or a component without packages in this build, has two zero counts.

`-component` selects one component after the calculation.
The report keeps its row, each edge with that component at either end, and all assignments.

JSON fields are mandatory and have the order below.
Empty collections are arrays.

| Report element | Fields |
| --- | --- |
| Report | `query` (`"components"`), `version` (`"2"`), `scope`, `gaps`, `testSupport`, `component`, `assignments`, `components`, `edges`, `internal`. |
| Assignment | `package`, `component`. |
| Component | `id`, `incoming`, `outgoing`, `incomingFrom`, `outgoingTo`. |
| Edge, internal item | `from`, `to`, `imports`. |
| Package import | `from`, `to`, `sites`. |
| Site | `file`, `line`, `column`. |

`internal` gives the imports between packages of one component.
These imports do not change a count, and text omits them.

`scope` and `gaps` have the same meaning as in the inventory, with evidence for two more settings.

- `goVersion` is the version in the `VERSION` file of the selected Go installation.
- `tags` is the sorted `-tags` list of the effective `GOFLAGS`.

Some settings add other build tags, so `tags` is unknown with them.
These settings are `-race`, `-msan`, `-asan`, `-compiler`, `GOEXPERIMENT`, `GOFIPS140` and architecture levels such as `GOAMD64`.

`testSupport` gives the `test_support` patterns of the model.
The report field `component` gives the selected ID, or `null` without a filter.

Text gives the same data with one record on each line.
Both formats sort strings in UTF-8 byte order and sites by file, line and byte column.

Each of these conditions gives status `1` and no report.

| Condition | Message |
| --- | --- |
| Model file error | `cannot read architecture/model.yaml` |
| Model decode error | `cannot parse architecture/model.yaml` |
| No components in the model | `model has no components` |
| Unknown component ID | `component not in model` |
| Different module paths in the model and `go.mod` | `model module does not match go.mod` |
| Production package without a component | `package has no component; run starchart for details` |
| Unknown ownership or missing evidence for an import | `incomplete package inventory` |

The [load, cancellation and write errors](#import-path-reports) also apply.
If the model breaks a rule, the command prints the same findings as `starchart`.

The report shows package names, file names and ownership, so control access to it.
The [inspection design](../architecture/inspection.md#component-report-version-2) defines the complete contract.

### Component comparison

`-base FILE` compares the current build with the unchanged JSON output of `starchart inspect -components -json`.

`FILE` must be a regular file of at most 8 MiB below the current directory.
The command rejects symbolic links.

The file name must be a relative path with forward slashes.
Each part of the name has only letters, digits, `_`, `.` and `-`.

JSON fields are mandatory and have the order below.

| Report element | Fields |
| --- | --- |
| Report | `query` (`"component-comparison"`), `version` (`"1"`), `scope`, `gaps`, `testSupport`, `packages`, `imports`, `edges`, `components`. |
| Packages | `added`, `removed` with `package` and `component`. `reassigned` with `package`, `from` and `to`. |
| Imports | `added`, `removed` with package imports. |
| Edges | `added` with `edge` and `returnPath`. `removed` with edges. |
| Component | `id`, `base`, `current`, `trend`, `ownershipChanged`, `incoming`, `outgoing`. |
| Base, current, trend | `incoming`, `outgoing`. |
| Incoming, outgoing | `added`, `removed` with component IDs. |

`imports` compares package pairs without their owners.
A moved import line, or one more import of the same package, is not a change.

`returnPath` is a shortest path of edges from the target of a new edge back to its source.
Between equal paths, the first sequence of component IDs applies.
An empty list means that the edge closes no cycle.

`components` has only components with a changed neighbor, an ownership change or an absent side.
`trend` is the difference of the counts.
It is `null` if a component is absent from one report, or if a changed package owner affects its counts.

`-edge FROM:TO` gives the report `component-edge` with version `"1"`.
Its fields are `query`, `version`, `scope`, `gaps`, `testSupport`, `edge` and `returnPath`.

Each of these conditions gives status `1` and no report, in addition to the conditions for component reports.

| Condition | Message |
| --- | --- |
| Base file that the command cannot read or does not permit | `cannot read base report` |
| Base file larger than 8 MiB | `base report exceeds 8 MiB` |
| Changed, damaged or inconsistent base report | `base report is malformed; write it again with starchart inspect -components -json` |
| Other report or version | `base report is incompatible: not component report version 2` |
| Base report with a filter | `base report is incomplete: component filter` |
| Unknown setting in the base report | `base report is incomplete: unknown` and the field name |
| Unknown setting in the current build | `current report is incomplete: unknown` and the field name |
| Other missing evidence | `base report is incomplete: evidence gap` or `current report is incomplete: evidence gap` |
| Different setting | `base report is incompatible: different` and the field name |
| No dependency between the components of `-edge` | `component dependency not found` |

The [comparison design](../architecture/component-comparison.md) defines the complete contract.

### Component trial

`-components` with `-omit PATH:PATH` or `-model path` compares two views of one production build.

The first view is the current build with `architecture/model.yaml`.
The second view has one assumption:

- `-omit` hides each direct import of the second package in the first package.
- `-model` applies the owners and permissions of a second model to the same packages.

`-edge FROM:TO` is optional and selects a cycle.
The command writes only the report. The ordinary check does not use a trial.

The second model must be a valid model below the module root.
It must have the `version`, `module` and `test_support` of the current model.

It must give each production package a component. This rule excludes test support packages.

The JSON report has the fields of a [component comparison](#component-comparison), with the `query` value `"component-trial"` and version `"1"`.
`base` is the first view and `current` is the second view.
These fields follow in the order below.

| Report element | Fields |
| --- | --- |
| Report | `assumption`, `unevaluated`, `support`, `cycle`, `permissions`, `restrictions`, `findings`. |
| Assumption | `omitted` with the package import and its sites, or `model` with the path. The other field is `null`. |
| Support | `from`, `to`, `added`, `removed` with package imports. |
| Cycle | `from`, `to`, `before`, `after`. The value is `null` without `-edge`. |
| Before, after | `found`, `sites`, `forwardPath`, `returnPath`. |
| Permissions, restrictions | `added`, `removed` with `field`, `id` and `value`. |
| Findings | `added`, `removed` with `location`, `rule`, `message` and `fix`. |

`support` has the dependencies that both views contain with different package imports.

`forwardPath` is a shortest path from the first component of `-edge` to the second. `returnPath` is a shortest path back.

`found` is true only when both paths exist.
`sites` is the number of different import sites on the two paths.

`permissions` compares the fields of the two models that permit a dependency.
`restrictions` compares the fields that forbid a dependency or apply a rule to more code.
Both lists include the fields that only an unevaluated check uses.

An added permission or a removed restriction makes the policy wider.
A removed permission or an added restriction makes it narrower.

When only one model has a rule, `restrictions` also gives its `rules.except_components` entries.
These entries name the components that the rule does not restrict.

The [trial design](../architecture/component-trial.md#permissions-and-restrictions) gives the fields of each list.

`findings` covers the layer, test support, component, external module and `forbid_imports` checks.

`unevaluated` lists the checks that the trial does not make:

- Compilation, tests and runtime behavior.
- The symbol, import path and method rules.
- Test files and files outside this build.
- Component patterns without a package, and the owners of test support packages.
- Design records.

A complete report gives status `0`, also with a new finding.
Each of these conditions gives status `1` and no report, in addition to the conditions for component reports.

| Condition | Message |
| --- | --- |
| Second model that the command cannot read, does not permit or finds invalid | `check the proposed model; run starchart with -model for its findings` |
| Different value in the second model | `proposed model is incompatible: different` and `version`, `module` or `test_support` |
| Production package without a component in the second model | `proposed model is incomplete: package has no component` |
| Unknown setting in the build | `current report is incomplete: unknown` and the field name |
| Other missing evidence | `current report is incomplete: evidence gap` |
| No dependency between the components of `-edge` | `component dependency not found` |
| No import for `-omit` in the build | `package import not found` |

The [trial design](../architecture/component-trial.md) defines the complete contract.

### Package impact

`-snapshot REVISION` writes the inventory of one build with its tests, a commit ID and, with `-model path`, the package owners.
It also writes the exported functions, methods and types of the production packages, with their uses in the module.

The output is always JSON. Its limit is 32 MiB.

| Report element | Fields |
| --- | --- |
| Snapshot | `query` (`"snapshot"`), `version` (`"2"`), `revision`, `scope`, `gaps`, `model`, `assignments`, `packages`, `declarations`, `interfaceUses`. |
| Assignment | `package`, `component`. |
| Declaration | `package`, `kind`, `receiver`, `name`, `signature`, `typeParameters`, `parameters`, `results`, `site`, `uses`. |
| Interface use | `name`, `parameters`, `results`, `uses`. |
| Uses | `file`, `use`, `sites`. Each site is a pair of line and column. |

A snapshot discloses these names, signatures and source positions. It contains no function bodies.

The command does not read a version `"1"` snapshot. Write both snapshots with the same Starchart version.

`-impact` reads unchanged snapshots. The name and link rules of a [base report](#component-comparison) apply to each snapshot and to the changed file list.
The size limits are different, as the table below shows.

The list has the output format of `git diff --name-only -z --no-renames`. Each name ends with a NUL byte.
The command compares the names with the snapshots and does not open them.

| Report element | Fields |
| --- | --- |
| Report | `query` (`"impact"`), `version` (`"2"`), `proposal`, `scope`, `gaps`, `base`, `head`, `unknown`. |
| Base, head | `revision`, `model`, `affected`, `declarations`, `consumers`, `tests`. |
| Affected package | `package`, `owner`, `evidence`, `reasons`, `files`. |
| Declaration | `package`, `kind`, `receiver`, `name`, `evidence`, `reasons`, `signature`, `site`, `uses`. |
| Use | `path`, `variant`, `forTest`, `owner`, `evidence`, `use`, `file`, `line`, `column`. |
| Consumer, test | `path`, `variant`, `forTest`, `owner`, `evidence`, `reason`, `steps`. |
| Unknown item | `side`, `kind`, `name`, `reason`. |

`proposal` gives the package of `-package` or of the `-symbol` declaration, and `head` is then `null`.
Each step has the fields of an [import path report](#import-path-reports).

An affected package has one or more of these reasons.

| Reason | Meaning |
| --- | --- |
| `changed-file` | The package has a listed file at this revision. |
| `added`, `removed` | Only the head, or only the base, has the package. |
| `reassigned` | The two models give different owners. |
| `changed-declaration` | An exported declaration of the package changed. |
| `proposed` | `-package` selects the package, or `-symbol` selects its declaration. |

`consumers` gives production packages. `tests` gives internal and external test packages.
A package is not a consumer if a change affects its production variant.

Each item has one shortest path to an affected package in the same revision.

`evidence` is `possible` for an import path.
It is `known` for each affected package.
It is also `known` for an affected test variant, with the reason `affected-package` and no steps.

A listed file affects only the variants that contain it. All other reasons affect all variants of the package.

`declarations` compares the exported functions, methods and types of the production packages.
It is empty for `-package`. Each declaration has one of these reasons.

| Declaration reason | Meaning |
| --- | --- |
| `added`, `removed` | Only the head, or only the base, has the declaration. |
| `signature` | The text of a type parameter, a parameter type or a result type differs. |
| `parameter-names` | Only the names of parameters or results differ. |
| `proposed` | `-symbol` selects the declaration. |

The base side keeps the site and the uses of a removed declaration.
The `evidence` of a use separates references from unresolved calls.

| Use evidence | Meaning |
| --- | --- |
| `known` | The source at this site refers to the declaration. |
| `unknown` | The site uses an interface method with the same name and the same number of parameters and results. The target is not resolved, and the site can have no relation to the declaration. |

`consumers` and `tests` still show import paths. A package can thus be a `possible` importer and also have a `known` use.

A `known` test variant belongs to the affected package. It can have no use of the declaration.

No reason states that a change is compatible, or that it has a runtime effect.
The report does not detect or explain these changes:

- A function body or a comment.
- The definition of a type that both revisions have.
- A constant, a variable, an unexported declaration or an exported method of an unexported type.
- A change between a value receiver and a pointer receiver.

The report also gives no use for these sites:

- An assignment or a conversion of a type to an interface.
- A call through a function value. Only the use that takes the value is known.
- A file that imports `C`.

The types can be identical when `signature` differs only in the name of a type parameter or in an alias.

| Unknown reason | Meaning |
| --- | --- |
| `outside-inventory` | Neither snapshot has the listed file. |
| `not-in-changes` | The snapshots show a different file that the list does not contain. |
| `no-supported-change` | The listed production file contains no declaration of the report. |
| `no-typed-syntax` | The file imports `C`, so the report finds no uses in it. |
| `no-component` | The model gives no component for the package. |

A null `side` applies to both revisions.
A snapshot has no content hash, so the report cannot find an omitted file with the same imports and import sites.

`gaps` always has `dynamic-use`, `external-consumer`, `other-build` and `unsupported-change`.
A proposal adds `head`. A snapshot without a model adds `base-model` or `head-model`.

A proposal permits unknown settings. A comparison requires two complete snapshots with equal settings.

Each of these conditions gives status `1` and no report. `<side>` is `base` or `head`.

| Condition | Message |
| --- | --- |
| File that the command cannot read or does not permit | `cannot read <side> report` or `cannot read changed file list` |
| Snapshot larger than 32 MiB, or list larger than 8 MiB | `<side> report exceeds 32 MiB` or `changed file list exceeds 8 MiB` |
| Changed or damaged snapshot | `<side> report is malformed; write it again with starchart inspect -snapshot REVISION` |
| Other report or version | `<side> report is incompatible: not snapshot report version 2` |
| Unknown setting | `<side> report is incomplete: unknown` and the field name |
| Other missing evidence | `<side> report is incomplete: evidence gap` |
| Commit ID that differs from `-revisions` | `<side> report has a different revision` |
| Different setting | `head report is incompatible: different` and the field name |
| Incorrect list format | `changed file list is malformed; write it with git diff --name-only -z --no-renames` |
| Package that the base snapshot does not have | `package not in base report` |
| `-symbol` declaration that the base snapshot does not have or support | `exported function, method or type not in base report` |
| Selector with two different matches | `ambiguous declaration` |
| More than 250,000 uses on one side | `impact report exceeds 250000 declaration uses` |
| More than 250,000 steps on one side | `impact report exceeds 250000 path steps` |
| Snapshot larger than 32 MiB during capture | `snapshot exceeds 32 MiB` |

The report does not permit you to omit tests.
See [Trace a package change](check-module.md#trace-a-package-change) for the steps.
The [package design](../architecture/package-impact.md) and the [declaration design](../architecture/declaration-impact.md) define the complete contract.

## View command

`starchart view` writes one validated model as HTML on standard output.
Use `-format json` for the equivalent JSON report.
The default model path is `architecture/model.yaml` and the default format is `html`.

The model path must be a relative file path with no `..` segment and must differ from `.`.
The command rejects unknown flags and flags for check or reserve.

Only `-path` accepts positional arguments.
The last value of a flag applies.

Format names are case-sensitive.

Use `starchart view -help` for help on standard error.

Status `0` means that the command wrote a complete report.
Status `1` means a model finding, file error, inspection error, cancellation, rendering error or output error.
Status `2` means incorrect usage or a request for help.

Diagnostics and help go only to standard error.
An output failure or late cancellation can leave partial or complete bytes on standard output.
The command does not retry a write.

Cancellation cannot interrupt a blocked reader or writer.

The report shows system context, directed runtime relationships, containers, layers and components.
It includes every container membership, package pattern and owner layer.
It shows layer isolation, permitted layer uses, external grants and reasons, permitted component dependencies and module permissions.

Each permission is one condition for an import.
Runtime relationships do not grant import permission.
Test policy and custom rules are validated but excluded from the declarations.

In the default report, observed imports, findings and resolved package lists are unavailable.

The default JSON report has `report_version: 1`, the model's `model_version`, and `scope: "declared"`.
The root also has `module`, `system`, `people`, `external_systems`, `relationships`, `containers`, `layers` and `components`.
The [report design](architecture-views.md#report-format) defines all object fields.

JSON lists preserve declaration order, including parallel relationships.
Reverse component memberships preserve component order.
Empty collections are `[]`.

HTML groups relationships by source in order of first occurrence.
Rows within each source group preserve declaration order.

Absent relationship technology is `""` and absent isolation is `false`.
IDs retain their model values. Reference fields identify their target namespace.

HTML and JSON use the same report data.
Decoded JSON preserves descriptive values.

The report version is independent of the model version.
An incompatible report change requires a new report version.

The same program and inputs produce the same bytes, with a final newline for JSON.
For an observed report, the inputs include the source, the dependencies and the build settings.

The command creates no files and starts no browser.
The caller selects output file permissions and must protect private paths and descriptions.
Treat strings from JSON as untrusted data.

A symbolic link can reach outside the working directory.
Trust the selected file location.

Large models and buffered output can exhaust host memory.
Host resource limits apply.

### Observed build

| Flag | Meaning |
| --- | --- |
| `-observed` | Loads the current Go build and adds its imports and findings. |
| `-tests` | Includes test variants. Requires `-observed`. |
| `-path FROM TO` | Adds one shortest import path. Requires `-observed`. |

The `-path` flag uses the selectors of [import path reports](#import-path-reports).
Put both selectors after all flags.

The report compares packages and imports with the owners, layers, permissions, test support and custom import rules.
It includes only the current build.
The ordinary check also examines other targets, unread files, patterns without packages, symbols, path and method rules, and design records.

The JSON report has `report_version: 2`, `scope: "observed"` and the additional object `observations`.
This object has `build`, `gaps`, `packages` and `path`.
The [report design](architecture-views.md#json-version-2) defines the fields.

| Evidence | Result |
| --- | --- |
| Import without a finding | HTML label “Observed” and an empty `findings` list. This is not a permission. |
| Import with a finding | HTML label “Observed, Prohibited” and the location, rule, message and fix of each finding. |
| Permitted component dependency without an import | “No observed import in this build.” |
| Package without a component | `owner: null` and “Owner unavailable”. |
| Unknown build setting | A null value, a name in `gaps` and “Unavailable”. |
| Known packages without a path | `found: false`, no steps and “Unreachable in this build.” |

All these results give status `0`.
Missing necessary evidence gives status `1` and no report.

The diagnostic is `starchart: observations unavailable: ` and an [inspection message](#import-path-reports).
A model for a different module gives `starchart: model module does not match go.mod`.

## System interface checks

Each module keeps its own model and check result.
Use [the system command](check-system.md) to compare reports from separate units.
A system permission cannot suppress a local finding.
