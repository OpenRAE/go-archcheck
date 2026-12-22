# Package inspection for one Go build

This design specifies the inventory in [proposal 0011](../docs/decisions/0011-semantic-evidence.md).
[Decision 0019](../docs/decisions/0019-starchart.md) gives the command name.
The [model](model.yaml) gives the component boundaries.

[Semantic evidence](semantic-evidence.md) specifies the two queries that use the same build.

## Command interface

The command package selects `inspect` before the ordinary flag check.
It uses the current directory as the module root.

It reads no architecture model, design record, reservation or revision.
The ordinary command and `reserve` keep their flags and exit status.

The help text is as follows.

```text
usage: starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector]
Inspect one Go build in the current module.
With no query, show packages and direct imports.
  -tests               Include separate test variants for inventory or -symbol.
  -json                Write JSON version 1 instead of text.
  -symbol selector     Show a declaration and its uses in this module.
  -type selector       Check the value and pointer against -interface.
  -interface selector  Select the interface for -type.
Use import/path.Name or, for -symbol only, import/path.Receiver.Method.
Omit the pointer star. Use -type and -interface together without -tests.
A gap identifies a limit of the evidence.
```

General help adds the first line after the flag list.
Seven spaces replace `usage: ` in general help.
Ordinary error messages stay the same.

A separate Go `flag.FlagSet` uses `ContinueOnError`, two Boolean flags and three string flags.

Both Boolean flags start at false.
Go flag syntax permits any flag order, one or two hyphens, repeated flags and explicit Boolean values with `=`.
The last value of each flag applies.

A final `--` ends flag processing.
No operands or other options are valid.

The command discards the flag parser output.
It sends the help text to standard error on `flag.ErrHelp` (`-h` or `-help`).

For other usage errors it sends `starchart inspect: invalid arguments` and then the help text.
Both cases give status 2.

Only a complete report goes to standard output.
Status 0 includes an empty inventory.
The command sends one diagnostic line to standard error for an operational error.

Each line starts with `starchart inspect: `.
The following errors give status 1.

| Condition | Message |
| --- | --- |
| Root or module declaration error | `check go.mod in the current directory` |
| Go load or package error | `check the Go build and its dependencies` |
| Missing or conflicting inventory data | `incomplete package inventory` |
| Context cancellation | `inspection canceled` |
| Report encoding or write error | `cannot write report` |

The command checks the context before output.
It writes one report through a buffered writer and checks the encoder, writes and final flush.
A short write is an error.

A diagnostic or help write error gives status 1 without a second attempt.
A write error can leave part of a report on the stream.
Consumers must check the exit status.

## Load boundary

`code.Inspect(ctx, dir, tests)` gives the command one inventory or an error category.
The command owns the interrupt context, flags, streams and both report formats.

The code package owns Go types and file positions.
The command receives only report data or an error category.

The loader uses `modulePath` and the physical absolute root directory.
The shared load function accepts a `packages.Config` and patterns.
It calls `packages.Load` and checks `packageErrors`.

The checker keeps its two load modes, port selection and test setting.
Inspection bypasses `graphBuilder.addRoots` because that function combines variants and files.

Inspection takes one copy of the environment.
It sets `GOPACKAGESDRIVER=off` in that copy to select the Go driver.
It keeps the workspace, target, flags and cgo settings.

Both commands reject source overlays in the effective `GOFLAGS`, including settings saved with `go env -w`.
The shared check accepts Go flag boundaries and rejects unterminated quotes.
It rejects both `-overlay` and `--overlay`, with or without a value.

The configuration includes the root directory, caller context and test selection.
The only source pattern is `./...`.

Inspection uses `LoadAllSyntax | NeedModule | NeedForTest`.
One typed graph gives each import its actual target variant and module.
This costs memory for dependency syntax but avoids a join of types from different loads.

A visit to the graph also finds test copies outside the root list.
The loader checks cancellation between packages.
No graph or inventory persists after the command stops.

A second query is necessary only for imports without module data.
The same Go driver loads `std` with `NeedName | NeedFiles` and tests off.
A match requires the same package path and physical directory in both queries.

This query supplies no types or inventory roots.
An error in this optional query leaves the affected owners unknown.
Cancellation always stops inspection.

## Scope and gaps

The report gives the module declaration and the test selection.
Go selects the files with its effective build settings.
The public package API does not give all these settings.

