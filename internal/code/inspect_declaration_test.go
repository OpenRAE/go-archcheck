package code

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// fixtureLibrary has each supported declaration and the main unsupported cases.
const fixtureLibrary = `package lib

type Context struct{}

type Store struct{ hidden }

func (s *Store) Save(ctx *Context, keys ...string) error { return nil }

func (Store) Close() (err error) { return nil }

func (Store) reset() {}

type Saver interface {
	Save(ctx *Context, keys ...string) error
}

type Alias = Store

func Open[K comparable, V any](names map[K]V) *Store { return nil }

func open() {}

type hidden struct{}

func (hidden) Show() {}

const Limit = 1

var Default Store
`

// librarySources gives the files of the declaration tests without test files.
func librarySources() map[string]string {
	return map[string]string{
		"lib/lib.go": fixtureLibrary,
		"app/app.go": `package app

import "example.com/m/lib"

type closer interface{ Close() error }

func Run(s lib.Saver, c closer, store *lib.Store) error {
	save := store.Save
	_ = save(nil)
	_ = c.Close()
	return s.Save(nil, "a")
}
`,
	}
}

// apiFixture adds test files, which make a capture slow. Each test can replace files.
func apiFixture(t *testing.T, replaced map[string]string) string {
	t.Helper()
	files := librarySources()
	files["lib/lib_test.go"] = `package lib

func check(s *Store) error { return s.Save(nil) }

func Exported() {}
`
	files["lib/x_test.go"] = `package lib_test

import "example.com/m/lib"

var _ = lib.Open[string, int]
`
	maps.Copy(files, replaced)
	return moduleFixture(t, files)
}

func moduleFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	module := map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"}
	maps.Copy(module, files)
	dir := inspectFixture(t, module)
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	return dir
}

