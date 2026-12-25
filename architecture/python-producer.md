# Python import producer

This design specifies the Python producer of [decision 0016](../docs/decisions/0016-system-boundaries.md).
The producer writes one version 1 [import report](system-boundaries.md#import-report) for one Python import package.

## Components

`producers/starchart_python.py` is the `python-producer` container in the [model](model.yaml).
[Grimp](https://grimp.readthedocs.io/en/stable/usage.html) finds the modules and resolves the imports.
The Python standard library supplies the syntax tree, the relative name rules and the command parser.

The Go checker never starts the producer.
The Go module gets no Python dependency.
The two parts share only the JSON report.

The file states its Python version and Grimp dependency as [inline script metadata](https://packaging.python.org/en/latest/specifications/inline-script-metadata/).
Thus `uv run` installs Grimp in a separate environment without a build of this repository.
The documented command uses `--no-config`, so uv does not read configuration files from a checkout.

The design uses Grimp 3.21.
It supports Python 3.11 through 3.15, has wheels for CPython and has the BSD 2-Clause license.
Grimp has no other Python dependencies.

## Data flow

```mermaid
flowchart LR
    CI[CI operator]
    subgraph Checkouts["Untrusted checkout boundary"]
        C[(Consumer source)]
        P[(Provider source)]
    end
    subgraph Producer["Producer process boundary"]
        Locate([Locate packages and files]) -->|package names| Graph([Build Grimp graph])
        Graph -->|edges and lines| Map([Map targets and sites])
    end
    CI -->|unit, revisions, package names and source directories| Locate
    C -->|source bytes| Locate
    P -->|source bytes| Locate
    C -->|source bytes| Graph
    P -->|source bytes| Graph
    C -->|source bytes| Map
    Map -->|JSON report on stdout| R[(Report file)]
    Map -->|gaps and errors on stderr| CI
    R -->|untrusted bytes| Check([starchart system])
```

## Command

```text
starchart_python.py --package PACKAGE --unit UNIT --revision REV
  [--source DIR]... [--provider PACKAGE=REV]...
```

| Flag | Value |
| --- | --- |
| `--package` | Root import package of the unit. |
| `--unit` | Unit ID in the system model. |
| `--revision` | Full commit ID of the consumer checkout. |
| `--source` | Directory that contains an import package. The default is the current directory. |
| `--provider` | Root import package of a provider and the full commit ID of its checkout. |
| `-h`, `--help` | Help on stdout with status 0. |

The caller supplies each identity and revision.
The producer reads no Git data and does not verify a revision.

Help states the default source, the exit codes and the limit for dynamic imports.

| Exit | Condition | Streams |
| --- | --- | --- |
| 0 | Report written, with complete or incomplete coverage | Report on stdout, gaps on stderr |
| 1 | Lookup, source or write failure | Error on stderr |
| 2 | Usage error | Usage and error on stderr |

The command writes nothing to stdout before the report is complete.
Each error starts with `starchart_python:` and names the package or file that needs a correction.

An incomplete report has status 0 because `starchart system` rejects it with `incomplete-coverage`.

## Package lookup

The script first removes its own directory from the Python search path.
Thus a file beside the script cannot replace a library module.

The producer looks for each package as a directory with `__init__.py` below the source directories.
Exactly one source directory must contain it.

It then adds the source directories to the end of the Python search path for Grimp.
If the search path gives another copy of the package, the producer gives an error.

A root with dots must be in namespace packages only.
The producer rejects a root below a regular package, because the lookup by Grimp can run that parent package.
Package roots must not overlap.

A symbolic link in a package gives an error, because Grimp follows links out of the checkout.

## Report fields

| Field | Source |
| --- | --- |
| `producer` | The name `starchart-python` and the release version of Starchart. |
| `unit`, `revision` | The command flags. |
| `scope` | The interpreter version and platform of the producer process. `tests` is true. |
| `coverage` | The file comparison in [Coverage](#coverage). |
| `source` | The Grimp importer. |
| `target` | The Grimp target after it resolves relative imports. |
| `site` | The Grimp line, with the file and column of the import statement. |
| `resolution` | `kind: python`, the package root, the detail and the provider revision. |

Release Please updates the version in the producer file.

The scope includes each module of the import package, also test modules.
Tests outside the import package belong to no unit.
The report includes imports below conditions, in functions and below `TYPE_CHECKING`.

The path of a site is relative to the source directory, for example `shop/client.py`.

Grimp gives no column and omits some imports without an error.

The producer reads each import statement with the standard `ast` module.
It compares the names in the statement with the Grimp targets at the same line.
The site has the line and column of the statement.

The Python version that runs the producer must support the syntax of the source.

The package root is the unit package or the provider package that contains the target.
For other targets, it is the target itself.
Only provider targets have a revision in the resolution.

## Target detail

Grimp gives module names inside the packages that the caller supplies.
It collapses each other package to one name.
If a submodule is absent, Grimp gives its nearest known parent.

| Condition | Detail |
| --- | --- |
| Grimp collapsed the target | `collapsed` |
| Grimp gave no target for the statement | `collapsed`, with the name from the statement |
| The statement names a submodule that Grimp did not find | `collapsed` |
| The statement imports a submodule with a name that version 1 does not permit | `collapsed` |
| The statement imports a name that matches a file that Grimp did not scan | `collapsed` |
| The statement imports `*` from a package with submodules | `collapsed` |
| Otherwise | `exact` |

For example, Grimp gives no target for `import team` when `team` is the namespace of a unit.
The report then has the collapsed target `team`.

Without `--provider`, an import of another unit is collapsed.
The system check then gives `insufficient-detail`.

The [resolution rules](system-boundaries.md#resolution-alternatives) specify when a collapsed target needs a submodule.

## Coverage

Grimp ignores some importable files without an error.
Examples are extension modules and directories without `__init__.py` in a regular package.
The version 1 name rules also exclude some file names.

The producer ignores only the cache files of Python in `__pycache__`.

Two files can also have the same module name, for example `x.py` and `x/__init__.py`.

The producer compares the importable files of the unit package with the graph.
Each file without its own valid module in the graph gives the `unscanned-file` gap.

A directory that the producer cannot read gives an error.
An import statement gives the `unsupported-import` gap in two cases:

- Its module name is not a valid version 1 Python name, for example `café`.
- It is a relative import that goes above the top package.

The command also writes each gap and its relative path to stderr.
The checker applies the size limits of the report format.

The report cannot show these uses:

- Calls to `importlib.import_module` or `__import__`, and changes to the search path.
- An attribute of an imported package that gives access to a submodule.
- Requests to a service. An import of an HTTP library is not evidence of a request.

Complete coverage applies only to import statements in the scope.
The system model declares a service link, and the check shows it separately from imports.

## Protection and verification

| Boundary and asset | Threat | Control | Verification |
| --- | --- | --- | --- |
| Checkout to producer, CI process | Source code runs during analysis | No import of a regular package, no script directory in the search path, and source directories last | Put statements with side effects in the packages, and library names in the checkout and beside the script |
| Checkout to producer, host files | A link gives access to other files | Rejection of symbolic links before the graph | Link a file and a directory |
| Checkout to report, evidence integrity | A private import has the name of a public parent | Exact detail only for a complete match | Import an absent submodule and an extension module |
| Checkout to report, coverage | Grimp ignores a file or an import statement | File and statement comparison, and an error for an unreadable directory | Add each type of ignored file and statement, and deny access to a directory |
| Environment to producer, evidence integrity | An installed copy replaces the checkout | Source directory comparison | Request a package outside the source directories |
| Checkout to log, terminal and host paths | Grimp diagnostics contain raw file names and absolute paths | No Grimp log or exception text, and ASCII escapes in diagnostics | Use a file name with a control character and a file with a syntax error |
| Checkout to uv, CI process | A configuration file in the checkout selects another package index | `--no-config` in the documented command | Run the documented command in a checkout with such a file |
| Package index to producer, CI process | A dependency changes | Exact Grimp version, and lock file hashes in CI | Compare the two version declarations |

A caller can supply an incorrect revision or change a checkout during analysis.
CI controls the checkouts and flags, and supplies independent expectations and bindings to the checker.

## Alternatives

- A parser without Grimp duplicates module discovery and import resolution.
- A Python package adds a build and a second release. One file needs neither.
- A Go command that starts Python breaks the process rule of the [model](model.yaml).