| Field | Evidence |
| --- | --- |
| `goVersion` | Unknown. The module language version and the Starchart runtime cannot identify the selected Go toolchain. |
| `goos`, `goarch` | Each explicit target setting in the Go driver environment after a successful load. Use only known Go target names. |
| `tags` | Unknown. The driver does not give the effective tag list. |
| `cgo` | Explicit `CGO_ENABLED` values 0 and 1 give false and true. A selected source import of `C` also proves true. |
| `tests` | The Boolean value from the command. |

An absent or unrecognized setting gives null.
The existing `ports()` list supplies the GOOS and GOARCH names.
The vocabulary limits disclosure and does not select files.

The loader reads `GOFLAGS` from the process environment or the Go environment file to reject source overlays.
It does not use these flags to infer scope settings.

Host defaults cannot prove the target.
The caller controls the revision and the stability of the workspace during inspection.

Each unknown scope field adds its field name to `gaps`.
Other gap names are `module` for unknown ownership and `site` for an unavailable file position.
A gap describes a limit of the evidence.

It does not remove a package, source file or import from the inventory.
These limits permit status 0.
Two reports with unknown settings cannot prove that the builds agree.

A valid module with no matching packages gives an empty package list.
Only the existing no-files exception for `matched no packages` permits an empty error entry.
The inventory omits that entry.

The loader rejects an ill-typed package or a package with a module error.
A source package needs a name, a path and a file list.

A directory with only test files has no production entry.
With `-tests`, its test variants remain in the report.

A failed source load, dependency error, type error or missing required fact stops the report.
A conflict between observations also stops the report.
No partial inventory represents a successful load.

## Package identity

The inventory includes packages of the selected module only.
The declared module path and physical module directory must both agree.
A workspace main flag alone cannot establish identity.

A different active module declaration for the same physical root stops inspection, including declarations selected with `-modfile`.

A source root without module identity is an error.
A dependency from another module supplies target data only.
The loader checks module paths before output to exclude absolute paths and local replacement names.

The identity is the tuple `(path, variant, forTest)`.
The package name is a separate field.
The loader uses object identity for graph visits.

It does not parse or print package IDs.
Different objects with the same public identity cause an error.

| Variant | Condition |
| --- | --- |
| `production` | Empty `ForTest` after exclusion of test executables. |
| `internal` | Nonempty `ForTest` equals `PkgPath`. |
| `external` | The path is `ForTest + "_test"`. The files are test files in the directory of the package under test. |
| `recompiled` | Other packages with nonempty `ForTest`. |

The loader first identifies test executables in test mode.
Go gives each such package the name `main`, an empty `ForTest` and the path of a companion package plus `.test`.

The companion has the same directory.
The executable has one entry in `GoFiles`.
The Go driver gives this cache file a name without the `.go` extension.

The loader excludes this combination.

A suffix alone cannot exclude a real command.
Each variant keeps all its files, including files that also occur in production.

## Source and import evidence

Each entry in `GoFiles` gives one source file per variant.
This includes generated Go source in the module.

The report excludes compiler inputs that occur only in `CompiledGoFiles`.
These inputs can contain imports that the compiler adds for cgo.

The loader matches syntax to source by physical token filename.
It does not pair array indexes.
For each ordinary import it uses `TypesInfo.PkgNameOf(spec).Imported().Path()` as in `fileOf`.

The import map gives the target package for the unquoted literal.
The target path must agree with the typed path.
Each alias, blank import and dot import has its own occurrence.

For a source file that needs preprocessing, the loader reads the original imports with `go/parser` and `ImportsOnly`.
It uses the same package import map for path resolution.
The pseudo-import `C` has kind `cgo` and no module.

Only an original file with a pseudo-import of `C` can use this fallback.
The loader never substitutes generated positions for original positions.
A missing source, unreadable import, missing ordinary syntax or unresolved real import stops inspection.

The anchor is the opening quote or backtick of the path literal.
`FileSet.PositionFor(spec.Path.Pos(), false)` ignores line directives.

Lines and byte columns start at one.
The checker keeps its own position rules.

The loader resolves symbolic links before the `filepath.Rel` check.
It accepts only local relative paths below the physical root.
It uses slash separators in the report.

A source file on a different volume or outside the module stops inspection before import data enter the report.
The ordinary checker also rejects source links that resolve outside the module.
A failed path lookup or invalid in-module position is an error.

The target module path comes from the original `Module.Path`.
A replacement keeps that identity.

`replacement` is `none`, `local` for a replacement without a version, or `module` for a versioned replacement.
No replacement directory goes to the report.

