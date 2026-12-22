# Architecture model, version 1

The model describes one Go module. The default model is `architecture/model.yaml`.

The [JSON schema](../schema/model.schema.json) defines the format. The checker also applies the semantic rules on this page.
For steps to create a model, see the [task guide](check-module.md#set-up-the-model).

## Contents

| Element | Content |
| --- | --- |
| `version` | The model format version. The value is `1`. |
| `module` | The Go module path. |
| `system`, `people`, `external_systems` | The C4 context. Each element has an `id`, a `name`, and a `description`. |
| `relationships` | Connections between elements and containers. Each has `from`, `to`, `description`, and optional `technology` fields. |
| `containers` | Deployable or runtime units. Each has an `id`, a `name`, a `technology`, and a `description`. |
| `layers` | Package groups. Each has an `id`, a `directory`, a `description`, a `uses` list, and an `external` list. Each external entry has a `path` and a `reason`. The optional `isolated` field prohibits dependencies between components in the same layer. |
| `components` | Package owners. Each has an `id`, a `description`, a list of `containers`, and a list of `packages`. The optional `depends_on` and `modules` lists permit dependencies on other components and external modules. |
| `test_modules` | External modules that test files can import. |
| `test_support` | Optional list of test support package patterns. Examples include shared fakes and conformance suites. |
| `rules` | Rules for imports and symbols. Each rule has an `id`, a `description`, a `scope`, and a `fix` message. The `scope` selects `layers` and has a `test_files` flag. Each rule has `forbid_imports`, `forbid_symbols`, or both. The optional `except_components` list excludes components from the rule. |

## Matching

- A package pattern or import pattern matches its base path. A pattern that ends in `/...` also matches each path below the base path.
- An external pattern stops at a module boundary. Each nested module or `/vN` version needs its own external entry.
- A path match ends at a path segment boundary. The path `k8s.io/apiserver` is outside `k8s.io/api/...`.
- A forbidden symbol matches an exact name. The code check reads uses of builtin functions and package-level functions and variables from other packages. It names a function of the `unsafe` package by its qualified name, for example `unsafe.Sizeof`.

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
- A forbidden symbol must name a builtin function or use `importpath.Name` with an exported `Name`.

## Code checks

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

## Design records

Design records are Markdown files. The default directory is `architecture/designs`.

A record file name has the form `NNNN-slug.md`. `NNNN` has four digits.
The slug has lowercase letters and digits in groups separated by hyphens.

A record starts with YAML front matter between two `---` lines.
The `design` integer must match the number in the file name. Each record has a different design number.

The `issue` integer must be positive. The `title` must contain text.

With `-base-model` and `-base-designs`, the checker reports a structural change with no new design record file name.
The structural comparison ignores formatting, names, descriptions, technologies, reasons, and fix messages.
See [Reserve a design number](check-module.md#reserve-a-design-number) for the steps to get a number for a record.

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
The checker reports a finding for a record with a missing annotated tag or a different issue number.

A malformed line or duplicate tag reference is an error. An empty file enables the check with zero reservations.
See [Check reservation tags](check-module.md#check-reservation-tags) for the steps to write and use the file.

## Command

```sh
starchart [-model path] [-designs dir] [-base-model path -base-designs path] [-reservations path] [-code=false]
starchart view [-model path] [-format html|json]
starchart reserve -repo owner/name -issue N [-designs dir]
```

All forms use the module root as the working directory.
An interrupt cancels Go package loading. A canceled check exits with status `1`
and does not print `starchart: no findings`.

Paths for `-model` and `-designs` are relative to that root. Other path flags accept relative or absolute paths.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-model` | `architecture/model.yaml` | Current model file. |
| `-designs` | `architecture/designs` | Current design record directory. This flag applies to check and reserve. |
| `-base-model` | Empty | Model file from the base revision. Requires `-base-designs`. |
| `-base-designs` | Empty | File with the base revision's record names, one for each line, as `git ls-tree --name-only` prints them. Requires `-base-model`. |
| `-reservations` | Empty | Local file of reservation tags. |
| `-code` | `true` | When `false`, checks the model and design records and skips Go package loading and code checks. |
| `-repo` | Required for `reserve` | GitHub repository in `owner/name` form. |
| `-issue` | Required for `reserve` | Positive issue number for the reservation. |

| Exit status | Check | Reserve |
| --- | --- | --- |
| `0` | No findings. The checker prints `starchart: no findings` to standard output. | The command prints the reserved number to standard output. |
| `1` | Findings or an error on standard error. | An error. The command writes diagnostics to standard error. |
| `2` | Usage error or a request for help. | Usage error or a request for help. |

## View command

`starchart view` writes one validated model as HTML on standard output.
Use `-format json` for the equivalent JSON report.
The default model path is `architecture/model.yaml` and the default format is `html`.

The model path must be a relative file path with no `..` segment and must differ from `.`.
The command rejects positional arguments, unknown flags and flags for check or reserve.
The last value of a flag applies.

Format names are case-sensitive.

Use `starchart view -help` for help on standard error.

Status `0` means that the command wrote a complete report.
Status `1` means a model finding, file error, cancellation, rendering error or output error.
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
Test policy and custom rules are validated but excluded from the report.

Observed imports, findings and resolved package lists are unavailable.

The JSON report has `report_version: 1`, the model's `model_version`, and `scope: "declared"`.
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
The same model and program produce the same bytes, with a final newline for JSON.

The command creates no files and starts no browser.
The caller selects output file permissions and must protect private paths and descriptions.
Treat strings from JSON as untrusted data.

A symbolic link can reach outside the working directory.
Trust the selected file location.

Large models and buffered output can exhaust host memory.
Host resource limits apply.
