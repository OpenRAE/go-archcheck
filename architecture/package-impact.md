# Package impact between two revisions

This design traces changed packages to their owners, importers and candidate tests.
It applies the package rules in [decision 0017](../docs/decisions/0017-change-impact.md).

[Inspection](inspection.md) defines the inventory, the package identities, the common streams and the help text.
[Declaration impact](declaration-impact.md) defines the evidence for exported declarations.
The [model](model.yaml) gives the component boundaries.

## Command interface

| Command | Result |
| --- | --- |
| `starchart inspect -snapshot REVISION [-model path]` | The inventory of the current checkout with a revision label and package owners |
| `starchart inspect -impact -base FILE -package PATH [-json]` | The importers and tests of one proposed package |
| `starchart inspect -impact -base FILE -symbol SELECTOR [-json]` | The uses of one proposed declaration, and the importers and tests of its package |
| `starchart inspect -impact -base FILE -head FILE -revisions BASE:HEAD -changes FILE [-json]` | The importers and tests of the packages, and the uses of the declarations, that changed between two revisions |

`-snapshot` loads one Go build.
It always includes test variants and accepts no `-tests` flag.

It always writes JSON, because only `-impact` reads the result. The `-json` flag changes nothing.

`-impact` reads reports only. It loads no build and reads no model.

A revision is a complete Git commit ID with 40 or 64 lowercase hexadecimal digits.
`model.ValidRevision` checks this form.

