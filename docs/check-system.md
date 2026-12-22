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

This command supplies no report producer.

CI must supply the expected revisions and dependency bindings independently of the reports.
Use full Git object IDs from the checked source revisions.

For each dependency, include the exact selection, replacement and provider revision in its binding.
Keep the input files stable while the command runs.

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
| `incomplete-coverage`, `insufficient-detail` | Supply complete evidence with exact import targets. |
| `unresolved-provider` | Correct the native root, selection or provider revision. |
| `duplicate-input`, `unknown-unit` | Correct duplicate inputs or unit references. |
| `invalid-model`, `invalid-report`, `unsupported-version` | Correct the input against its version 1 schema. |
| `input-error` | Use a readable regular file below the working directory. |
| `resource-limit` | Reduce the input size or split the comparison. |

Service declarations show intent only.
They do not prove observed service traffic or give import permission.

Reports do not authenticate producers or prove dynamic imports or API compatibility.
CI must protect producers, policy, bindings and checkout contents.
