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

// changedRows gives "kind receiver.name evidence reasons site" for each declaration in the report.
func changedRows(s ImpactSide) []string {
	rows := []string{}
	for _, d := range s.Declarations {
		rows = append(rows, fmt.Sprintf("%s %s.%s %s %s %s", d.Kind, ownerText(d.Receiver), d.Name, d.Evidence, strings.Join(d.Reasons, ","), siteText(d.Site)))
	}
	return rows
}

// useEvidence gives "path variant owner evidence use site" for each use of the declaration.
func useEvidence(d ImpactDeclaration) []string {
	rows := []string{}
	for _, u := range d.Uses {
		rows = append(rows, fmt.Sprintf("%s %s %s %s %s %s:%d:%d", strings.TrimPrefix(u.Path, testModule), u.Variant, ownerText(u.Owner), u.Evidence, u.Use, u.File, u.Line, u.Column))
	}
	return rows
}

func proposeDeclaration(t *testing.T, s revisionSnapshot, selector string) ImpactReport {
	t.Helper()
	parsed, err := ParseSelector(selector, true)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ProposeDeclarationImpact(t.Context(), encodeReport(t, s), parsed)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// compareSources captures two modules without test files. The list has all their files.
func compareSources(t *testing.T, before, after map[string]string) ImpactReport {
	t.Helper()
	base := captureSnapshot(t, moduleFixture(t, before), baseRevision)
	return compareImpact(t, base, captureSnapshot(t, moduleFixture(t, after), headRevision), slices.Sorted(maps.Keys(before))...)
}

// sourceCases gives one file for each case, before and after its change.
func sourceCases(cases map[string][2]string) (before, after map[string]string) {
	before, after = map[string]string{}, map[string]string{}
	for name, change := range cases {
		before["lib/"+name+".go"] = "package lib\n\n" + change[0] + "\n"
		after["lib/"+name+".go"] = "package lib\n\n" + change[1] + "\n"
	}
	return before, after
}

func TestDeclarationEvidenceClasses(t *testing.T) {
	r := proposeDeclaration(t, declarationSnapshot(t, baseRevision), testModule+"lib.Store.Save")
	checkRows(t, "declarations", changedRows(r.Base), "method Store.Save known proposed lib/lib.go:10:6")
	checkRows(t, "uses", useEvidence(r.Base.Declarations[0]),
		"app production app known value app/app.go:9:9",
		"app_test external app known call app/x_test.go:8:9",
		"other production - unknown dynamic-call other/other.go:12:9")
	checkRows(t, "consumers", importerRows(r.Base.Consumers), "app production possible direct-import: lib@app/app.go:3:8")
	checkRows(t, "tests", importerRows(r.Base.Tests), "app_test external possible direct-import: lib@app/x_test.go:3:8")
	checkRows(t, "affected", affectedRows(r.Base), "lib core known proposed []")
	checkRows(t, "unknown", unknownRows(r), "base owner "+testModule+"other no-component")
	if r.Version != "2" || r.Head != nil || r.Proposal == nil || *r.Proposal != testModule+"lib" {
		t.Errorf("identity = %+v", r)
	}
	if diff := cmp.Diff([]string{"dynamic-use", "external-consumer", "head", "other-build", "unsupported-change"}, r.Gaps); diff != "" {
		t.Error(diff)
	}
}

// TestInterfaceUseJoin gives unresolved uses only to methods with the same shape.
func TestInterfaceUseJoin(t *testing.T) {
	s := declarationSnapshot(t, baseRevision)
	member := proposeDeclaration(t, s, testModule+"lib.Saver.Save")
	checkRows(t, "interface method", useEvidence(member.Base.Declarations[0]), "other production - known dynamic-call other/other.go:12:9")

	captured := captureSnapshot(t, moduleFixture(t, librarySources()), baseRevision)
	r := proposeDeclaration(t, captured, testModule+"lib.Store.Close")
	checkRows(t, "foreign interface", useEvidence(r.Base.Declarations[0]), "app production - unknown dynamic-call app/app.go:10:8")
}

func TestProposeDeclarationImpact(t *testing.T) {
	s := captureSnapshot(t, apiFixture(t, nil), baseRevision)
	r := proposeDeclaration(t, s, testModule+"lib.Open")
	checkRows(t, "function", changedRows(r.Base), "func -.Open known proposed lib/lib.go:19:6")
	checkRows(t, "uses", useEvidence(r.Base.Declarations[0]), "lib_test external - known value lib/x_test.go:5:13")
	checkRows(t, "consumers", importerRows(r.Base.Consumers), "app production possible direct-import: lib@app/app.go:3:8")
	r = proposeDeclaration(t, s, testModule+"lib.Alias")
	checkRows(t, "type", changedRows(r.Base), "type -.Alias known proposed lib/lib.go:17:6")

	proposal, err := ProposeImpact(t.Context(), encodeReport(t, s), testModule+"lib")
	if err != nil || proposal.Base.Declarations == nil || len(proposal.Base.Declarations) != 0 {
		t.Errorf("package proposal = %v, %v", proposal.Base.Declarations, err)
	}
}

func TestDeclarationSelectorErrors(t *testing.T) {
	data := encodeReport(t, captureSnapshot(t, moduleFixture(t, librarySources()), baseRevision))
	for selector, want := range map[string]error{
		testModule + "lib.Absent": ErrImpactDeclaration, testModule + "lib.Limit": ErrImpactDeclaration,
		testModule + "lib.Default": ErrImpactDeclaration, testModule + "lib.open": ErrImpactDeclaration,
		testModule + "lib.hidden.Show": ErrImpactDeclaration, testModule + "lib.Store.Show": ErrImpactDeclaration,
		testModule + "lib.Exported": ErrImpactDeclaration, testModule + "....Open": ErrImpactDeclaration,
	} {
		parsed, err := ParseSelector(selector, true)
		if err != nil {
			t.Fatalf("%s: %v", selector, err)
		}
		if r, err := ProposeDeclarationImpact(t.Context(), data, parsed); !errors.Is(err, want) || !cmp.Equal(r, ImpactReport{}) {
			t.Errorf("%s = %+v, %v", selector, r, err)
		}
	}

	// A package path can end with a type name, so one selector can have two matches.
	s := declarationSnapshot(t, baseRevision)
	dotted := impactVariant("lib.Store", productionVariant, "", "dotted/dotted.go")
	s.Packages = slices.Insert(s.Packages, slices.IndexFunc(s.Packages, func(p InspectionPackage) bool { return p.Path == testModule+"other" }), dotted)
	save := s.Declarations[0]
	save.Package, save.Name, save.Site, save.Uses = testModule+"lib.Store", "Save", &InspectionSite{File: "dotted/dotted.go", Line: 3, Column: 6}, []SnapshotUse{}
	s.Declarations = append(s.Declarations, save)
	selector, err := ParseSelector(testModule+"lib.Store.Save", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ProposeDeclarationImpact(t.Context(), encodeReport(t, s), selector); !errors.Is(err, ErrInspectionAmbiguous) {
		t.Errorf("two matches = %v", err)
	}
	if _, err := ProposeDeclarationImpact(t.Context(), nil, selector); !errors.Is(err, ComparisonError("base report is malformed; write it again with starchart inspect -snapshot REVISION")) {
		t.Errorf("empty base = %v", err)
	}
}

func TestDeclarationRemovedMethod(t *testing.T) {
	const method = "func (s *Store) Save(ctx *Context, keys ...string) error { return nil }\n"
	replaced := map[string]string{
		"app/app.go": "package app\n", "lib/lib_test.go": "package lib\n",
		"lib/lib.go": strings.Replace(fixtureLibrary, method, "", 1),
	}
	base, head := captureSnapshot(t, apiFixture(t, nil), baseRevision), captureSnapshot(t, apiFixture(t, replaced), headRevision)
	r := compareImpact(t, base, head, "app/app.go", "lib/lib.go", "lib/lib_test.go")
	checkRows(t, "base", changedRows(r.Base), "func -.Run known removed app/app.go:7:6", "method Store.Save known removed lib/lib.go:7:17")
	checkRows(t, "head", changedRows(*r.Head))
	checkRows(t, "old uses", useEvidence(r.Base.Declarations[1]),
		"app production - known value app/app.go:8:16",
		"app production - unknown dynamic-call app/app.go:11:11",
		"lib internal - known call lib/lib_test.go:3:39")
	checkRows(t, "affected", affectedRows(r.Base),
		"app - known changed-declaration,changed-file [app/app.go]", "lib - known changed-declaration,changed-file [lib/lib.go lib/lib_test.go]")
	checkRows(t, "unknown", unknownRows(r))

	base.Revision, head.Revision = headRevision, baseRevision
	added := compareImpact(t, head, base)
	checkRows(t, "added", changedRows(*added.Head), "func -.Run known added app/app.go:7:6", "method Store.Save known added lib/lib.go:7:17")
	checkRows(t, "nothing removed", changedRows(added.Base))
}

func TestDeclarationSignatureChange(t *testing.T) {
	r := compareSources(t, map[string]string{
		"lib/lib.go":   "package lib\n\ntype T struct{}\n\nfunc (T) Method(a int) {}\n\nfunc Added() {}\n\nfunc Generic[V any](V) {}\n\nfunc Kind() {}\n\nfunc Parameter(a int) {}\n\nfunc Result() (a T) { return }\n\nfunc Same(a int) {}\n\nfunc Variadic(a []int) {}\n",
		"size/size.go": "package size\n\nconst N = 1\n",
		"grid/grid.go": "package grid\n\nimport \"example.com/m/size\"\n\nfunc Fill(cells [size.N]int) {}\n",
	}, map[string]string{
		"lib/lib.go":   "package lib\n\ntype T struct{}\n\nfunc (T) Method(a string) {}\n\nfunc Added(b int) {}\n\nfunc Generic[V comparable](V) {}\n\ntype Kind int\n\nfunc Parameter(a *int) {}\n\nfunc Result() (a *T) { return }\n\nfunc Same(a int) {}\n\nfunc Variadic(a ...int) {}\n",
		"size/size.go": "package size\n\nconst N = 2\n",
		"grid/grid.go": "package grid\n\nimport \"example.com/m/size\"\n\nfunc Fill(cells [size.N]int) {}\n",
	})
	changed := func(kind, reason string) []string {
		return []string{
			"func -.Fill known signature grid/grid.go:5:6", "func -.Added known signature lib/lib.go:7:6", "func -.Generic known signature lib/lib.go:9:6",
			kind + " -.Kind known " + reason + " lib/lib.go:11:6", "func -.Parameter known signature lib/lib.go:13:6", "func -.Result known signature lib/lib.go:15:6",
			"func -.Variadic known signature lib/lib.go:19:6", "method T.Method known signature lib/lib.go:5:10",
		}
	}
	checkRows(t, "base", changedRows(r.Base), changed("func", "removed")...)
	checkRows(t, "head", changedRows(*r.Head), changed("type", "added")...)
	if before, after := *r.Base.Declarations[0].Signature, *r.Head.Declarations[0].Signature; before != "func(cells [1]int)" || after != "func(cells [2]int)" {
		t.Errorf("signatures = %s, %s", before, after)
	}
	// The constant changes a signature in a different file, but the file of the constant explains nothing.
	checkRows(t, "unknown", unknownRows(r), "- file size/size.go no-supported-change")
}

func TestDeclarationParameterRename(t *testing.T) {
	before, after := sourceCases(map[string][2]string{
		"parameter": {"func Parameter(a int) {}", "func Parameter(b int) {}"},
		"removed":   {"func Removed() (err error) { return }", "func Removed() error { return nil }"},
		"result":    {"func Result() (a int) { return }", "func Result() (b int) { return }"},
	})
	r := compareSources(t, before, after)
	for _, side := range []ImpactSide{r.Base, *r.Head} {
		checkRows(t, side.Revision, changedRows(side),
			"func -.Parameter known parameter-names lib/parameter.go:3:6", "func -.Removed known parameter-names lib/removed.go:3:6", "func -.Result known parameter-names lib/result.go:3:6")
	}
	checkRows(t, "unknown", unknownRows(r))
}

func TestDeclarationBodyChange(t *testing.T) {
	r := compareSources(t, map[string]string{"lib/lib.go": "package lib\n\nfunc Count() int { return 1 }\n"}, map[string]string{"lib/lib.go": "package lib\n\nfunc Count() int { return 2 }\n"})
	checkRows(t, "base", changedRows(r.Base))
	checkRows(t, "head", changedRows(*r.Head))
	checkRows(t, "affected", affectedRows(*r.Head), "lib - known changed-file [lib/lib.go]")
	checkRows(t, "unknown", unknownRows(r), "- file lib/lib.go no-supported-change")
}

// TestDeclarationUnsupportedCases expects an unknown item for each file, a gap, and no claim about compatibility.
func TestDeclarationUnsupportedCases(t *testing.T) {
	before, after := sourceCases(map[string][2]string{
		"comment":    {"func Comment() {}", "func Comment() {} // Comment."},
		"constant":   {"const Constant = 1", "const Constant = 2"},
		"definition": {"type Definition struct{}", "type Definition struct{ N int }"},
		"receiver":   {"type Receiver struct{}\n\nfunc (Receiver) Method() {}", "type Receiver struct{}\n\nfunc (*Receiver) Method() {}"},
		"unexported": {"func unexported() {}", "func unexported(int) {}"},
		"hidden":     {"type hidden struct{}\n\nfunc (hidden) Method() {}", "type hidden struct{}\n\nfunc (hidden) Method(int) {}"},
		"variable":   {"var Variable int", "var Variable string"},
	})
	r := compareSources(t, before, after)
	checkRows(t, "declarations", append(changedRows(r.Base), changedRows(*r.Head)...))
	want := []string{}
	for _, name := range slices.Sorted(maps.Keys(before)) {
		want = append(want, "- file "+name+" no-supported-change")
	}
	checkRows(t, "unknown", unknownRows(r), want...)
	if !slices.Contains(r.Gaps, "unsupported-change") {
		t.Errorf("gaps = %v", r.Gaps)
	}

	// The types are identical, but their text differs.
	r = compareSources(t, map[string]string{"lib/lib.go": "package lib\n\nfunc Name[V any](V) {}\n"}, map[string]string{"lib/lib.go": "package lib\n\nfunc Name[W any](W) {}\n"})
	checkRows(t, "type parameter name", changedRows(r.Base), "func -.Name known signature lib/lib.go:3:6")
}

// TestDeclarationInterfaceAssignment has a site that needs the method but does not name it.
func TestDeclarationInterfaceAssignment(t *testing.T) {
	s := captureSnapshot(t, moduleFixture(t, map[string]string{
		"lib/lib.go": "package lib\n\ntype Saver interface{ Save() }\n\ntype Store struct{}\n\nfunc (Store) Save() {}\n",
		"app/app.go": "package app\n\nimport \"example.com/m/lib\"\n\nvar _ lib.Saver = lib.Store{}\n",
	}), baseRevision)
	r := proposeDeclaration(t, s, testModule+"lib.Store.Save")
	checkRows(t, "uses", useEvidence(r.Base.Declarations[0]))
	checkRows(t, "importers", importerRows(r.Base.Consumers), "app production possible direct-import: lib@app/app.go:3:8")
}

// untypedSnapshot has a file that imports C and no original site for its declaration.
func untypedSnapshot(t *testing.T, revision, signature string) revisionSnapshot {
	t.Helper()
	s := declarationSnapshot(t, revision)
	s.Scope.Cgo = new(true)
	lib := slices.IndexFunc(s.Packages, func(p InspectionPackage) bool { return p.Path == testModule+"lib" })
	s.Packages[lib].Files[0].Imports = []InspectionImport{{Path: "C", Kind: cgoImportKind, Replacement: new("none"), Line: new(3), Column: new(8)}}
	s.Packages[lib].Files = append(s.Packages[lib].Files, InspectionFile{Path: new("lib/pure.go"), Imports: []InspectionImport{}})
	for i := range s.Declarations {
		s.Declarations[i].Site = nil
	}
	s.Declarations[0].Signature = &signature
	return s
}

func TestDeclarationUntypedFile(t *testing.T) {
	base, head := untypedSnapshot(t, baseRevision, "func(name string)"), untypedSnapshot(t, headRevision, "func(text string)")
	r := compareImpact(t, base, head, "lib/lib.go", "lib/pure.go")
	checkRows(t, "declaration", changedRows(*r.Head), "func -.Open known parameter-names -")
	checkRows(t, "unknown", unknownRows(r),
		"base file lib/lib.go no-typed-syntax", "head file lib/lib.go no-typed-syntax", "- file lib/pure.go no-supported-change")
	proposal := proposeDeclaration(t, base, testModule+"lib.Open")
	checkRows(t, "proposal", unknownRows(proposal), "base file lib/lib.go no-typed-syntax")
	packages, err := ProposeImpact(t.Context(), encodeReport(t, base), testModule+"lib")
	if err != nil {
		t.Fatal(err)
	}
	checkRows(t, "package proposal", unknownRows(packages))
}

func TestDeclarationFileSides(t *testing.T) {
	base := impactSnapshot(t, baseRevision, nil, impactPackage("old"), impactTest("old"))
	head := impactSnapshot(t, headRevision, nil, impactPackage("new"))
	r := compareImpact(t, base, head, "new/new.go", "old/old.go", "old/x_test.go")
	checkRows(t, "unknown", unknownRows(r), "head file new/new.go no-supported-change", "base file old/old.go no-supported-change")
}

func TestDeclarationUsesStayInRevision(t *testing.T) {
	base, head := declarationSnapshot(t, baseRevision), declarationSnapshot(t, headRevision)
	head.Declarations[0].Signature, head.Declarations[0].Parameters = new("func(name int)"), []string{"int"}
	head.Declarations[0].Uses[0].Line = 70
	r := compareImpact(t, base, head)
	checkRows(t, "base", useEvidence(r.Base.Declarations[0]), "app_test external app known call app/x_test.go:7:9")
	checkRows(t, "head", useEvidence(r.Head.Declarations[0]), "app_test external app known call app/x_test.go:70:9")
}

// TestDeclarationUseLimit joins one group with many removed methods.
func TestDeclarationUseLimit(t *testing.T) {
	compare := func(ctx context.Context, methods, uses int) error {
		base := impactSnapshot(t, baseRevision, nil, impactPackage("lib"))
		group := SnapshotInterfaceUse{Name: "Save", Uses: []SnapshotUse{}}
		for i := range uses {
			group.Uses = append(group.Uses, SnapshotUse{InspectionSite{"lib/lib.go", i + 1, 1}, "value"})
		}
		base.InterfaceUses = []SnapshotInterfaceUse{group}
		empty := SnapshotDeclaration{Package: testModule + "lib", TypeParameters: []string{}, Parameters: []string{}, Results: []string{}, Uses: []SnapshotUse{}, Site: &InspectionSite{"lib/lib.go", 1, 1}}
		types, members := []SnapshotDeclaration{}, []SnapshotDeclaration{}
		for i := range methods {
			typ, member := empty, empty
			typ.Kind, typ.Name = "type", fmt.Sprintf("T%03d", i)
			member.Kind, member.Name, member.Receiver, member.Signature = "method", "Save", new(typ.Name), new("func()")
			types, members = append(types, typ), append(members, member)
		}
		base.Declarations = slices.Concat(types, members)
		head := impactSnapshot(t, headRevision, nil, impactPackage("lib"))
		r, err := CompareImpact(ctx, impactInput(t, base, head))
		if err != nil && !cmp.Equal(r, ImpactReport{}) {
			t.Errorf("report with an error: %v", err)
		}
		return err
	}
	if err := compare(t.Context(), 500, 500); err != nil {
		t.Errorf("at the limit: %v", err)
	}
	if err := compare(t.Context(), 501, 500); !errors.Is(err, errImpactUses) {
		t.Errorf("above the limit: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := compare(ctx, 1, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}
