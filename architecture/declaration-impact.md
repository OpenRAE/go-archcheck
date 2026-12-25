# Declaration impact between two revisions

This design finds the uses of a proposed or changed Go declaration.
It applies the declaration rules in [decision 0017](../docs/decisions/0017-change-impact.md).

[Package impact](package-impact.md) defines the command, both report formats, the failures and the importer search.
[Semantic evidence](semantic-evidence.md) defines the selector, the declaration kinds and the use names.

## Supported declarations

A snapshot has the exported declarations of each `production` package in the module.
This includes packages with the name `main` and packages below `internal`.

| Kind | Declaration |
| --- | --- |
| `func` | Exported package function |
| `type` | Exported type name, including an alias |
| `method` | Exported method that an exported defined type declares |
| `interface-method` | Exported method that an exported defined interface type declares |

`token.IsExported` checks the name and the receiver name.
The capture reads the package scope, `Named.Methods` and `Interface.ExplicitMethods`.

`semanticObject` gives the object and the kind, as for the [declaration query](semantic-evidence.md#declaration-identity).

The package, the kind, the receiver and the name identify a declaration.
A move to a different package or a change of kind thus gives one removed and one added declaration.

A declaration in a file that imports `C` has a null site, because its compiled source is not an original file.

## Signatures

`signature` is the text of [`types.TypeString`](https://pkg.go.dev/go/types@go1.27.5#TypeString) for the function type.
The qualifier writes the full path of each package.
A type has a null signature.

`TypeString` writes parameter names, but the names are not a part of the [function type](https://go.dev/ref/spec#Function_types).
The snapshot thus also gives the text of each type separately.

| Field | Items |
| --- | --- |
| `typeParameters` | The name, one space and the constraint of each type parameter |
| `parameters` | The type of each parameter. A variadic type starts with `...`. |
| `results` | The type of each result |

`TypeString` omits the receiver, so a snapshot does not show a change between a value and a pointer receiver.

## Uses

The scan uses the reference scanner of the [declaration query](semantic-evidence.md#source-and-call-evidence).
It uses the typed graph that also gives the inventory.

Two package variants can contain the same source file.
The scan reads each file one time, in its `production` variant.
If no `production` variant has the file, it reads the first variant in inventory order.

Each variant has its own type objects.
The scan thus maps the object of each variant to the one declaration.

The reader finds the package of a use from its file with the same rule.
A use thus needs no package identity in the snapshot.

| Snapshot list | Uses |
| --- | --- |
| `declarations[].uses` | Each identifier that denotes the declaration, with `call`, `dynamic-call`, `value` or `reference` |
| `interfaceUses` | Each identifier that denotes a method of an interface, with `dynamic-call` or `value` |

`interfaceUses` includes interfaces of dependencies and of the standard library.
Its groups have the method name, the number of parameters and the number of results.

The capture keeps a group only if a `method` of the snapshot has the same three values.

### Evidence classes

| Evidence | Item | Meaning |
| --- | --- | --- |
| `known` | A use from `declarations[].uses` | The source at this site refers to the declaration. |
| `unknown` | A use from the `interfaceUses` group of a selected `method` | The dynamic target of this site is not resolved. It can be the selected method. |
| `possible` | A consumer or a test with an import path | The package can reach the package of the declaration. The path shows no use. |

A `dynamic-call` of an `interface-method` is a known use of that interface member.
Its runtime target stays unknown.

The name and the two counts are necessary for a method to implement the interface member.
They are not sufficient, so the site can have no relation to the selected method.

This rule includes promoted methods and generic types.
A comparison with `types.Implements` finds neither from the declaring type alone.

The evidence of a package and the evidence of a use are different facts.

A test variant of the affected package is `known`, although it can have no use of the declaration.
An importer stays `possible` when it also has a known use.
The caller compares the `path`, `variant` and `forTest` fields of the two lists.

## Selection before a change

`-impact -base FILE -symbol SELECTOR` selects one declaration in the base snapshot.
`code.ParseSelector` checks the selector, as for `-symbol` alone.
A selector with two different matches is ambiguous.

The declaration has the reason `proposed`.
Its package also has this reason, so the importer search starts at all variants of the package.

The snapshot has no unsupported declarations.
A selector for one of them gives the same error as an absent name.

## Comparison of two revisions

The comparison reads the declarations of all packages, also without a listed file.
A constant in a different package can change an array type and thus a signature.

| Reason | Condition | Side |
| --- | --- | --- |
| `removed` | Only the base has the declaration | Base |
| `added` | Only the head has the declaration | Head |
| `signature` | A type parameter, a parameter type or a result type differs | Both |
| `parameter-names` | The signatures differ, but these three lists are equal | Both |

`parameter-names` also applies to names of results and to a name that only one revision has.

Each side gives its own signature, site and uses.
A deleted method thus keeps its site and its old callers on the base side.

Its package has the reason `changed-declaration` on each side that has the declaration in the report.
The importer search then starts at all variants of the package.

A body-only change gives no declaration in the report.
The package has the reason `changed-file`, and the file has the unknown reason `no-supported-change`.
To find the uses of that function, select it with `-symbol`.

## Unsupported cases

The gap `unsupported-change` occurs in each impact report.
It means that the report does not detect or explain the cases in this table.

| Case | Result |
| --- | --- |
| Function body or comment | `no-supported-change` for the file, if no other declaration in the file changed |
| Definition of a type that both revisions have, including fields, embedded types and type parameters | As above |
| Constant or variable | As above |
| Unexported declaration, or exported method of an unexported type | As above |
| Exported name in a test file | No item |
| Change between a value and a pointer receiver | As above |
| Promoted method | The report gives only the declaration in the embedded type. |
| Different name of a type parameter, or of a parameter in a nested function type | `signature`, although the types can be identical |
| Alias in place of its type | `signature`, although the types can be identical |
| New or removed interface member | `added` or `removed`. The report does not find the types that implement the interface. |
| Assignment or conversion of a type to an interface | No item. The source does not name the methods that the interface needs. |
| Call through a function value | Only the use that takes the value is known. The gap `dynamic-use` applies. |
| Call from a dependency, reflection or assembly code | The gaps `dynamic-use` and `external-consumer` apply. |
| File that imports `C` | `no-typed-syntax` for the file in place of `no-supported-change`, because the scan finds no uses there |

No reason states that a change is compatible or incompatible, or that it has a runtime effect.
[`apidiff`](https://pkg.go.dev/golang.org/x/exp/apidiff) can estimate compatibility for a release.

## Data flow and protection

This diagram expands the capture and the reader in the [package impact data flow](package-impact.md#data-flow-and-protection).
The trust boundaries stay the same.

```mermaid
flowchart LR
    Caller[Developer or CI]
    subgraph Workspace[Report boundary]
        Reports[(Snapshots)]
    end
    subgraph Process[Starchart process]
        Graph[(Typed graph in memory)]
        Declare[Declaration capture]
        Scan[Use scan]
        Validate[Snapshot validation]
        Compare[Selection or comparison]
        Join[Join of interface uses]
        Search[Reverse import search]
        Graph -->|Package scopes| Declare
        Graph -->|Original syntax and types| Scan
        Declare -->|Declaration objects| Scan
    end
    Declare -->|Signatures and sites| Caller
    Scan -->|Use sites| Caller
    Caller -->|Snapshot files| Reports
    Reports -->|Bytes up to the limit| Validate
    Caller -->|Selector| Compare
    Validate -->|Valid declarations| Compare
    Validate -->|Valid interface uses| Join
    Compare -->|Declarations with reasons| Join
    Compare -->|Affected packages| Search
    Join -->|Known and unknown uses| Caller
    Search -->|Possible importers| Caller
```

| Boundary and threat | Control | Verification |
| --- | --- | --- |
| A changed snapshot names a foreign file, an unsupported declaration or a repeated use | The identity, file and order checks of the reader, and the byte comparison | Each of these changes gives the malformed report error |
| Interface uses multiply for many methods | A limit of 250,000 uses on each side, checked before each group is added | One group for many removed methods stops the command |
| Signature text adds terminal lines | JSON fields in both formats | Control characters in a signature stay escaped |
| A selector opens a file or changes a Go query | The query compares the selector only with snapshot data and starts no load | An incorrect selector gives status 2 before file access. A path pattern matches no declaration. |
| A selector leaks through an error | Fixed messages | Marker text never reaches standard error |
| A missing use looks like proof of no use | Gaps in each report, and `no-typed-syntax` for each applicable file | A file that imports `C` gives this item |
| A declaration change looks like a compatibility result | Reasons that state only the difference, and the gap `unsupported-change` | A parameter rename and a body-only change give their specified items |

The reader cannot detect a use that a changed snapshot omits.
The caller must thus take snapshots from trusted jobs, as for package impact.

A snapshot also discloses exported names, signatures and use sites.
It contains no function bodies, comments or values of constants.
An array type can show the value of its length constant.
