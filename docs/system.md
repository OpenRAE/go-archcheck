# System comparison reference

`starchart system` compares local version 1 import reports with a separate system model.
The [component and detailed design](../architecture/system-boundaries.md) specifies the evidence rules and data flow.

For operating instructions, see [Check system interface permissions](check-system.md).

## Command

```text
starchart system -model FILE [-format text|json]
  [-report UNIT=FILE]... [-expect UNIT=REV]... [-bind JSON]...
```

| Flag | Value |
| --- | --- |
| `-model` | Required system model file. |
| `-format` | `text` by default, or `json`. |
| `-report` | One `UNIT=FILE` per unit. |
| `-expect` | One independent `UNIT=REV` per unit. |
| `-bind` | One JSON selection per ordered consumer and provider pair. |
| `-h`, `-help` | Help on stderr with status 2. |

Repeated singleton flags and positional arguments are usage errors.
Missing reports and expectations are data errors.

Duplicate units, files, expectations and bindings cause gaps.
Conflicting or unused bindings also cause gaps.

All explicit files must be regular files below the working directory.
Paths use forward slashes and segments that match `[A-Za-z0-9_.-]+`.

Empty segments, `.` and `..`, symbolic links, absolute paths and drive paths are invalid.
The checker never opens a report site, replacement ID or service reference.

## Model

The [system schema](../schema/system.schema.json) is the authority for document structure.
The model is one YAML document with string version `"1"`.

All five top-level fields are required.
Objects are closed: undeclared fields are invalid.

| Field | Contents |
| --- | --- |
| `units` | From 1 to 256 entries with `id`, `repo`, `language` and native `root`. |
| `interfaces` | Owner-local `owner` and `id`, with either nonempty exact `imports` or one opaque `service` reference. |
| `permissions` | Unique `consumer`, `provider`, `interface` triples for imports in the same language. |
| `services` | Unique triples for declared service use, including use across languages. |

IDs match `[a-z][a-z0-9_-]{0,62}`.
Repository and contract references contain slash-separated IDs.

Unit IDs, native owners, public names and service references must be unambiguous.
Consumer and provider must differ.

Cycles between units are permitted.

The deepest Go module root owns an import.
A parent module cannot expose a nested module's packages.

Go public imports exclude wildcards and the `internal` path segment.
Python names use ASCII identifiers separated by dots and exclude hard keywords.

Python roots cannot overlap at a dot boundary.
Public imports need both exact exposure and a consumer permission.

Aliases, anchors, merge keys, explicit tags, duplicate keys and extra YAML documents are invalid.
JSON input rejects duplicate names, including escaped equivalents, invalid UTF-8 and trailing values.

Control characters and unsafe names are invalid.

## Report and binding

The [report schema](../schema/import-report.schema.json) specifies all fields and alternatives.
Each report has string `version: "1"`, `producer`, `unit`, `revision`, `scope`, `coverage` and `imports`.

A producer has a name ID and a separate version string.
Revisions contain 40 or 64 lowercase hexadecimal digits and cannot be null object IDs.

Go scope records `language`, `goos`, `goarch`, distinct `tags`, `cgo` and `tests`.
Python scope records `language`, `interpreter`, `platform` and `tests`.

Each comparison uses one configuration per unit.
CI must check the configuration and run separate comparisons for other configurations.

The host configuration has no effect.

Complete coverage has an empty `gaps` list.
Incomplete coverage has one or more gap IDs and prevents success.

Every unit needs a report, including units with only service interfaces.
A complete empty report is valid evidence of no imports in that scope.

Each import has native `source`, `target`, physical `site` and `resolution`.
Sites have a relative `path`, and integer `line` and byte `column` from 1 through 2147483647.

| Resolution kind | Fields |
| --- | --- |
| `go` | Original `module`, selected `version`, optional `replacement`, optional `revision`. |
| `standard` | No other fields. Valid Go standard-library target only. |
| `python` | Import `package`, `detail` (`exact` or `collapsed`), optional `revision`. |
| `unknown` | No other fields. Always a coverage gap. |

Go selections use a module version or `local`.
A replacement has either `local: ID` or `module` and `version`.

A local ID must equal the resolved provider unit ID.
CI maps that ID to the actual build input without host paths.
A different unit ID or an unknown ID gives an `unresolved-provider` gap.

The original module determines the import namespace.

A local replacement for an external module cannot establish provider evidence.
A collapsed Python target gives `insufficient-detail` when it names a different unit or a parent of a unit root.
Other collapsed targets need no submodule for an interface rule, so they give no gap.

A binding has `consumer`, `provider` and the exact `resolution` object, including its provider revision.
Only Go and exact Python resolutions qualify.

Same-unit imports use the report revision.
A supplied revision must agree.

Cross-unit imports need a matching CI binding and valid provider evidence at the independently expected revision.
Invalid unit evidence blocks dependent decisions.

An invalid binding blocks only its ordered consumer and provider pair.
An unknown provider in a binding cannot block other pairs.

