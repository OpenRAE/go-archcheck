# Check an existing Go module

Use `starchart` to compare the Go packages in your module with its architecture model.

## Install

Install Go 1.27 or a later compatible version.

Add the Go binary directory to `PATH` if necessary. Use the directory that `go env GOBIN` prints.
If it prints an empty line, use the `bin` directory under the first path that `go env GOPATH` prints.

### Install from a source checkout

Select a [Starchart checkout](https://github.com/autarchy-ai/starchart) that contains `cmd/starchart`.
Open a shell at the root of that checkout.
Install the command with Go workspace mode disabled.

```sh
GOWORK=off go install ./cmd/starchart
```

### Install a release

Use a [release](https://github.com/autarchy-ai/starchart/releases) that contains `cmd/starchart`.
Replace `VERSION` with its tag.

```sh
go install github.com/autarchy-ai/starchart/cmd/starchart@VERSION
```

Releases v1.0.0 and v1.1.0 use the old command name `archcheck`.
To migrate, install Starchart and change the command name and output prefix in your scripts.
Keep your existing model, flags and design records.

## Inspect the current build

Change to the directory that contains the target module's `go.mod`.
Run inspection to discover packages, source files and direct imports.

Inspection needs no design records or GitHub token.
Only the [component report](#measure-component-dependencies) needs an architecture model.
[Ownership candidates](#select-package-owners) and [snapshots](#trace-a-package-change) can use one.

```sh
starchart inspect
starchart inspect -tests -json
```

Go selects files with the current workspace, target, build flags and cgo settings.

Both commands reject source overlays in the effective `GOFLAGS`, including settings saved with `go env -w` and defaults of the Go installation.
Inspection also rejects conflicting active module declarations for the same physical root.
Inspection and ordinary checks reject source links that resolve outside the module.

To select a target explicitly, set its environment variables before the command.

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 starchart inspect -json
```

The default report excludes test files.
With `-tests`, production packages, internal tests, external tests and recompiled dependencies retain separate identities.
A source file can occur in more than one variant.

A directory with only test files has no production entry.

Each import gives its target module and physical source location when available.
Local and versioned replacements retain the original module path.
Reports exclude replacement directories and absolute source paths.

Inventory JSON uses version `"1"`, independently of the architecture model version.
Unknown values are `null`.
The `gaps` list names the missing evidence.

The loader cannot establish the effective Go version or build tags.
Unknown settings do not prove that two builds agree.
See the [inspection reference](model.md#inspection) for fields and ordering.

Status `0` means the report is complete, including an empty selection or explicit gaps.
Status `1` means an operational error.
Status `2` means invalid arguments or help.

Check the status before you use a report.
A write error can leave partial output.

Use a stable checkout and a trusted Go installation.
Go can run build tools, update caches and contact dependency services.
For untrusted builds, use an isolated job without credentials and with restricted network access.

### Select package owners

From the module root, get the [ownership candidates](model.md#ownership-candidates).

```sh
starchart inspect -suggest
```

For an existing model, give its path explicitly.
Include test variants to see imports from test files.

```sh
starchart inspect -suggest -model architecture/model.yaml -tests -json
```

1. Check the exit status before you use the report.
2. Keep the existing assignments.
3. Examine each ownership gap and unresolved package.
   A root package cannot belong to a layer.
4. Select the groups that agree with the intended architecture.
   For a new layer, use the candidate directory.
   For an existing layer, keep its directory.
5. Use the exact package paths for each new component.
   Use the [tutorial](tutorial.md#create-the-module) for IDs, descriptions, system context and containers.
6. Check each import at its source site.
   Decide which layer uses, external entries with reasons, component dependencies and module permissions are necessary.
   Check test exceptions separately.
7. Follow the [design record procedure](#reserve-a-design-number) for a structural change.
8. [Run the ordinary check](#run-the-check).
   It can find additional files on other targets.

Inspection writes no model and gives no permissions.

### Trace a declaration

Replace `example.com/app` with the import path of the package that declares the name.
Select a package function or a declared method.

```sh
starchart inspect -symbol example.com/app.Start
starchart inspect -tests -json -symbol example.com/app.Server.Serve
```

Read each reference's `use` and `from` fields.
Use the [query reference](model.md#declaration-and-type-queries) to interpret calls, values, unknown targets and gaps.
It also defines selector errors and report disclosure.

### Check a type against an interface

Select both names in the same production build.
For example, check a type in your module against a standard-library interface.

```sh
starchart inspect -type example.com/app.Buffer -interface io.Writer
starchart inspect -json -type example.com/app.Buffer -interface io.Writer
```

Read `value` and `pointer` separately.
Use the [comparison contract](model.md#declaration-and-type-queries) to interpret false and unknown results.

### Follow an import path

Use `-path` with two exact package selectors.
Put all flags before the selectors.

```sh
starchart inspect -path example.com/m example.com/m/helper
starchart inspect -json -path example.com/m example.com/m/helper
starchart inspect -tests -path example.com/m_test:external:example.com/m example.com/m/helper:recompiled:example.com/m
```

A package path alone selects production, including with `-tests`.
For a test variant, use `-tests` and `PATH:VARIANT:FORTEST`.
Use `internal`, `external` or `recompiled` for `VARIANT`.

Use the package path under test for `FORTEST`.
No selector selects more than one variant.

The source must be in the module inventory.
The target can also be a direct import from any inventory entry, except `C`.
This includes dependencies, workspace peers, replacements and standard packages.

An import with unknown ownership can be a target but cannot supply another step.
The search stops at all packages outside the inventory.

The result gives one shortest directed path for the active build.
Each step gives the target identity and the import's physical source site.
The site has a module-relative file name, line and byte column.

Lines and columns start at one.
Text and JSON give the same steps in source-to-target order.

For equal paths, the first identity sequence in sorted order wins.
For repeated imports, the first file, line and byte column wins.

Separate test copies cannot exchange edges.
A shared component gives packages no extra connection.

Path JSON uses version `"2"` and retains the full inventory scope and gaps.
Unknown build settings stay unknown even when a path exists.

Present endpoints without a connection give status `0`, `found=false` and empty steps.
The same eligible endpoint gives status `0`, `found=true` and empty steps.

A missing or ineligible endpoint gives status `1` and a fixed diagnostic.
A Go import cycle is a build error and gives no report.

Invalid flags, selector syntax or operand counts give status `2`.
Selectors accept exact paths, without patterns or traversal elements.
See the [path report reference](model.md#import-path-reports) for the complete fields and diagnostics.

### Measure component dependencies

Use `-components` before you move code or change a component boundary.
The report shows which components depend on a component and which components it uses.

First, [set up the model](#set-up-the-model) in `architecture/model.yaml`.
Give each package a component.
The ordinary check also requires a component for each test support package, but this report excludes those packages.

```sh
starchart inspect -components
starchart inspect -components -component store
starchart inspect -components -component store -json
```

The query counts distinct neighbors in the active production build.
Three files that import the same component add one neighbor.

For example, this part of a report shows that `api` depends on `store` through one package pair.

```text
component "api" incoming=0 outgoing=1 incomingFrom=[] outgoingTo=["store"]
component "store" incoming=1 outgoing=0 incomingFrom=["api"] outgoingTo=[]
edge "api" "store"
  import "example.com/m/internal/api" "example.com/m/internal/store"
    site "internal/api/api.go":7:4
```

Read the `import` and `site` lines to find the code that causes a dependency.
Use `-component` to show one component and its edges in both directions.
The filter does not change the counts.

The report excludes test files, test support packages, the standard library and external modules.
It also includes dependencies that the model does not permit.
Run the [ordinary check](#run-the-check) to find those dependencies.

A high count is not an error. The report sets no limit.

If the command reports `package has no component`, run `starchart` to show the package path.
See the [component report reference](model.md#component-reports) for the fields and diagnostics.

### Compare component dependencies

Use a base report to see which component dependencies a change adds or removes.
Use the same Starchart version, Go toolchain and build settings in both checkouts.
Also use the same workspace and dependency selection, because the command cannot check them.

1. In the base checkout, write the report.

   ```sh
   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 starchart inspect -components -json > base.json
   ```

2. Copy `base.json` below the module root of the current checkout. Do not change its format.
3. In the current checkout, compare the build with the report.

   ```sh
   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 starchart inspect -components -base base.json
   ```

Read the `import` lines to find changed code and the `package` lines to find changed owners.
A `package reassigned` line without an `import` line shows only an ownership change.
The report then gives `trend=null` for each affected component.

For each new edge, `returnPath found=true` shows that the edge closes a cycle.
The `return` lines give the path back and its import sites.
A component cycle does not prove a Go import cycle.

A new cycle gives status `0`, because the report sets no limit.

To explain one current dependency without a base report, use `-edge`.

```sh
starchart inspect -components -edge api:store
```

Take the base report from a trusted job. The command cannot prove that its facts are true.

If the command reports `unknown goos`, `unknown goarch` or `unknown cgo`, set `GOOS`, `GOARCH` or `CGO_ENABLED` explicitly.
See the [comparison reference](model.md#component-comparison) for the other messages.

If the command reports `unknown goVersion`, use a released Go toolchain.
A development toolchain has no release version.

### Try a change before an edit

Use a trial to see if a removed import or a different owner removes a component cycle.
The trial changes no file.

1. Set `GOOS`, `GOARCH` and `CGO_ENABLED` for the build.

   ```sh
   export GOOS=linux GOARCH=amd64 CGO_ENABLED=0
   ```

2. Show the import sites of one dependency on the cycle.

   ```sh
   starchart inspect -components -edge api:store
   ```

3. Try one of these changes.
   - To hide one package import, give the package with the import first.

     ```sh
     starchart inspect -components -edge api:store -omit example.com/m/client:example.com/m/store
     ```

   - To change owners or permissions, copy `architecture/model.yaml` to a new file below the module root. Edit the copy, then try it.

     ```sh
     starchart inspect -components -edge api:store -model proposed.yaml
     ```

4. Read the `after` line.
   - `found=true` shows that a cycle remains. The `forward` and `return` lines give the imports that keep it.
   - `found=false` applies only to the two components of `-edge`. Read the `edge added` lines to find new cycles.
5. Read the `permission`, `restriction` and `finding` lines.
   - `permission added` or `restriction removed` shows a wider policy. It can remove a finding while the import stays.
   - `permission removed` or `restriction added` shows a narrower policy.
   - A `rules.except_components` entry names a component that the rule does not restrict. Compare these entries when a rule has a new ID.
   - A finding with new text, such as a changed rule description, is one removed finding and one added finding.
6. After you edit the real files, run the [ordinary check](#run-the-check) and the tests.

The `sites` value is the number of import sites to inspect. It does not estimate the cost of the change.

The `unevaluated` line lists the checks that a trial does not make.
For example, an omitted import can leave code that does not compile.

If the command reports `package import not found` or `component dependency not found`, the current build does not have your selection.
Run `starchart inspect -components` to see the current imports.

See the [trial reference](model.md#component-trial) for the fields and the other messages.

### Trace a package change

Use `-impact` to find the owners, importers and candidate tests of changed packages.
It also shows the uses of changed exported functions, methods and types.

The command reads snapshots. It does not run Git, load a build or start tests.

Use the same Starchart version, Go toolchain, build settings, workspace and dependency selection for all snapshots.
Write each snapshot in a clean checkout, because the command cannot compare the commit ID with the files.

#### Before a change

1. Write a snapshot of the current commit.

   ```sh
   GOOS=linux GOARCH=amd64 CGO_ENABLED=0 starchart inspect -snapshot "$(git rev-parse HEAD)" -model architecture/model.yaml > base.json
   ```

   Without `-model`, the snapshot has no package owners.

2. Select the package that you plan to change.

   ```sh
   starchart inspect -impact -base base.json -package example.com/m/internal/store
   ```

The `consumer` lines give packages that import the selected package directly or through other packages.
The `test` lines give test packages with such a path.
The `step` lines give one shortest path with its import sites.

For example, this part of a report shows that `api` imports `store`, and that a test imports `api`.

```text
affected "example.com/m/internal/store" owner="store" evidence="known" reasons=["proposed"]
consumer "example.com/m/internal/api" "production" null owner="api" evidence="possible" reason="direct-import"
  step "example.com/m/internal/store" "production" null "main" at "internal/api/api.go":3:10
test "example.com/m/internal/api_test" "external" "example.com/m/internal/api" owner="api" evidence="possible" reason="indirect-import"
  step "example.com/m/internal/api" "production" null "main" at "internal/api/api_test.go":3:10
  step "example.com/m/internal/store" "production" null "main" at "internal/api/api.go":3:10
```

3. To plan a change to one exported function, method or type, select its declaration.

   ```sh
   starchart inspect -impact -base base.json -symbol example.com/m/internal/store.Store.Save
   ```

The `use` lines give the source sites.
For example, this part of a report shows a test that calls the method, and an interface call with an unresolved target.

```text
declaration "example.com/m/internal/store" "method" "Store" "Save" evidence="known" reasons=["proposed"] signature="func(key string) error" site={"file":"internal/store/store.go","line":9,"column":14}
  use "example.com/m/internal/api" "internal" "example.com/m/internal/api" owner="api" evidence="known" use="call" at "internal/api/api_test.go":5:43
  use "example.com/m/internal/api" "production" null owner="api" evidence="unknown" use="dynamic-call" at "internal/api/api.go":9:11
```

Examine each `unknown` use, because the interface call can have no relation to your method.
A `consumer` or `test` line without a `use` line shows only an import path.

#### Compare two commits

1. Select the commits. For a pull request, use the merge base as `BASE`.

   ```sh
   HEAD_ID=$(git rev-parse HEAD)
   BASE_ID=$(git merge-base origin/main "$HEAD_ID")
   ```

2. In a clean checkout of each commit, write a snapshot with the ID of that commit.
3. Copy the files as `base.json` and `head.json` below the current directory. Do not change their format.
4. Write the changed file names. If the module is in a subdirectory, run the command there and add `--relative`.

   ```sh
   git diff --name-only -z --no-renames "$BASE_ID" "$HEAD_ID" > changes
   ```

5. Compare the snapshots.

   ```sh
   starchart inspect -impact -base base.json -head head.json -revisions "$BASE_ID:$HEAD_ID" -changes changes
   ```

The report shows removed packages on the base side and added packages on the head side.
A move gives both. A package with a different owner shows `reassigned` on both sides.

For example, this part of the base side shows a removed package and its importer `api`, which also changed.

```text
affected "example.com/m/internal/api" owner="api" evidence="known" reasons=["changed-file"]
  file "internal/api/api.go"
affected "example.com/m/internal/store" owner="store" evidence="known" reasons=["changed-file","removed"]
  file "internal/store/store.go"
test "example.com/m/internal/api_test" "external" "example.com/m/internal/api" owner="api" evidence="possible" reason="direct-import"
  step "example.com/m/internal/api" "production" null "main" at "internal/api/api_test.go":3:10
```

A removed method keeps its old uses on the base side.
The reason `signature` or `parameter-names` on a `declaration` line does not show that a change is compatible.

If the production files of an importer also changed, it is an affected package and not a consumer.
Each path stops at the nearest affected package, so the test shows a path to `api` only.
To show all importers of a removed package, use `-package` with the base snapshot.

Read the `unknown` lines. They give files and owners without evidence.

The reason `no-supported-change` applies, for example, to a file in which only function bodies changed.
Use `-symbol` with the base snapshot to find the uses of such a function.
Status `0` does not mean that all items are known.

Use the report to put review and tests in order.
Do not use it to omit tests, because an import path cannot show each effect of a change.
Keep all mandatory tests in CI.

If the head does not compile, its snapshot command gives status `1` and the comparison is not possible.
You can still use `-package` or `-symbol` with the base snapshot. The report then has the gap `head`.

If the command reports an unknown setting, set it as for [component reports](#compare-component-dependencies).
See the [impact reference](model.md#package-impact) for the fields and the other messages.

## Set up the model

Change to the directory that contains the target module's `go.mod`.
If the module has no model, create `architecture/model.yaml` there.
Use the [tutorial model](tutorial.md#create-the-module) as a starting point.

Set `module` to the module path in `go.mod`.
Give each package a layer directory that contains it.
If the module has a package at its root, move that package into a subdirectory before the code check.

Use [the model reference](model.md#contents) to describe permitted dependencies and the rules for your module.

## Run the check

Run the checker from the target module root.

```sh
starchart
```

This check needs no GitHub token. Go can need access to the module's dependencies when it loads packages.
If the checker reports a finding, use its location and fix message to identify the change to make.

To check only the model and design records, use this command.

```sh
starchart -code=false
```

See the [command reference](model.md#command) for other paths, base revision inputs, and exit statuses.

## Forbid paths and methods

Model version 2 can forbid an indirect import path or the use of one method.

### Change the model to version 2

1. Set `version: 2` in the model. The other version 1 fields stay valid.
2. Add `forbid_reachable` or `forbid_methods` to a rule. See the [prohibitions](model.md#prohibitions) for the fields.
3. Add a [design record](#number-a-design-record) that gives the reasons for the change.
4. Run `starchart`.

With `-base-model` and `-base-designs`, the change of `version` alone needs a new design record.
Each later change of a prohibition, scope or exception also needs one.

An older Starchart release rejects a version 2 model. Update the command in CI before you change the model.

### Check each target

The path and method rules examine only the build that the Go environment selects.
In CI, run the check for each operating system, architecture and set of build tags that you must protect.

```sh
GOOS=linux GOARCH=amd64 starchart
GOOS=windows GOARCH=amd64 starchart
GOFLAGS=-tags=integration starchart
```

A check that passes for one target does not prove the rules for a different target.

## Generate a local report

From the module root, write a report to a local file.
After each command, check its exit status before you use the output file.
A failed write or late cancellation can leave an incomplete file.

```sh
starchart view > architecture.html
starchart view -model architecture/model.yaml -format json > architecture.json
```

Open `architecture.html` in an offline browser.
Use Contents to select the system context, containers, layers or components.
Use Tab and Shift+Tab to select links and Enter to follow them.

Each relationship links its source and target.
A container links to each member component.
Each component links back to all its containers and its owner layer.

Use the layer's component links to return to a component.
Use Contents or the browser's Back and Forward actions to return to earlier views.

By default, the command reads and validates only the selected model.
This report needs no Go source, design records, token or network access.
The report has no scripts or external resources.

It shows declarations and import permissions. Observations are unavailable.

### Show the imports of one build

Add `-observed` to load the current Go build and compare its imports with the model.

```sh
starchart view -observed > architecture.html
starchart view -observed -format json > architecture.json
```

The usual Go settings, such as `GOOS` and `GOFLAGS`, select the build.
Go can run build tools and get dependencies.
For code that you do not trust, use an isolated environment without credentials.

1. Select a component in Contents and find its permitted dependencies.
2. Follow a link to an observed import site, or read that this build has none.
3. Press Enter on the import to show its site, its target and its findings.
4. Press Enter on a finding to show its message and its fix.

An import with the label “Prohibited” has one or more findings.
“Findings without an owner” lists the findings for packages that no component owns.

To explain a dependency, give the source package and the target package after all flags.

```sh
starchart view -observed -path example.com/m/api example.com/m/store > path.html
```

The report shows each step with its import site, or “Unreachable in this build”.
Add `-tests` to include test variants.

The report gives status `0` also when it contains findings.
Use the ordinary check in CI, because it also examines other targets, symbols, path and method rules, and design records.

Protect reports that contain private architecture information.

See the [view reference](model.md#view-command) for formats and limits.

## Number a design record

Use the GitHub issue number as the design number, and add a maximum of one record for each issue.
For example, the record for issue 133 is `0133-slug.md`, with this front matter.

```yaml
---
design: 133
issue: 133
title: The title of the design
---
```

This record needs no reservation tag and no token.

## Reserve a design number

If your project does not use issue numbers as design numbers, use `starchart reserve` to get a number from GitHub.
Set `GH_TOKEN` in the command environment before you run it.
The token needs write access to the contents of the target GitHub repository.

Run the command from the target module root.
Replace `owner/name` with your GitHub repository and `12` with the issue number.

```sh
starchart reserve -repo owner/name -issue 12
```

The command prints the reserved number as four digits. Use it in the [design record file name](model.md#design-records).
If the command reports an unknown outcome, leave that number unused.

## Check reservation tags

Use `-reservations` to check the number of each design record.
The number must be the issue number, or it must have a reservation tag for the issue.
Before you enable this check, make sure that each existing design record meets this rule.

If a tag reserves the number for a different issue, the checker reports a finding.

Fetch the tags from the remote that holds the reservations. This example uses `origin`.
Use your Git credentials if the remote requires them.

This command updates local `design/*` tags to match the remote tags.
It removes local `design/*` tags that are absent from that remote.

```sh
git fetch --prune origin '+refs/tags/design/*:refs/tags/design/*'
```

When the fetch succeeds, write the local reservation tags to a file.

```sh
git for-each-ref --format='%(refname)%09%(objecttype)%09%(contents:subject)' refs/tags/design/ > reservations.txt
```

Run the checker with that file. This command needs no GitHub token.

```sh
starchart -reservations reservations.txt
```

## System interface checks

Each module keeps its own model and check result.
Use [the system command](check-system.md) to compare reports from separate units.
A system permission cannot suppress a local finding.

`starchart inspect -report` [makes the report](check-system.md#make-a-go-import-report) of a Go module.