| Kind | Module path | Replacement |
| --- | --- | --- |
| `main` | Selected module | `none` |
| `dependency` | Other module, including a workspace peer | As above |
| `standard` | null | `none` |
| `cgo` | null | `none` |
| `unknown` | null | null |

Missing module evidence without a standard package match gives `unknown`.
A module error stops inspection.

## Report version 1

JSON uses the following field order and types.
A question mark permits null.

All fields are mandatory.
Lists use empty arrays for zero items.
An unknown list is null.

The import path identifies the target package path.
Version 1 does not identify a target variant for a dependency path query.

The version string is independent of the model version.
A change to fields or meanings requires a new version.

```text
Report  = {version: "1", scope: Scope, gaps: [string], packages: [Package]}
Scope   = {module: string, goVersion: string?, goos: string?, goarch: string?,
           tags: [string]?, cgo: bool?, tests: bool}
Package = {path: string, name: string, variant: string, forTest: string?, files: [File]}
File    = {path: string?, imports: [Import]}
Import  = {path: string, kind: string, module: string?, replacement: string?,
           line: integer?, column: integer?}
```

Production has a null `forTest`.
Other variants give the path of the package under test.

An import inherits its file path from its parent.
The JSON encoder uses compact Go `encoding/json` output with default escaping and one final line feed.

Text uses the following line templates.
Each field in angle brackets uses the same compact JSON value as the JSON report.

Each line ends with one line feed.
Indentation uses two spaces per level.

```text
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=<tests>
gaps <gaps>
package <path> <name> <variant> <forTest>
  file <path>
    import <path> <kind> <module> <replacement> <line>:<column>
```

The first two lines always occur.
Each package, file and import adds one line under its parent.
Both formats use the same ascending order.

Strings use UTF-8 byte order.
Numbers use numeric order.
Null comes first.

- Gap names occur once in name order.
- Packages use identity tuple order.
- Files use path order, then the compact JSON of their sorted imports.
- Imports use path, line, column, kind, module and replacement in that order.

## Data flow and protection

```mermaid
flowchart LR
    User[Developer or CI]
    subgraph Process[Starchart process]
        CLI[Command]
        Code[Package inspection]
        Facts[(Inventory in memory)]
        CLI -->|Context, directory, tests| Code
        Code -->|Sorted facts and gaps| Facts
        Facts -->|Inventory| CLI
        Code -->|Error category| CLI
    end
    subgraph Build[Go toolchain boundary]
        Go[Go driver and build tools]
        Cache[(Go caches)]
        Go -->|Build data| Cache
        Cache -->|Packages| Go
    end
    subgraph Input[Workspace boundary]
        Files[(Module and workspace files)]
    end
    Proxy[Dependency services]
    User -->|Arguments| CLI
    User -->|Build environment| Code
    Files -->|Module declaration and source| Code
    Files -->|Build inputs| Go
    Code -->|Package queries and environment| Go
    Go -->|Package metadata and compilation inputs| Code
    Go -->|Dependency requests| Proxy
    Proxy -->|Dependencies| Go
    CLI -->|Report on stdout| User
    CLI -->|Help or diagnostic on stderr| User
```

The protected data include source text, credentials, local paths and the integrity of the inventory.
The command writes no project files.

Go can run build tools, update caches and contact dependency services.
The command gives no isolation from those actions.

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| Caller arguments can disclose data in errors. | Fixed diagnostics exclude arguments and raw errors. | Invalid options and load errors with marker text leave no marker on either stream. |
| Workspace names can corrupt the report. | JSON escaping protects both formats. Invalid UTF-8 stops inspection. | Names with quotes and control characters preserve record boundaries. |
| Workspace links and line directives can give false sites. | Physical paths and unadjusted positions protect site identity. | Outside source links stop the report. A line directive leaves the byte column unchanged. |
| Build settings can mix incompatible files. | One typed load supplies the inventory. | Opposite targets give separate file sets. Repeated loads give identical bytes for fixed inputs. |
| Build tools can read secrets or send private data. | Untrusted builds need an isolated job without credentials and with restricted network access. | An offline job with local dependencies needs no reservation token. |
| Build tools can exhaust memory or time. | The job limits resources. The loader uses the interrupt context. | Cancellation stops output. |
| An output error can leave incomplete data. | Consumers check status before use. | Failed and short writes give status 1. |

Reports disclose package names, module paths and relative file names by design.
The caller controls access to reports.

Changes to files during a load can invalidate results.
A stable checkout and a trusted Go installation are necessary.
