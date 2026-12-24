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

`starchart system` does not make reports.
For a Go module, use the [Go import report](#make-a-go-import-report).
For a Python package, supply a report from a different producer.

CI must supply the expected revisions and dependency bindings independently of the reports.
Use full Git object IDs from the checked source revisions.

For each dependency, include the exact selection, replacement and provider revision in its binding.
Keep the input files stable while the command runs.

## Make a Go import report

Do these steps for each Go unit in its own checkout.

1. Go to the module root.
2. Set `GOOS`, `GOARCH` and `CGO_ENABLED` for the configuration to check.
3. Write one binding for each declared unit that the module imports.
4. Run the command with the unit ID, the checkout revision and the bindings.
5. Put the output file below the working directory of the comparison.

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 starchart inspect \
  -report shop -revision aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa \
  -bind '{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}' \
  > consumer.json
```

Use the same binding values for `starchart system`.
Add `-tests` to include the test files.

If a `replace` directive selects a local directory, add the provider ID to the binding.
Make sure that the directory is the checkout of that provider at the bound revision.

```json
{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","replacement":{"local":"stock"},"revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}
```

The command can run Go build tools.
Read [safe operation](check-module.md#inspect-the-current-build) before you use it on an untrusted module.

An import without an equal binding stays in the report without a revision.
The comparison then gives `unresolved-provider` at the import site.

The report contains module paths, relative file names and unit IDs. It contains no checkout directory.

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
`starchart system` does not load packages, run adapters, download contracts or read credentials.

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
| `incomplete-coverage`, `insufficient-detail` | Supply complete evidence with exact import targets. |
| `unresolved-provider` | Give the exact provider selection and revision in the report. For a Go report, add the binding to `starchart inspect`. |
| `duplicate-input`, `unknown-unit` | Correct duplicate inputs or unit references. |
| `invalid-model`, `invalid-report`, `unsupported-version` | Correct the input against its version 1 schema. |
| `input-error` | Use a readable regular file below the working directory. |
| `resource-limit` | Reduce the input size or split the comparison. |

Service declarations show intent only.
They do not prove observed service traffic or give import permission.

Reports do not authenticate producers or prove dynamic imports or API compatibility.
CI must protect producers, policy, bindings and checkout contents.
