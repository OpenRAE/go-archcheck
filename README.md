# Starchart

Starchart checks whether a Go module follows its architecture.
For example, you can let a service use a database adapter and keep the database driver out of the service.

Define the layers, package owners and permitted dependencies in [one YAML model](architecture/model.yaml).
When an import breaks a rule, Starchart reports the source location, the rule and a suggested fix.
A version 2 model can also forbid [indirect import paths and method uses](docs/check-module.md#forbid-paths-and-methods).

Use `starchart view` to explore linked context, container, layer and component views offline.

Add `-observed` to show the imports and findings of the current Go build in the same report.

The command can also write the same data as JSON.
See [Generate a local report](docs/check-module.md#generate-a-local-report).

In CI, you can also require a design record when a change alters the model structure.

## Try it

From the root of this checkout, run Starchart on its own code with Go 1.27 or later.

```sh
GOWORK=off go run ./cmd/starchart
```

A successful check prints `starchart: no findings`.

- [Try a small example and see a violation](docs/tutorial.md)
- [Install Starchart and check your module](docs/check-module.md)
- [Look up the model, flags and exit codes](docs/model.md)
- [Check permissions between repositories](docs/check-system.md), with import reports from [Python packages](docs/check-system.md#create-a-python-report)
- [Look up system models, reports and results](docs/system.md)
- [Read the design decisions](docs/decisions/README.md)

## Inspect a Go build

Run inspection from a Go module root before you create an architecture model.

```sh
starchart inspect
starchart inspect -tests -json
starchart inspect -suggest
starchart inspect -path example.com/m example.com/m/helper
```

Inspection shows the files and direct imports of one active Go build.
The optional test variants stay separate.

Use `-path FROM TO` to show one shortest directed import path with a source site for each step.
The search stops at packages outside the module inventory.

Use [ownership candidates](docs/check-module.md#select-package-owners) to start a model or find packages without owners.

After you create a model, count the direct neighbors of each component.

```sh
starchart inspect -components
```

See [Measure component dependencies](docs/check-module.md#measure-component-dependencies).

To show the changes since a base report, use `starchart inspect -components -base base.json`.
See [Compare component dependencies](docs/check-module.md#compare-component-dependencies).

To try an import removal or an ownership change before an edit, use `-omit` or `-model` with `-components`.
See [Try a change before an edit](docs/check-module.md#try-a-change-before-an-edit).

To find the packages, tests and declaration uses that a change can affect, write a snapshot of each revision and use `starchart inspect -impact`.
See [Trace a package change](docs/check-module.md#trace-a-package-change).

The path report, the component report, the snapshot and the impact report use JSON version `"2"`.
All other inspection JSON uses version `"1"`.
All reports include explicit gaps for unknown data.

To supply import evidence to a system check, [make a Go import report](docs/check-system.md#make-a-go-import-report).

Use [declaration and type queries](docs/check-module.md#trace-a-declaration) to find uses or check an interface.

See [Inspect the current build](docs/check-module.md#inspect-the-current-build) for scope, exit statuses and safe operation.

## Origins and license

Starchart continues the work of [OpenRÆ](https://github.com/OpenRAE) on `go-archcheck`.
The [original implementation](https://github.com/autarchy-ai/starchart/commit/b84383c9c7b67ae1b2f130954814e0bfed389124) combined the layer checks from [OpenRÆ](https://github.com/OpenRAE/sdl) with the package loader and component checks from [environment packs](https://github.com/OpenRAE/env-packs).

Starchart remains available under the [MIT license](LICENSE).
Copyright © 2026 Brad Edwards and OpenRÆ Contributors.

[Contribute](CONTRIBUTING.md) · [Report a security issue](SECURITY.md) · [Code of conduct](CODE_OF_CONDUCT.md)
