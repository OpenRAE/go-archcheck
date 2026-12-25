# Check system interface permissions

Use this procedure to compare local import reports from separate repositories.
Each module must also pass its own architecture check.

A system permission cannot change a local result.

## Prepare the inputs

1. Put the system model and reports below the working directory.
2. Define each Go module or Python import package as one unit.
3. List the exact public imports in each provider interface.
4. Add an import permission for each consumer that needs that interface.
5. Put service declarations in `services`.

The [system reference](system.md) specifies the input and result formats.
The [example files](../cmd/starchart/testdata/system) contain version 1 fixtures.

For a Python package, [create the report with the Python producer](#create-a-python-report).
For a Go module, supply a report in the version 1 format.

CI must supply the expected revisions and dependency bindings independently of the reports.
Use full Git object IDs from the checked source revisions.

For each dependency, include the exact selection, replacement and provider revision in its binding.
Keep the input files stable while the command runs.

## Create a Python report

The Python producer is one script, [`starchart_python.py`](../producers/starchart_python.py).
It uses [Grimp](https://grimp.readthedocs.io/en/stable/usage.html) to read the imports of one package.
It never runs the package.

You need [uv](https://docs.astral.sh/uv/) and a Python version that supports the syntax of the source.

1. Copy the script from the Starchart release that you use.
2. Check out the consumer and each Python provider at the revisions that you want to compare.
3. Run the script one time for each Python unit:

```sh
uv run --no-config --no-build --script starchart_python.py \
  --package shop --unit shop --revision "$SHOP_REVISION" --source shop/src \
  --provider "stock=$STOCK_REVISION" --source stock/src > shop.json
```

The option `--no-config` prevents the use of uv configuration files from a checkout.

Give `--source` for each directory that contains a package.
Give `--provider` for each Python unit that the package imports.
Without it, Grimp gives only a collapsed name, and the comparison reports `insufficient-detail`.

Get the revisions from CI, not from a report.
For each imported provider, add this binding to the comparison:

```json
{"consumer":"shop","provider":"stock","resolution":{"kind":"python","package":"stock","detail":"exact","revision":"STOCK_REVISION"}}
```

The script writes each coverage gap to stderr.
An incomplete report has status 0, and the comparison then rejects it.

| Gap | Corrective action |
| --- | --- |
| `unscanned-file` | Remove the file from the package, or give it a name and location that Grimp can read. |
| `unsupported-import` | Use an ASCII module name, and keep relative imports in the top package. |

Extension modules, directories without `__init__.py` and two files with one module name also cause `unscanned-file`.

### Limits of the Python evidence

The report shows import statements only.
Complete coverage does not include these uses:

- Dynamic imports, for example `importlib.import_module` or `__import__`.
- Access to a submodule through an attribute of an imported package.
- Requests to a service. An import of an HTTP library is not evidence of a request.

Declare each service link in the system model.
The comparison shows the link separately and keeps its runtime use unknown.

## Run the comparison

From the directory that contains the example files, run:

```sh
starchart system -model system.yaml \
  -report shop=consumer.json -report stock=provider.json \
  -expect shop=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
  -expect stock=bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb \
  -bind '{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}'
```

Add `-format json` for a machine-readable result.
Use `starchart system -help` to see the flags and exit codes.

CI must accept only a complete result with status 0.

The command reads explicit local files only.
It does not load packages, run adapters, download contracts or read credentials.

Paths in reports and service references are data.

## Correct a failure

| Rule | Corrective action |
| --- | --- |
| `private-import` | Import an exact public name from the provider. |
| `missing-permission` | Add the specified permission after the architecture review. |
| `missing-report` | Supply a report for the named unit, including a unit with only services. |
| `missing-expectation` | Supply the independent expected revision. |
| `revision-mismatch` | Generate the report at the expected revision. |
| `missing-binding`, `invalid-binding` | Supply the exact selection and provider revision from CI. |
| `incomplete-coverage` | Correct the coverage gaps that the producer gives, then create the report again. |
| `insufficient-detail` | Supply a report with exact import targets. For Python, add `--provider` and import an exact submodule. |
| `unresolved-provider` | Correct the native root, selection or provider revision. |
| `duplicate-input`, `unknown-unit` | Correct duplicate inputs or unit references. |
| `invalid-model`, `invalid-report`, `unsupported-version` | Correct the input against its version 1 schema. |
| `input-error` | Use a readable regular file below the working directory. |
| `resource-limit` | Reduce the input size or split the comparison. |

Service declarations show intent only.
They do not prove observed service traffic or give import permission.

Reports do not authenticate producers or prove dynamic imports or API compatibility.
CI must protect producers, policy, bindings and checkout contents.