The package path obeys the [selector path rules](inspection.md#command-interface).

It names a package with production files or tests. The path of an external test package is not a package under test.

These conditions are usage errors with status 2 before file access:

- An incorrect revision, package path or [selector](semantic-evidence.md#query-selection), or an empty file name.
- Two equal revisions in `-revisions`. Equal labels cannot show that the snapshots are swapped.
- `-snapshot` or `-impact` with another query or with `-tests`. With `-impact`, `-symbol` is a selection and not a query.
- `-impact` without `-base`, or without exactly one of `-package`, `-symbol` and `-head`.
- Only one or two of `-head`, `-revisions` and `-changes`.
- `-package`, `-head`, `-revisions` or `-changes` without `-impact`.

A complete report gives status 0, also when it contains unknown items.

## Components and interfaces

| Component | Responsibility |
| --- | --- |
| `command` | Reads the flags, the model and the bytes of the reports and the file list. Writes the reports and diagnostics. |
| `code` | Captures and validates snapshots, finds affected packages and declarations, and searches for importers and uses. |

- `code.InspectSnapshot(ctx, dir, revision, m)` gives the JSON text of one snapshot or an error category. The model can be nil.
- `code.ProposeImpact(ctx, base, pkg)` accepts the base bytes and one package path.
- `code.ProposeDeclarationImpact(ctx, base, selector)` accepts the base bytes and one parsed selector.
- `code.CompareImpact(ctx, input)` accepts the bytes of the two snapshots and the file list, and the two expected revisions.

The three impact functions receive bytes, so the code package opens no file for them.
The dependencies between components and layers stay the same.

## Snapshot

### Capture

`InspectSnapshot` makes one typed load with test variants and adds the [build settings](inspection.md#build-settings).
The same load gives the inventory and the [declarations with their uses](declaration-impact.md#uses).

Without `-model`, the snapshot has no owners.
With this flag, the command reads the model with the [model input rules](inspection.md#model-input) of `-suggest`.

The module path in the model must equal the module path of the build.
The owner of a package comes from the ownership function of the checker.
An internal or external test belongs to the package in `forTest`.

A package without a component has no assignment and does not stop the capture.

The label comes from the caller.
The command does not run Git and cannot compare the label with the checkout.

### Snapshot version 2

`Scope` and `Package` follow [inventory version 1](inspection.md#report-version-1).
`Site` follows the [declaration query](semantic-evidence.md#query-reports).
All fields are mandatory.

| List | Order |
| --- | --- |
| Assignments | Package |
| Declarations | Package, receiver and name. A null receiver comes first. |
| Interface uses | Name, number of parameters and number of results |
| Uses | File and use name |
| Sites of a use group | Line and column |

```text
Snapshot     = {query: "snapshot", version: "2", revision: string, scope: Scope,
                gaps: [string], model: bool, assignments: [Assignment], packages: [Package],
                declarations: [Declaration], interfaceUses: [InterfaceUse]}
Assignment   = {package: string, component: string}
Declaration  = {package: string, kind: string, receiver: string?, name: string,
                signature: string?, typeParameters: [string], parameters: [string],
                results: [string], site: Site?, uses: [UseGroup]}
InterfaceUse = {name: string, parameters: integer, results: integer, uses: [UseGroup]}
UseGroup     = {file: string, use: string, sites: [[line, column]]}
```

Version 1 had no `declarations` and no `interfaceUses`.
The reader accepts only version 2, because a version 1 snapshot cannot show a changed declaration.
The caller must write both snapshots with the same Starchart version.

A use group has all sites with the same use name in one file.
A use thus adds only its line and column to the snapshot.

A snapshot has a limit of 32 MiB, which is the constant `code.SnapshotLimit`.
A larger snapshot stops the capture, because `-impact` cannot read it.

These sizes are from Go 1.27.5 on Linux.
Version 1 had a limit of 8 MiB.

| Module | Version 1 content | Version 2 | Uses |
| --- | --- | --- | --- |
| Starchart | 0.13 MB | 0.27 MB | 2,684 |
| `golang.org/x/tools` v0.53.0 | 0.85 MB | 2.00 MB | 14,908 |
| `google.golang.org/grpc` v1.85.0 | 1.92 MB | 5.28 MB | 55,811 |

Version 2 is at most 2.8 times larger than version 1 for these modules, and the limit is four times larger.

### Read and validation

The command reads each input with the [base report rules](component-comparison.md#read) for names and links.
Each snapshot has a limit of 32 MiB, and the changed file list has a limit of 8 MiB.

Validation uses the byte comparison of the [component base report](component-comparison.md#validation).

1. Decode the JSON into the snapshot type.
2. Check the query name, the version and the revision form.
3. Check that the known scope values are valid and that `tests` is true.
4. Check that each package identity obeys the variant rules and occurs once.
5. Check that each file has a valid relative path and that each import has a site.
6. Check that the module and the replacement of each import agree with its kind.
7. Check that each `main` import has a target in the snapshot. No other import can name a package of the snapshot.
8. Check that each assignment names a package in the snapshot. Without a model, the list must be empty.
9. Check that each declaration has a `production` package in the snapshot, a known kind and exported names.
10. Check that only a method has a receiver, and that this receiver is a `type` declaration of the same package.
11. Check that only a `type` has a null signature and no type lists.
12. Check that each site has a `production` file of its package. A null site needs a file of the package that imports `C`.
13. Check that each site of a use has a file of the snapshot and a valid position. Check that the declaration kind permits the use name.
14. Check that each interface use group has a use, and a `method` with its name and its two counts.
15. Check that declarations, groups and uses are in order without duplicates.
16. Calculate the order and the gaps again with the function that completes an inventory. A null list becomes an empty list.
17. Encode the result. It must equal the input, byte for byte.

A comparison needs two complete snapshots without null scope fields and without gaps.
The revision of each snapshot must equal the related part of `-revisions`.
The two scopes must have equal values.

A proposal permits unknown settings and keeps their gaps.

## Changed files

The caller writes the list between the same two commits with this command.

```sh
git diff --name-only -z --no-renames BASE HEAD
```

[`-z`](https://git-scm.com/docs/git-diff#Documentation/git-diff.txt--z) ends each name with a NUL byte and does not change the name.
`--no-renames` gives both paths of a move.
If the module is in a subdirectory, run the command there and add `--relative`.

An empty file means that no file changed.
Any other list must end with a NUL byte.
Each name must be a relative path that satisfies [`fs.ValidPath`](https://pkg.go.dev/io/fs#ValidPath) and differs from `.`.

A repeated name has no effect.

Git permits names that are not UTF-8, but the inventory does not.
Such a name gives an `outside-inventory` item. The report shows U+FFFD for each incorrect byte sequence.

The command compares the names with the files in the snapshots and never opens them.

## Affected packages

Each side uses only its own inventory and owners.
A package row uses the path of the package that has the owner.
A test file thus belongs to the package under test.

| Reason | Condition | Side |
| --- | --- | --- |
| `changed-file` | A listed file belongs to the package | Each side that contains the file |
| `removed` | Only the base has the package | Base |
| `added` | Only the head has the package | Head |
| `reassigned` | Both snapshots have a model, and the owners differ | Both, each with its own owner |
| `changed-declaration` | The report has a [changed declaration](declaration-impact.md#comparison-of-two-revisions) of the package on this side | Each side that has the declaration |
| `proposed` | `-package` selects the package, or `-symbol` selects its declaration | Base |

A move gives the old package on the base side and the new package on the head side.
A package can have more than one reason.

For `changed-file` alone, the search starts at the package variants that contain a listed file.
A change to a test file thus does not affect production importers.
For all other reasons, the search starts at all variants of the package.

## Importers and candidate tests

### Import graph

Inventory version 1 gives the path of each import target but not its variant.
The Go command makes the variant unambiguous.

When it builds the tests of a package, it replaces each recompiled package in all its importers.

Thus, an import in a package with `forTest` F selects the target with `forTest` F if the snapshot has that target.
Otherwise it selects the production target.
An import never selects an `external` variant.

Only `main` imports give edges.
Imports within one snapshot connect only packages of that snapshot, so each path stays within one revision.

### Search

The search reverses the edges and starts at all affected variants together.
It uses `searchInspectionPaths`, the breadth-first search of the [import path query](inspection.md#shortest-path).
One search for each side reaches every importer, so the time increases linearly with the number of edges.

Each result has one shortest path to the nearest affected variant.
The steps go from the importer to the affected package, with the import site of each step.
Sorted start variants and sorted edges select one path between equal paths.

A report has a maximum of 250,000 steps on each side.
A larger report stops with an error, because a long import chain repeats its steps for each importer.

To find all importers of one package, use a proposal for that package.

| List | Variants | Evidence |
| --- | --- | --- |
| `consumers` | `production`, without the affected variants | `possible` |
| `tests` | `internal` and `external` | `known` for an affected variant, `possible` for a path |

A `recompiled` variant occurs only in the steps, because it is a copy for one test.
`forTest` gives the package for `go test`.

## Unknown data

`unknown` gives one row for each item without evidence.

| Kind | Side | Reason | Condition |
| --- | --- | --- | --- |
| `file` | null | `outside-inventory` | Neither snapshot has the listed file |
| `file` | The side with the file | `not-in-changes` | Only one snapshot has the file, and the list does not contain it |
| `file` | null | `not-in-changes` | Both snapshots have the file with different imports or import sites, and the list does not contain it |
| `file` | The sides with the file | `no-supported-change` | A listed production file is in a snapshot, and no declaration in the report has a site in that file. The file does not import `C`. |
| `file` | The side of the snapshot | `no-typed-syntax` | The file imports `C`, so the report finds no uses in it. A `-package` report never gives this item. |
| `owner` | The side of the package | `no-component` | The model gives no component for a package in the report |

For `no-supported-change`, a null side means that both snapshots have the file.
A proposal has no changed files, so it never gives this item.

A list with rename detection or with missing names thus leaves a visible `not-in-changes` item.
A new nested module can also cause this item.

A snapshot has no content hash.
The report cannot find an omitted file if its imports and import sites stay the same.

Test support packages can have no component by design. They also give a `no-component` item.

The `gaps` list also gives the limits of the complete report.

| Gap | Meaning |
| --- | --- |
| `dynamic-use` | The report does not find uses through function values, dependencies, reflection, plugins or processes. |
| `external-consumer` | The report does not find importers in other modules. |
| `other-build` | The report does not find files or imports of other build settings. |
| `unsupported-change` | The report does not show the [unsupported cases](declaration-impact.md#unsupported-cases). |
| `head` | A proposal has no head evidence. |
| `base-model`, `head-model` | The snapshot has no owners. |

The first four gaps always occur.

If the head build fails, its capture gives no snapshot and the comparison stops with status 1.
A proposal can still use the base snapshot.

The report can prioritize review and tests.
It does not start tests and cannot permit a smaller test run.

## Impact version 2

All fields are mandatory.
Empty lists are `[]`.
`Step` follows [path version 2](inspection.md#path-report-version-2).

Version 1 had no `declarations`.

```text
Report      = {query: "impact", version: "2", proposal: string?, scope: Scope, gaps: [string],
               base: Side, head: Side?, unknown: [Unknown]}
Side        = {revision: string, model: bool, affected: [Affected], declarations: [Declaration],
               consumers: [Importer], tests: [Importer]}
Affected    = {package: string, owner: string?, evidence: "known", reasons: [string], files: [string]}
Declaration = {package: string, kind: string, receiver: string?, name: string,
               evidence: "known", reasons: [string], signature: string?, site: Site?, uses: [Use]}
Use         = {path: string, variant: string, forTest: string?, owner: string?,
               evidence: string, use: string, file: string, line: integer, column: integer}
Importer    = {path: string, variant: string, forTest: string?, owner: string?,
               evidence: string, reason: string, steps: [Step]}
Unknown     = {side: string?, kind: string, name: string, reason: string}
```

`proposal` gives the package of `-package` or of the `-symbol` declaration. It is null for a comparison.
`declarations` is empty for `-package`.

`head` is null for a proposal.
One `scope` applies to both sides.

The reason of an importer is `affected-package`, `direct-import` or `indirect-import`.
`steps` is empty only for `affected-package`.
`files` gives only listed files that belong to the package on that side.

Affected packages are in path order, and importers are in identity order.
Declarations keep the snapshot order.

Uses are in order of package identity, file, line and column.
Files, reasons and gaps are in name order.
Unknown items are in order of kind, name, side and reason.

```text
query "impact" version="2"
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=true
gaps <gaps>
proposal <proposal>
base <revision> model=<model>
affected <package> owner=<owner> evidence=<evidence> reasons=<reasons>
  file <path>
declaration <package> <kind> <receiver> <name> evidence=<evidence> reasons=<reasons> signature=<signature> site=<site>
  use <path> <variant> <forTest> owner=<owner> evidence=<evidence> use=<use> at <file>:<line>:<column>
consumer <path> <variant> <forTest> owner=<owner> evidence=<evidence> reason=<reason>
  step <path> <variant> <forTest> <kind> at <file>:<line>:<column>
test <path> <variant> <forTest> owner=<owner> evidence=<evidence> reason=<reason>
  step <path> <variant> <forTest> <kind> at <file>:<line>:<column>
head <revision> model=<model>
unknown <side> <kind> <name> <reason>
```

The rows of each side follow its `base` or `head` line.
A proposal has no `head` line.

## Failures

The first failure stops the command with status 1 and no report.
Each message has the prefix `starchart inspect: ` and one line feed.

A capture uses the inspection errors and the [model errors](inspection.md#model-input) of `-suggest`.
A snapshot above the size limit gives `snapshot exceeds 32 MiB`.

The impact checks have the order below.
`<side>` is `base` or `head`, and the base check comes first.

| Condition | Message |
| --- | --- |
| Unsafe name, absent file, link, special file or read error | `cannot read <side> report` or `cannot read changed file list` |
| Snapshot above 32 MiB, or list above 8 MiB | `<side> report exceeds 32 MiB` or `changed file list exceeds 8 MiB` |
| Text that does not decode, or a failed validation step | `<side> report is malformed; write it again with starchart inspect -snapshot REVISION` |
| Other query name or version | `<side> report is incompatible: not snapshot report version 2` |
| Null scope field in a comparison | `<side> report is incomplete: unknown <field>` |
| Other gap in a comparison | `<side> report is incomplete: evidence gap` |
| Label that differs from `-revisions` | `<side> report has a different revision` |
| Different scope value | `head report is incompatible: different <item>` |
| Incorrect list format | `changed file list is malformed; write it with git diff --name-only -z --no-renames` |
| Proposed package absent from the snapshot | `package not in base report` |
| Selected declaration absent from the snapshot or not supported | `exported function, method or type not in base report` |
| Selector with two different matches | `ambiguous declaration` |
| More than 250,000 uses on one side | `impact report exceeds 250000 declaration uses` |
| More than 250,000 steps on one side | `impact report exceeds 250000 path steps` |

`<field>` and `<item>` follow the order in [component comparison](component-comparison.md#failures).
No message contains a file name, an argument or report data.
Cancellation gives `inspection canceled` at each stage.

## Data flow and protection

```mermaid
flowchart LR
    Caller[Developer or CI]
    Git[Git]
    subgraph Checkouts[Checkout boundary]
        Source[(Module files)]
        Model[(Model file)]
    end
    subgraph Workspace[Report boundary]
        Base[(Base snapshot)]
        Head[(Head snapshot)]
        List[(Changed file list)]
    end
    subgraph Process[Starchart process]
        Capture[Capture]
        Reader[Bounded reader]
        Validate[Snapshot and list validation]
        Select[Selection of affected packages]
        Search[Reverse import search]
    end
    Go[Go toolchain]
    Caller -->|Revision label| Capture
    Source -->|Source| Capture
    Model -->|YAML| Capture
    Go -->|Build evidence| Capture
    Capture -->|Snapshot on stdout| Caller
    Caller -->|Base snapshot| Base
    Caller -->|Head snapshot| Head
    Git -->|Changed names| List
    Caller -->|File names and expected revisions| Reader
    Base -->|Bytes up to the limit| Reader
    Head -->|Bytes up to the limit| Reader
    List -->|Bytes up to the limit| Reader
    Reader -->|Bytes and revisions| Validate
    Validate -->|Valid snapshots and names| Select
    Select -->|Affected variants for each side| Search
    Search -->|Impact report| Caller
    Validate -->|Error category| Caller
```

The protected assets are the integrity of the impact report, the files outside the workspace and the private names in reports.
The reports and the list cross a trust boundary, because other jobs or revisions write them.

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| An input name selects a private or special file | Safe relative names, no links, regular files only, `os.Root` | Parent paths, absolute paths, links and pipes give the read error |
| Report or list data selects a file | The code package receives bytes and opens no name from them | A listed name without a file gives the same result |
| A large input exhausts memory or time | Read limits, one linear search and a step limit for each side | One byte over the read limit and a long import chain stop the command |
| A changed or partial snapshot hides importers | Repeated order and gaps, byte comparison and target checks | Removed targets, unknown kinds, other order and short data stop the command |
| A stale or swapped snapshot gives a false result | Labels compared with `-revisions` | A different label and swapped files stop the command |
| Different builds hide a change | Complete evidence and equal scope | Each null field and each different item stops the command |
| A partial or renamed file list hides a change | NUL at the end, and a check of files on one side | A short list fails, and a list with only the new name of a move gives `not-in-changes` |
| A failed head gives a smaller test list | A comparison needs both snapshots | A head that does not compile gives no snapshot and no comparison |
| A path mixes revisions | A separate graph and search for each side | An importer only in the base never occurs in the head |
| Names add terminal lines or leak through errors | JSON fields and fixed messages | Control characters stay escaped, and marker text never reaches standard error |

The build of a snapshot has the risks and controls of [inspection](inspection.md#data-flow-and-protection).

A valid snapshot can still state false facts, because it has no signature.
The caller must take both snapshots and the list from trusted jobs and use clean checkouts of the two commits.
The caller must also use the same workspace and dependency selection for both snapshots.

The input files must stay unchanged while the command reads them.
Reports disclose package names, file names and ownership, so the caller must protect them.