func captureSnapshot(t *testing.T, dir, revision string) revisionSnapshot {
	t.Helper()
	data, err := InspectSnapshot(t.Context(), dir, revision, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := parseSnapshot(baseSide, data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func useRows(uses []SnapshotUse) string {
	rows := []string{}
	for _, u := range uses {
		rows = append(rows, fmt.Sprintf("%s:%d:%d=%s", u.File, u.Line, u.Column, u.Use))
	}
	return strings.Join(rows, " ")
}

func siteText(s *InspectionSite) string {
	if s == nil {
		return "-"
	}
	return fmt.Sprintf("%s:%d:%d", s.File, s.Line, s.Column)
}

func TestSnapshotDeclarationUses(t *testing.T) {
	s := captureSnapshot(t, apiFixture(t, nil), baseRevision)
	rows := []string{}
	for _, d := range s.Declarations {
		rows = append(rows, fmt.Sprintf("%s %s %s.%s %s %s", strings.TrimPrefix(d.Package, testModule), d.Kind, ownerText(d.Receiver), d.Name, siteText(d.Site), useRows(d.Uses)))
	}
	checkRows(t, "declarations", rows,
		"app func -.Run app/app.go:7:6 ",
		"lib type -.Alias lib/lib.go:17:6 ",
		"lib type -.Context lib/lib.go:3:6 lib/lib.go:7:27=reference lib/lib.go:14:12=reference",
		"lib func -.Open lib/lib.go:19:6 lib/x_test.go:5:13=value",
		"lib type -.Saver lib/lib.go:13:6 app/app.go:7:16=reference",
		"lib type -.Store lib/lib.go:5:6 app/app.go:7:44=reference lib/lib.go:7:10=reference lib/lib.go:9:7=reference lib/lib.go:11:7=reference lib/lib.go:17:14=reference lib/lib.go:19:48=reference lib/lib.go:29:13=reference lib/lib_test.go:3:15=reference",
		"lib interface-method Saver.Save lib/lib.go:14:2 app/app.go:11:11=dynamic-call",
		"lib method Store.Close lib/lib.go:9:14 ",
		"lib method Store.Save lib/lib.go:7:17 app/app.go:8:16=value lib/lib_test.go:3:39=call")
	rows = []string{}
	for _, g := range s.InterfaceUses {
		rows = append(rows, fmt.Sprintf("%s %d %d %s", g.Name, g.Parameters, g.Results, useRows(g.Uses)))
	}
	checkRows(t, "interface uses", rows, "Close 0 1 app/app.go:10:8=dynamic-call", "Save 2 1 app/app.go:11:11=dynamic-call")
}

func snapshotDeclaration(t *testing.T, s revisionSnapshot, receiver, name string) SnapshotDeclaration {
	t.Helper()
	i := slices.IndexFunc(s.Declarations, func(d SnapshotDeclaration) bool {
		return d.Name == name && (d.Receiver == nil && receiver == "" || d.Receiver != nil && *d.Receiver == receiver)
	})
	if i < 0 {
		t.Fatalf("no declaration %s.%s", receiver, name)
	}
	return s.Declarations[i]
}

func TestSnapshotDeclarationSignatures(t *testing.T) {
	s := captureSnapshot(t, moduleFixture(t, librarySources()), baseRevision)
	type signature struct {
		Text                                *string
		TypeParameters, Parameters, Results []string
	}
	got := map[string]signature{}
	for _, selected := range []string{"Store.Save", "Saver.Save", ".Open", ".Store", "Store.Close"} {
		receiver, name, _ := strings.Cut(selected, ".")
		d := snapshotDeclaration(t, s, receiver, name)
		got[selected] = signature{d.Signature, d.TypeParameters, d.Parameters, d.Results}
	}
	save := signature{new("func(ctx *example.com/m/lib.Context, keys ...string) error"), []string{}, []string{"*example.com/m/lib.Context", "...string"}, []string{"error"}}
	want := map[string]signature{
		"Store.Save": save, "Saver.Save": save, ".Store": {nil, []string{}, []string{}, []string{}},
		"Store.Close": {new("func() (err error)"), []string{}, []string{}, []string{"error"}},
		".Open": {
			new("func[K comparable, V any](names map[K]V) *example.com/m/lib.Store"),
			[]string{"K comparable", "V any"}, []string{"map[K]V"}, []string{"*example.com/m/lib.Store"},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}

// TestSnapshotOrderIsStable reverses the variants, because the package graph has no stable order.
func TestSnapshotOrderIsStable(t *testing.T) {
	b := captureBuild(t, apiFixture(t, nil))
	var first, second revisionSnapshot
	if err := first.addDeclarations(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	slices.Reverse(b.entries)
	if err := second.addDeclarations(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(first.Declarations, second.Declarations); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(first.InterfaceUses, second.InterfaceUses); diff != "" {
		t.Error(diff)
	}
}

func captureBuild(t *testing.T, dir string) inspectionBuild {
	t.Helper()
	b, err := loadInspection(t.Context(), dir, true, true, load, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDeclarationCaptureCancellation(t *testing.T) {
	b := captureBuild(t, moduleFixture(t, map[string]string{"lib/lib.go": fixtureLibrary}))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var s revisionSnapshot
	if err := s.addDeclarations(ctx, b); !errors.Is(err, context.Canceled) || s.Declarations != nil {
		t.Errorf("canceled = %v, %v", s.Declarations, err)
	}
	if err := s.addDeclarations(t.Context(), b); err != nil || len(s.Declarations) != 8 {
		t.Errorf("retry = %d declarations, %v", len(s.Declarations), err)
	}
}

func TestDeclarationCaptureIncompleteTypes(t *testing.T) {
	b := captureBuild(t, moduleFixture(t, map[string]string{"lib/lib.go": fixtureLibrary}))
	b.entries[0].pkg.IllTyped = true
	var s revisionSnapshot
	if err := s.addDeclarations(t.Context(), b); !errors.Is(err, ErrInspectionIncomplete) {
		t.Errorf("incomplete types = %v", err)
	}
}

// declarationSnapshot has a type, a method, a function and an interface with uses.
func declarationSnapshot(t *testing.T, revision string) revisionSnapshot {
	t.Helper()
	s := impactSnapshot(t, revision, map[string]string{"app": "app", "lib": "core"},
		impactPackage("lib"), impactPackage("app", "lib"), impactTest("app", "lib"), impactPackage("other"))
	at := func(line int) *InspectionSite { return &InspectionSite{File: "lib/lib.go", Line: line, Column: 6} }
	use := func(file string, line int, name string) SnapshotUse {
		return SnapshotUse{File: file, Line: line, Column: 9, Use: name}
	}
	save := func(kind, receiver string, line int, uses ...SnapshotUse) SnapshotDeclaration {
		return SnapshotDeclaration{
			Package: testModule + "lib", Kind: kind, Receiver: &receiver, Name: "Save", Signature: new("func(key string) error"),
			TypeParameters: []string{}, Parameters: []string{"string"}, Results: []string{"error"}, Site: at(line), Uses: append([]SnapshotUse{}, uses...),
		}
	}
	typ := func(name string, line int, uses ...SnapshotUse) SnapshotDeclaration {
		return SnapshotDeclaration{
			Package: testModule + "lib", Kind: "type", Name: name,
			TypeParameters: []string{}, Parameters: []string{}, Results: []string{}, Site: at(line), Uses: append([]SnapshotUse{}, uses...),
		}
	}
	open := typ("Open", 3, use("app/x_test.go", 7, "call"))
	open.Kind, open.Signature, open.Parameters = "func", new("func(name string)"), []string{"string"}
	dynamic := use("other/other.go", 12, "dynamic-call")
	s.Declarations = []SnapshotDeclaration{
		open, typ("Saver", 4), typ("Store", 5, use("app/app.go", 8, "reference")),
		save("interface-method", "Saver", 9, dynamic),
		save("method", "Store", 10, use("app/app.go", 9, "value"), use("app/x_test.go", 8, "call")),
	}
	s.InterfaceUses = []SnapshotInterfaceUse{{Name: "Save", Parameters: 1, Results: 1, Uses: []SnapshotUse{dynamic}}}
	return s
}

func TestSnapshotRejectsChangedDeclarations(t *testing.T) {
	if _, err := parseSnapshot(headSide, encodeReport(t, declarationSnapshot(t, baseRevision))); err != nil {
		t.Fatal(err)
	}
	declaration := func(i int, change func(*SnapshotDeclaration)) func(*revisionSnapshot) {
		return func(s *revisionSnapshot) { change(&s.Declarations[i]) }
	}
	open := func(change func(*SnapshotDeclaration)) func(*revisionSnapshot) { return declaration(0, change) }
	method := func(change func(*SnapshotDeclaration)) func(*revisionSnapshot) { return declaration(4, change) }
	group := func(change func(*SnapshotInterfaceUse)) func(*revisionSnapshot) {
		return func(s *revisionSnapshot) { change(&s.InterfaceUses[0]) }
	}
	for name, change := range map[string]func(*revisionSnapshot){
		"null declarations":      func(s *revisionSnapshot) { s.Declarations, s.InterfaceUses = nil, []SnapshotInterfaceUse{} },
		"null interface uses":    func(s *revisionSnapshot) { s.InterfaceUses = nil },
		"null type parameters":   open(func(d *SnapshotDeclaration) { d.TypeParameters = nil }),
		"null parameters":        declaration(1, func(d *SnapshotDeclaration) { d.Parameters = nil }),
		"null results":           open(func(d *SnapshotDeclaration) { d.Results = nil }),
		"declaration order":      func(s *revisionSnapshot) { slices.Reverse(s.Declarations) },
		"repeated declaration":   func(s *revisionSnapshot) { s.Declarations = slices.Insert(s.Declarations, 0, s.Declarations[0]) },
		"absent package":         open(func(d *SnapshotDeclaration) { d.Package = testModule + "absent" }),
		"test package":           open(func(d *SnapshotDeclaration) { d.Package = testModule + "app_test" }),
		"unknown kind":           open(func(d *SnapshotDeclaration) { d.Kind = "const" }),
		"unexported name":        open(func(d *SnapshotDeclaration) { d.Name = "open" }),
		"incorrect name":         open(func(d *SnapshotDeclaration) { d.Name = "O pen" }),
		"function receiver":      method(func(d *SnapshotDeclaration) { d.Kind = "func" }),
		"method no receiver":     open(func(d *SnapshotDeclaration) { d.Kind = "method" }),
		"absent receiver type":   method(func(d *SnapshotDeclaration) { d.Receiver = new("Zone") }),
		"function receiver type": method(func(d *SnapshotDeclaration) { d.Receiver = new("Open") }),
		"no signature":           open(func(d *SnapshotDeclaration) { d.Signature = nil }),
		"type signature":         declaration(1, func(d *SnapshotDeclaration) { d.Signature = new("func()") }),
		"type parameters":        declaration(1, func(d *SnapshotDeclaration) { d.Parameters = []string{"int"} }),
		"site of other package":  open(func(d *SnapshotDeclaration) { d.Site.File = "app/app.go" }),
		"zero site line":         open(func(d *SnapshotDeclaration) { d.Site.Line = 0 }),
		"zero site column":       open(func(d *SnapshotDeclaration) { d.Site.Column = 0 }),
		"no site":                open(func(d *SnapshotDeclaration) { d.Site = nil }),
		"foreign use":            open(func(d *SnapshotDeclaration) { d.Uses[0].File = "../private-marker.go" }),
		"zero use line":          open(func(d *SnapshotDeclaration) { d.Uses[0].Line = 0 }),
		"zero use column":        open(func(d *SnapshotDeclaration) { d.Uses[0].Column = 0 }),
		"unknown use":            open(func(d *SnapshotDeclaration) { d.Uses[0].Use = "private-marker" }),
		"use of other kind":      open(func(d *SnapshotDeclaration) { d.Uses[0].Use = "dynamic-call" }),
		"repeated use":           open(func(d *SnapshotDeclaration) { d.Uses = append(d.Uses, d.Uses[0]) }),
		"empty group":            group(func(g *SnapshotInterfaceUse) { g.Uses = []SnapshotUse{} }),
		"group name":             group(func(g *SnapshotInterfaceUse) { g.Name = "Load" }),
		"group parameters":       group(func(g *SnapshotInterfaceUse) { g.Parameters = 2 }),
		"group results":          group(func(g *SnapshotInterfaceUse) { g.Results = 0 }),
		"group use":              group(func(g *SnapshotInterfaceUse) { g.Uses[0].Use = "call" }),
		"group file":             group(func(g *SnapshotInterfaceUse) { g.Uses[0].File = "absent.go" }),
		"repeated group":         func(s *revisionSnapshot) { s.InterfaceUses = append(s.InterfaceUses, s.InterfaceUses[0]) },
		"group without a method": func(s *revisionSnapshot) { s.Declarations = s.Declarations[:4] },
	} {
		s := declarationSnapshot(t, baseRevision)
		change(&s)
		checkMalformed(t, name, encodeReport(t, s))
	}
}

// TestSnapshotUseText fixes the grouped form of the uses. Each other text of the same uses is malformed.
func TestSnapshotUseText(t *testing.T) {
	s := declarationSnapshot(t, baseRevision)
	at := func(line, column int, name string) SnapshotUse {
		return SnapshotUse{File: "app/app.go", Line: line, Column: column, Use: name}
	}
	s.Declarations[4].Uses = SnapshotUses{at(8, 9, "call"), at(9, 2, "value"), at(9, 30, "call")}
	const calls, values = `{"file":"app/app.go","use":"call","sites":[[8,9],[9,30]]}`, `{"file":"app/app.go","use":"value","sites":[[9,2]]}`
	const uses = `[` + calls + `,` + values + `]`
	text := string(encodeReport(t, s))
	if strings.Count(text, uses) != 1 {
		t.Fatalf("snapshot has no %s: %s", uses, text)
	}
	got, err := parseSnapshot(headSide, []byte(text))
	if diff := cmp.Diff(s, got); err != nil || diff != "" {
		t.Errorf("round trip = %v, %s", err, diff)
	}
	for name, other := range map[string]string{
		"null uses":            `null`,
		"no list":              `{}`,
		"group order":          `[` + values + `,` + calls + `]`,
		"split group":          `[{"file":"app/app.go","use":"call","sites":[[8,9]]},{"file":"app/app.go","use":"call","sites":[[9,30]]},` + values + `]`,
		"site order":           `[{"file":"app/app.go","use":"call","sites":[[9,30],[8,9]]},` + values + `]`,
		"empty group":          `[` + calls + `,{"file":"app/app.go","use":"value","sites":[]}]`,
		"no column":            `[{"file":"app/app.go","use":"call","sites":[[8]]}]`,
		"third number":         `[{"file":"app/app.go","use":"call","sites":[[8,9,1]]}]`,
		"unknown field":        `[{"file":"app/app.go","use":"call","sites":[[8,9]],"private-marker":1}]`,
		"two uses at one site": `[{"file":"app/app.go","use":"call","sites":[[9,2]]},` + values + `]`,
	} {
		checkMalformed(t, name, []byte(strings.Replace(text, uses, other, 1)))
	}
}