Independent checks continue.
External imports remain subject to local checks.

## Go import reports

`starchart inspect -report UNIT -revision REV [-bind JSON]...` makes the report of one Go build.
The [inspection reference](model.md#import-reports) gives the flags and messages.

The report uses the module that Go selected for each import.
A nested module is thus a separate provider.

| Selected module | Resolution |
| --- | --- |
| Standard library | `standard` |
| Report module or workspace module | `go` with version `local` |
| Versioned module | `go` with the selected version |
| Versioned replacement | `go` with the original module, its version and the replacement module and version |
| Local replacement | `go` with the original module, its version and the provider ID of the binding |

A binding adds its revision only if its module, version and replacement equal the build selection.
Without an equal binding, a local replacement gives `unknown`. Other selections have no revision.

A local replacement also gives `unknown` in these cases:

- The `go.mod` file of the directory declares a different module path.
- The build uses the `vendor` directory, so Go gives no module directory.

The report has complete coverage in all these cases.
The comparison gives an `unresolved-provider` gap for each `unknown` import.
It gives the same gap for an import from a declared unit without a revision.

The source of an external test package is the package under test.
The report omits the pseudo-import `C`.

The producer version is `devel` for a build without a module version.
The command writes only a report that the comparison accepts.

## Python producer

`starchart_python.py` writes one Python import report to stdout.
The [producer design](../architecture/python-producer.md) specifies its evidence rules.
For instructions, see [Create a Python report](check-system.md#create-a-python-report).

```text
starchart_python.py --package PACKAGE --unit UNIT --revision REV
  [--source DIR]... [--provider PACKAGE=REV]...
```

| Flag | Value |
| --- | --- |
| `--package` | Required root import package of the unit. |
| `--unit` | Required unit ID in the system model. |
| `--revision` | Required full commit ID of the checkout of the unit. |
| `--source` | Directory that contains an import package. The default is the current directory. |
| `--provider` | Root import package of a provider and the full commit ID of its checkout. |
| `-h`, `--help` | Help on stdout with status 0. |

Package roots must not overlap.
Each parent of a dotted root must be a namespace package.
A package cannot contain symbolic links.

| Status | Meaning |
| --- | --- |
| 0 | Report written, with complete or incomplete coverage. |
| 1 | Lookup, source or write failure. No complete report. |
| 2 | Usage error. |

The detail is `exact` only when Grimp finds the full target in a package from `--package` or `--provider`.
The coverage gaps are `unscanned-file` and `unsupported-import`.

## Results and limits

Text has four sections: `Observed imports`, `Declared services`, `Findings` and `Coverage gaps`.
Empty sections show `none`.

Import lines include both unit IDs and revisions, site, target and decision.
Diagnostics include a rule, location, message and repair.

Import gaps include the consumer, provider when known, and physical site.
The location format is `CONSUMER -> PROVIDER PATH:LINE:COLUMN`.
An unknown provider omits ` -> PROVIDER`.

JSON has string `version: "1"` and five arrays, including empty arrays.
Each array removes only identical entries and uses compact deterministic JSON byte order, except for a final overflow gap.

| Array | Entry fields |
| --- | --- |
| `reports` | `unit`, `revision`, `producer`, `scope`, `coverage`. |
| `imports` | `consumer`, `provider`, both `consumerRevision` and `providerRevision`, `source`, `target`, `site`, `resolution`, optional `interface`, `decision`. |
| `services` | `consumer`, `provider`, `interface`, `service`. |
| `findings` | Full `observation`, `rule`, `message`, `fix`. |
| `gaps` | `rule`, optional `unit`, `provider` and `site`, plus `message` and `fix`. |

Only verified cross-unit imports appear in `imports`.
Their decision is `allow` or `deny`.

Only private imports omit `interface`.
Service declarations come from valid policy, separately from import evidence.

| Limit | Maximum |
| --- | --- |
| Model | 1 MiB |
| Report | 8 MiB |
| Binding | 4 KiB |
| Aggregate input | 32 MiB |
| Container depth | 16 |
| Units | 256 |
| Imports across all reports | 100000 |
| String | 512 bytes |
| Result entries | 1000, including the final overflow gap |

All bytes read count toward the aggregate limit, including a single extra byte to detect excess data.
This includes bytes read before a size or read error.
An exhausted aggregate budget prevents further reads.

Exactly 1000 distinct results are valid.
A 1001st distinct result gives 999 retained entries and a final overflow gap.

Binding limits give `resource-limit`, as do model and report byte limits.

| Status | Meaning |
| --- | --- |
| 0 | Complete evidence with no denials or gaps. |
| 1 | Denial, gap, invalid data or operational failure. |
| 2 | Help or usage error. |

Results use stdout, including JSON results for data errors.
Operational errors use the `starchart:` prefix on stderr.

Cancellation and short or failed writes force status 1.
A broken stream can contain a partial result.
