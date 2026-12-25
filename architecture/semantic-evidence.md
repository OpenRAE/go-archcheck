# Semantic evidence for one Go build

[Inspection](inspection.md) defines the command help, common diagnostics, build, scope and physical sites.
This design covers the declaration and type queries of [proposal 0011](../docs/decisions/0011-semantic-evidence.md).
The command keeps the exact version 1 inventory when the caller gives no query flag.

## Query selection

The declaration and type queries accept a string after each query flag or after `=`.
Each value must be a valid selector.
The last value of each flag applies.

| Query flags | Result |
| --- | --- |
| `-symbol selector` | One declaration with a result for each matching variant. The caller can set `-tests`. |
| `-type selector -interface selector` | One comparison. The caller must omit `-symbol` and must not set `-tests` to true. |

With `-impact`, `-symbol` selects a declaration in a snapshot and starts no load.
[Declaration impact](declaration-impact.md) defines this selection.

The command also supports the separate [import path query](inspection.md#command-interface).
It rejects `-path` with `-symbol`, `-type` or `-interface` before the load.
Without `-path`, no operands are valid.

The command rejects other combinations, empty selectors and syntax errors before the load.
It writes `starchart inspect: invalid arguments` and the inspection help to standard error.
Status 2 and the common help and write rules apply.

The pure function `code.ParseSelector` takes the string and the permitted form.
It returns a comparable selector with up to two candidates or a syntax error.
It reads no files and starts no load.

1. Split at the last dot after the last slash for `path.Name`.

2. For `-symbol`, also try the preceding dot after that slash for `path.Receiver.Method`.

3. Check each candidate separately. Require `inspectionPath` for the import path and `token.IsIdentifier` for each Go name.

4. Exclude `_` as a Go name and `init` as a package member. Exclude pointer stars and type arguments.

5. Reject the input if no candidate remains.

The import path can contain dots.
A dot in the path does not introduce a Go name.
A type query always treats the entire prefix before the last dot as its path.

Go code cannot refer to `_` or to a package function `init`.
A method can have the name `init`.
An unqualified name such as `error` gives a syntax error.

Match each candidate against actual declarations in the build.
For example, `a/b.c.M` can name package member `M` in `a/b.c` or method `M` of `c` in `a/b`.
Two matches for different declarations give an ambiguity error.

## Command results

The command writes one of these lines to standard error with status 1.
Each line ends with one line feed.
No selection error gives a report.

| Condition | Exact line |
| --- | --- |
| No matching declaration | `starchart inspect: no matching declaration in the active build` |
| Different declarations match | `starchart inspect: ambiguous declaration` |
| The interface name resolves to a declaration other than an interface | `starchart inspect: interface selector names no interface` |

Resolve the type before the interface.
A non-type for `-type` gives no matching declaration.
An absent interface name also gives no matching declaration.

Missing required semantic evidence gives `ErrInspectionIncomplete`.
The common diagnostic is `starchart inspect: incomplete package inventory`.
A valid selection with no uses gives status 0, the scope and an empty reference list.

## Component and load boundary

The command keeps `code.Inspect(ctx, dir, tests)`.
It calls `code.InspectSymbol(ctx, dir, tests, selector)` or `code.InspectImplements(ctx, dir, typ, iface)` for a query.
Each function returns its report or an error category.

The code package shares `loadInspection` across inventory, declaration, type and path queries.
It keeps the graph, physical root, module identity and build scope until the report is complete.
This gives both operands and all references the same Go type identities.

Keep the fixed `./...` pattern, environment checks, load mode, root checks and graph traversal.
Inventory and path queries enable the optional `std` ownership lookup.
Declaration and type queries omit it.

The shared loader accepts optional `inspectionEvidence` for the path query.
No selector supplies a pattern, file name, build flag or environment setting.

Reuse the package, variant, source and import checks in `inspectionEntries` before the query.
Keep the association between each module source and its typed package during validation.
Use the same scope rules, including the evidence from an import of `C`.

Check selected dependency paths and test identities with the same path and variant rules.
Exclude synthetic test programs and empty placeholders.
Reject duplicate public identities for different package objects.

Before semantic work, require a valid package with `IllTyped` false, `Types`, `Fset` and `TypesInfo`.
Require non-nil `Types`, `Defs`, `Uses`, `Selections` and `Instances` maps in that information.
Apply these checks to each package that supplies evidence before `StaticCallee` or `Implements`.

The loader rejects package errors, including errors in dependencies.
A missing required use or definition entry, or a selection conflict, stops the query.

Go omits selections for qualified package names.
Some identifiers, such as a package clause name, denote no object.

Check cancellation between packages, during source traversal and before output.
Scan module uses once for all matching variants.
Keep only the selected objects and report facts in addition to the load data.

The checker retains its port union, `fileOf`, `symbolName` and exact version 1 rule matching.
Both load paths exclude synthetic test programs, including those in a cache inside the module.
The model permits only one new package in the code layer.

The existing component permission covers its module.

The queries add no model fields, rules, processes or services.
The model schema, component and deployment boundaries and decision 0011 stay the same.
The separate `-path` query uses its own variant edges as specified in [inspection](inspection.md).

## Declaration identity

Search package scopes in the full typed graph, including dependencies and the standard library.
Accept exported and unexported declarations.
Exclude builtins, fields and local objects.

| Kind | Declaration |
| --- | --- |
| `func`, `var`, `const`, `type` | Package function, variable, constant or type name, including a type alias |
| `method` | Explicit concrete method on a named base type or its pointer |
| `interface-method` | Explicit method of a named interface |

Use the package scope and `Defs` for declarations.
For a method, check the named type's own methods or the interface's explicit methods.
Check the original method's declared receiver against the selected named type.

Use `Named.NumMethods` and `Named.Method` for concrete methods.
Use `Interface.NumExplicitMethods` and `Interface.ExplicitMethod` for interface members.
The underlying interface alone cannot establish which type declares a member.

Use the base name without a pointer star or type arguments.
An alias gives no new declaring receiver.
Use `types.Unalias` on the declared receiver before removing a pointer and on the pointer element.

Then use the named type's origin as the declaring receiver.
Methods declared through an alias belong to that base type.
Reject selectors that use the alias as a receiver.

Promotion, embedding and a type definition that inherits an interface method give no new declaration.

The selector identifies one declaration across variants by path, kind, receiver and name.
Each matching variant retains its own object and references, even at identical sites.
Never combine or discard copies.

Use object identity within the load to associate a use with a declaration.
Use `Func.Origin()` and `Var.Origin()` for functions and variables.
Compare type names and constants directly.

Generic instances refer to the original declaration.
Keep each use site without printing type arguments.
Spelling and position alone never establish an object match.

## Source and call evidence

Only original `GoFiles` of the selected module supply references.
Use `inspectionSyntax` and `sourcePath` to match physical files.
Anchor each site at the identifier with `PositionFor(pos, false)`.

Use slash paths relative to the module and one-based physical lines and byte columns.
An external declaration has a null site and adds the gap `site`.
An invalid module site or a link outside the root stops the report.

An original file that imports `C` can lack typed original syntax.
The imports-only fallback adds the gap `syntax` and supplies no references.
A declaration available only through cgo compilation has a null site and adds `site`.

Never report compiler positions or substitute generated references.
An empty list with the gap `syntax` cannot prove absence in those files.
Missing ordinary syntax stops the query.

Read `Uses` for identifiers, including qualified names, dot imports and embedded type uses.
For field and method selections, check `Selection.Obj()` against the use.
The expression receiver can differ from the declaring receiver.

Classify only the identifier that denotes the called expression as a possible call.
Look through parentheses and generic instantiation with Go type information.
An ordinary index, an argument or a nested operand does not acquire the enclosing call.

| Use | Evidence in priority order |
| --- | --- |
| `call` | `typeutil.StaticCallee` returns the selected function or concrete method origin. |
| `dynamic-call` | The callee denotes the selected interface member or function variable. The runtime target stays unknown. |
| `value` | The use takes a function, concrete method or interface member as a value. This includes uncalled method expressions. |
| `reference` | All other uses of variables, constants and types, including conversions and assignments. |

Use the same rules for deferred calls and goroutines.
A nil static callee alone proves no dynamic call.
A later call through a stored value gives no call to the original function.

Use `typeutil.Callee` to identify a named variable or interface member when the static callee is nil.
Match the callee identifier itself even when an argument refers to the same object.

The nearest enclosing function or method declaration supplies `from`, including inside nested function literals.
Use its name site in the reference file to distinguish repeated `init` functions.
Package declarations and initializers outside a function declaration use `package`, including their function literals.

## Type comparison

Use production types from one load to prevent comparisons across test variants.
Keep the selected type names for the report.
Check alias parameters before `types.Unalias` and follow aliases for the comparison.

Require a valid underlying interface for the second operand.
Require each selected unaliased type to be non-nil and different from `types.Typ[types.Invalid]` before the empty interface shortcut.

A package-level type name can have unresolved parameters only through its own type parameters.
An alias with type parameters is unresolved.

For a named type after `types.Unalias`, compare its parameter count with its argument count.
An alias of a complete instantiation remains valid.

Unresolved parameters on either operand or a target interface with `IsMethodSet()` false give two null results.
Add the gap `types` and return status 0.
Do not call `Implements` for these inputs.

For type T and interface I, compute `value` with `types.Implements(T, I)`.
Compute `pointer` separately with `types.Implements(types.NewPointer(T), I)`.
A false result gives status 0.

Satisfaction proves no call or runtime target.
The query lists no other implementations.
Neither query constructs a call graph or traces outgoing calls.

## Query reports

Each query has its own version 1 contract.
The pair of `query` and `version` identifies the schema.
The inventory has no `query` field.

Use the [inventory encoding and Scope](inspection.md#report-version-1).
All fields occur in the order below.
A question mark permits null.

```text
Symbol      = {version: "1", query: "symbol", scope: Scope, gaps: [string], results: [Result]}
Result      = {declaration: Declaration, references: [Reference]}
Implements  = {version: "1", query: "implements", scope: Scope, gaps: [string],
               type: Declaration, interface: Declaration, value: bool?, pointer: bool?}
Declaration = {package: Identity, kind: string, receiver: string?, name: string, site: Site?}
Identity    = {path: string, variant: string, forTest: string?}
Site        = {file: string, line: integer, column: integer}
Reference   = {package: Identity, site: Site, use: string, from: From}
From        = {kind: string, receiver: string?, name: string?, line: integer?, column: integer?}
```

Both operands have kind `type`.
Only methods and interface members have a receiver.
The `from` kind is `func`, `method` or `package`.

For `package`, all other `from` fields are null.
A function or method always has a name, line and column.
Only production has null `forTest`.

Include unknown scope field names and the applicable query gaps once each.
Sort gap names in ascending UTF-8 byte order.
Use empty arrays for empty lists.

Sort results by declaration package identity, kind, receiver, name and site.
Sort references by package identity, site, use and all `from` fields in schema order.
Compare identities and sites in schema order.

Use ascending UTF-8 byte order for strings and numeric order for integers.
Null comes first.
Equal records keep their multiplicity.

The command reuses `writeInspection`, `inspectionLine` and `inspectFailure`.
The command supplies the report renderer to the common writer to keep one cancellation and flush check.
Both text reports start with these three lines.

```text
query <query> version=<version>
scope <module> go=<goVersion> goos=<goos> goarch=<goarch> tags=<tags> cgo=<cgo> tests=<tests>
gaps <gaps>
```

For each symbol result, write one declaration line and one indented line per reference.

```text
declaration <package> <kind> <receiver> <name> <site>
  reference <package> <site> <use> from=<from>
```

For a comparison, write these lines once.

```text
type <type>
interface <interface>
value <value> pointer <pointer>
```

Each placeholder uses the compact JSON value of its field, including objects and nulls.
Use the same order in both formats.
End each line with one line feed.

## Query data flows and protection

The [inspection data flow](inspection.md#data-flow-and-protection) supplies the workspace, Go driver, caches and dependency services.
This diagram expands the query path inside the same process.

```mermaid
flowchart LR
    Caller[Developer or CI]
    subgraph Process[Starchart process]
        Cmd[Command]
        subgraph Code[Code package]
            Parse[Selector parser]
            Load[Shared inspection load]
            Graph[(Typed graph in memory)]
            Query[Declaration or type query]
            Load -->|Validated build and scope| Graph
            Graph -->|Objects and original syntax| Query
        end
        Cmd -->|Selector strings and form| Parse
        Parse -->|Candidates or syntax error| Cmd
        Cmd -->|Context, directory and tests| Load
        Load -->|Load error category| Cmd
        Cmd -->|Context and candidates| Query
        Query -->|Sorted report or error category| Cmd
    end
    Caller -->|Flags| Cmd
    Cmd -->|Report on stdout| Caller
    Cmd -->|Help or diagnostic on stderr| Caller
```

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| Caller input can change the Go query or expose arguments. | Parse selectors in memory. Keep fixed load patterns and diagnostics. | Try flag text, traversal and private markers. Check both streams and the load inputs. |
| A workspace can supply conflicting names or false targets. | Require distinct variant identities and typed object matches. | Check dotted collisions, shadowing, promotion and stored values. |
| Missing type data can cause a panic or a false result. | Check maps and types before library calls. | Remove each required map. Compare an invalid type with an empty interface. |
| Reports can expose private code and relationships. | Limit output to the schema. Escape every text field as JSON. | Check both formats for markers in bodies, signatures, constants and host paths. |
| Large source trees can delay cancellation. | Check the context during traversal. Keep no persistent index. | Cancel a scan and repeat it with a new context. |

Reports disclose private names, declaring receivers, source sites, uses, enclosing declarations and satisfaction results.
The caller must restrict access to both formats.
The Go toolchain still inherits the build environment and needs the isolation in the inspection design.
