package code

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const (
	baseRevision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headRevision = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// impactVariant gives one package variant below the test module with one file.
// An empty forTest means the production variant.
func impactVariant(name, variant, forTest, file string, imports ...string) InspectionPackage {
	p := InspectionPackage{Path: testModule + name, Name: "p", Variant: variant, Files: []InspectionFile{{Path: &file, Imports: []InspectionImport{}}}}
	if forTest != "" {
		p.ForTest = new(testModule + forTest)
	}
	for i, imp := range imports {
		p.Files[0].Imports = append(p.Files[0].Imports, InspectionImport{
			Path: testModule + imp, Kind: inspectionMain, Module: new("example.com/m"), Replacement: new("none"), Line: new(i + 3), Column: new(8),
		})
	}
	return p
}

func impactPackage(name string, imports ...string) InspectionPackage {
	return impactVariant(name, productionVariant, "", name+"/"+name+".go", imports...)
}

func impactTest(name string, imports ...string) InspectionPackage {
	return impactVariant(name+"_test", externalVariant, name, name+"/x_test.go", imports...)
}

// impactSnapshot gives a complete valid snapshot. Nil owners mean no model.
func impactSnapshot(t *testing.T, revision string, owners map[string]string, packages ...InspectionPackage) revisionSnapshot {
	t.Helper()
	s := revisionSnapshot{
		Query: "snapshot", Version: "2", Revision: revision, Model: owners != nil, Assignments: []ComponentAssignment{},
		Declarations: []SnapshotDeclaration{}, InterfaceUses: []SnapshotInterfaceUse{},
		Scope: InspectionScope{Module: "example.com/m", GoVersion: new("go1.27.5"), GOOS: new("linux"), GOARCH: new("amd64"), Tags: []string{"a"}, Cgo: new(false), Tests: true},
	}
	inventory := Inspection{Scope: s.Scope, Gaps: []string{}, Packages: append([]InspectionPackage{}, packages...)}
	if err := finishInspection(&inventory); err != nil {
		t.Fatal(err)
	}
	s.Gaps, s.Packages = inventory.Gaps, inventory.Packages
	for name, owner := range owners {
		s.Assignments = append(s.Assignments, ComponentAssignment{Package: testModule + name, Component: owner})
	}
	slices.SortFunc(s.Assignments, func(a, b ComponentAssignment) int { return strings.Compare(a.Package, b.Package) })
	return s
}

func changedFiles(names ...string) []byte {
	var list strings.Builder
	for _, name := range names {
		list.WriteString(name + "\x00")
	}
	return []byte(list.String())
}

func impactInput(t *testing.T, base, head revisionSnapshot, changes ...string) ImpactInput {
	t.Helper()
	return ImpactInput{
		Base: encodeReport(t, base), Head: encodeReport(t, head), Changes: changedFiles(changes...),
		BaseRevision: baseRevision, HeadRevision: headRevision,
	}
}

func compareImpact(t *testing.T, base, head revisionSnapshot, changes ...string) ImpactReport {
	t.Helper()
	r, err := CompareImpact(t.Context(), impactInput(t, base, head, changes...))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// affectedRows gives "package owner reasons files" for each affected package.
func affectedRows(s ImpactSide) []string {
	rows := []string{}
	for _, a := range s.Affected {
		rows = append(rows, fmt.Sprintf("%s %s %s %s %v", strings.TrimPrefix(a.Package, testModule), ownerText(a.Owner), a.Evidence, strings.Join(a.Reasons, ","), a.Files))
	}
	return rows
}

func ownerText(owner *string) string {
	if owner == nil {
		return "-"
	}
	return *owner
}

// importerRows gives "path variant evidence reason: steps" for each importer.
func importerRows(importers []ImpactImporter) []string {
	rows := []string{}
	for _, i := range importers {
		var row strings.Builder
		fmt.Fprintf(&row, "%s %s %s %s:", strings.TrimPrefix(i.Path, testModule), i.Variant, i.Evidence, i.Reason)
		for _, s := range i.Steps {
			fmt.Fprintf(&row, " %s@%s:%d:%d", strings.TrimPrefix(s.To.Path, testModule), s.File, s.Line, s.Column)
		}
		rows = append(rows, row.String())
	}
	return rows
}

func unknownRows(r ImpactReport) []string {
	rows := []string{}
	for _, u := range r.Unknown {
		rows = append(rows, strings.Join([]string{ownerText(u.Side), u.Kind, u.Name, u.Reason}, " "))
	}
	return rows
}

func checkRows(t *testing.T, name string, got []string, want ...string) {
	t.Helper()
	if diff := cmp.Diff(append([]string{}, want...), got); diff != "" {
		t.Errorf("%s: %s", name, diff)
	}
}

func TestImpactSelectsRevisionSide(t *testing.T) {
	base := impactSnapshot(t, baseRevision, map[string]string{"app": "ui", "old": "lib"}, impactPackage("app", "old"), impactPackage("old"))
	head := impactSnapshot(t, headRevision, map[string]string{"app": "ui", "new": "lib"}, impactPackage("app", "new"), impactPackage("new"))
	r := compareImpact(t, base, head, "app/app.go", "new/new.go", "old/old.go")
	checkRows(t, "base", affectedRows(r.Base), "app ui known changed-file [app/app.go]", "old lib known changed-file,removed [old/old.go]")
	checkRows(t, "head", affectedRows(*r.Head), "app ui known changed-file [app/app.go]", "new lib known added,changed-file [new/new.go]")
	checkRows(t, "unknown", unknownRows(r),
		"- file app/app.go no-supported-change", "head file new/new.go no-supported-change", "base file old/old.go no-supported-change")
	if r.Query != "impact" || r.Version != "2" || r.Proposal != nil || r.Base.Revision != baseRevision || r.Head.Revision != headRevision || !r.Base.Model || !r.Head.Model {
		t.Errorf("identity = %+v", r)
	}
	if diff := cmp.Diff([]string{"dynamic-use", "external-consumer", "other-build", "unsupported-change"}, r.Gaps); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(head.Scope, r.Scope); diff != "" {
		t.Error(diff)
	}
}

func TestImpactReassignedPackage(t *testing.T) {
	packages := func() []InspectionPackage {
		return []InspectionPackage{impactPackage("app", "lib"), impactPackage("lib")}
	}
	base := impactSnapshot(t, baseRevision, map[string]string{"app": "app", "lib": "one"}, packages()...)
	head := impactSnapshot(t, headRevision, map[string]string{"app": "app", "lib": "two"}, packages()...)
	r := compareImpact(t, base, head)
	checkRows(t, "base", affectedRows(r.Base), "lib one known reassigned []")
	checkRows(t, "head", affectedRows(*r.Head), "lib two known reassigned []")
	checkRows(t, "consumers", importerRows(r.Base.Consumers), "app production possible direct-import: lib@app/app.go:3:8")

	// Without both models, a different owner has no evidence.
	r = compareImpact(t, impactSnapshot(t, baseRevision, nil, packages()...), head)
	checkRows(t, "no base model", affectedRows(*r.Head))
	if !slices.Contains(r.Gaps, "base-model") || slices.Contains(r.Gaps, "head-model") || r.Base.Model {
		t.Errorf("gaps = %v", r.Gaps)
	}
}

func TestImpactShortestImporterPaths(t *testing.T) {
	packages := []InspectionPackage{
		impactPackage("lib"), impactPackage("mid", "lib"), impactPackage("app", "mid", "lib"), impactPackage("top", "mid"),
		impactPackage("idle"), impactTest("top", "top"), impactTest("idle", "idle"),
	}
	r, err := ProposeImpact(t.Context(), encodeReport(t, impactSnapshot(t, baseRevision, nil, packages...)), testModule+"lib")
	if err != nil {
		t.Fatal(err)
	}
	checkRows(t, "affected", affectedRows(r.Base), "lib - known proposed []")
	checkRows(t, "consumers", importerRows(r.Base.Consumers),
		"app production possible direct-import: lib@app/app.go:4:8",
		"mid production possible direct-import: lib@mid/mid.go:3:8",
		"top production possible indirect-import: mid@top/top.go:3:8 lib@mid/mid.go:3:8")
	checkRows(t, "tests", importerRows(r.Base.Tests),
		"top_test external possible indirect-import: top@top/x_test.go:3:8 mid@top/top.go:3:8 lib@mid/mid.go:3:8")
	if r.Head != nil || r.Proposal == nil || *r.Proposal != testModule+"lib" {
		t.Errorf("proposal = %+v", r)
	}
	if diff := cmp.Diff([]string{"base-model", "dynamic-use", "external-consumer", "head", "other-build", "unsupported-change"}, r.Gaps); diff != "" {
		t.Error(diff)
	}
}

func TestImpactTestOnlyConsumer(t *testing.T) {
	packages := []InspectionPackage{impactPackage("lib"), impactPackage("app"), impactTest("app", "lib"), impactTest("lib", "lib")}
	r, err := ProposeImpact(t.Context(), encodeReport(t, impactSnapshot(t, baseRevision, map[string]string{"app": "app"}, packages...)), testModule+"lib")
	if err != nil {
		t.Fatal(err)
	}
	checkRows(t, "consumers", importerRows(r.Base.Consumers))
	checkRows(t, "tests", importerRows(r.Base.Tests),
		"app_test external possible direct-import: lib@app/x_test.go:3:8", "lib_test external known affected-package:")
	if got := r.Base.Tests[0]; ownerText(got.Owner) != "app" || *got.ForTest != testModule+"app" {
		t.Errorf("test owner = %+v", got)
	}
	checkRows(t, "unknown", unknownRows(r), "base owner "+testModule+"lib no-component")
}

func TestImpactEqualPathOrder(t *testing.T) {
	packages := []InspectionPackage{impactPackage("top", "z", "a"), impactPackage("a", "lib"), impactPackage("z", "lib"), impactPackage("lib")}
	for range 20 {
		r, err := ProposeImpact(t.Context(), encodeReport(t, impactSnapshot(t, baseRevision, nil, packages...)), testModule+"lib")
		if err != nil {
			t.Fatal(err)
		}
		if got := importerRows(r.Base.Consumers)[1]; got != "top production possible indirect-import: a@top/top.go:4:8 lib@a/a.go:3:8" {
			t.Fatalf("path = %s", got)
		}
	}
}

func TestImpactPathsStayInRevision(t *testing.T) {
	base := impactSnapshot(t, baseRevision, nil, impactPackage("lib"), impactPackage("app", "lib"), impactPackage("other"))
	head := impactSnapshot(t, headRevision, nil, impactPackage("lib"), impactPackage("app"), impactPackage("other", "lib"))
	r := compareImpact(t, base, head, "lib/lib.go", "app/app.go", "other/other.go")
	checkRows(t, "base", importerRows(r.Base.Consumers))
	r = compareImpact(t, base, head, "lib/lib.go")
	checkRows(t, "base", importerRows(r.Base.Consumers), "app production possible direct-import: lib@app/app.go:3:8")
	checkRows(t, "head", importerRows(r.Head.Consumers), "other production possible direct-import: lib@other/other.go:3:8")
}

func TestImpactTestFileSelectsTestVariants(t *testing.T) {
	packages := func() []InspectionPackage {
		internal := impactVariant("lib", internalVariant, "lib", "lib/lib.go")
		internal.Files = append(internal.Files, InspectionFile{Path: new("lib/lib_test.go"), Imports: []InspectionImport{}})
		return []InspectionPackage{impactPackage("lib"), impactPackage("app", "lib"), internal, impactTest("lib", "lib"), impactTest("app", "app")}
	}
	base, head := impactSnapshot(t, baseRevision, nil, packages()...), impactSnapshot(t, headRevision, nil, packages()...)
	r := compareImpact(t, base, head, "lib/lib_test.go")
	checkRows(t, "affected", affectedRows(*r.Head), "lib - known changed-file [lib/lib_test.go]")
	checkRows(t, "consumers", importerRows(r.Head.Consumers))
	checkRows(t, "tests", importerRows(r.Head.Tests),
		"lib internal known affected-package:", "lib_test external possible direct-import: lib@lib/x_test.go:3:8")
	r = compareImpact(t, base, head, "lib/lib.go")
	checkRows(t, "production file", importerRows(r.Head.Tests),
		"app_test external possible indirect-import: app@app/x_test.go:3:8 lib@app/app.go:3:8",
		"lib internal known affected-package:", "lib_test external possible direct-import: lib@lib/x_test.go:3:8")
}

func TestImpactMove(t *testing.T) {
	base := impactSnapshot(t, baseRevision, nil, impactPackage("old"), impactPackage("app", "old"))
	head := impactSnapshot(t, headRevision, nil, impactPackage("new"), impactPackage("app", "new"))
	r := compareImpact(t, base, head, "old/old.go", "new/new.go", "app/app.go")
	checkRows(t, "base", affectedRows(r.Base), "app - known changed-file [app/app.go]", "old - known changed-file,removed [old/old.go]")
	checkRows(t, "head", affectedRows(*r.Head), "app - known changed-file [app/app.go]", "new - known added,changed-file [new/new.go]")
	checkRows(t, "unknown", unknownRows(r),
		"- file app/app.go no-supported-change", "head file new/new.go no-supported-change", "base file old/old.go no-supported-change")
}

func TestImpactListWithoutOldName(t *testing.T) {
	base := impactSnapshot(t, baseRevision, nil, impactPackage("old"))
	head := impactSnapshot(t, headRevision, nil, impactPackage("new"))
	checkRows(t, "old name", unknownRows(compareImpact(t, base, head, "new/new.go")), "head file new/new.go no-supported-change", "base file old/old.go not-in-changes")
	checkRows(t, "new name", unknownRows(compareImpact(t, base, head, "old/old.go")), "head file new/new.go not-in-changes", "base file old/old.go no-supported-change")
}

func TestImpactListWithChangedImports(t *testing.T) {
	base := impactSnapshot(t, baseRevision, nil, impactPackage("app", "a", "b"), impactPackage("a"), impactPackage("b"))
	site := impactPackage("app", "a", "b")
	site.Files[0].Imports[1].Column = new(9)
	line := impactPackage("app", "a", "b")
	line.Files[0].Imports[1].Line = new(9)
	for name, app := range map[string]InspectionPackage{
		"import": impactPackage("app", "a"), "target": impactPackage("app", "a", "a"), "line": line, "column": site,
	} {
		head := impactSnapshot(t, headRevision, nil, app, impactPackage("a"), impactPackage("b"))
		checkRows(t, name, unknownRows(compareImpact(t, base, head)), "- file app/app.go not-in-changes")
		checkRows(t, name+" listed", unknownRows(compareImpact(t, base, head, "app/app.go")), "- file app/app.go no-supported-change")
	}
}

func TestImpactUnknowns(t *testing.T) {
	packages := func() []InspectionPackage {
		return []InspectionPackage{impactPackage("app", "lib"), impactPackage("lib")}
	}
	base := impactSnapshot(t, baseRevision, map[string]string{"lib": "core"}, packages()...)
	head := impactSnapshot(t, headRevision, map[string]string{"lib": "core"}, packages()...)
	r := compareImpact(t, base, head, "README.md", "lib/lib_windows.go", "lib/lib.go", "README.md")
	checkRows(t, "unknown", unknownRows(r),
		"- file README.md outside-inventory", "- file lib/lib.go no-supported-change", "- file lib/lib_windows.go outside-inventory",
		"base owner "+testModule+"app no-component", "head owner "+testModule+"app no-component")
	checkRows(t, "affected", affectedRows(r.Base), "lib core known changed-file [lib/lib.go]")
}

// TestImpactUnknownOrder needs many items, because a short list can keep its order by accident.
func TestImpactUnknownOrder(t *testing.T) {
	packages, want := []InspectionPackage{}, []string{}
	for i := range 20 {
		p := impactPackage(fmt.Sprintf("p%02d", i))
		p.Files[0].Imports = []InspectionImport{{Path: "C", Kind: cgoImportKind, Replacement: new("none"), Line: new(3), Column: new(8)}}
		packages = append(packages, p)
		want = append(want, "base file "+*p.Files[0].Path+" no-typed-syntax", "base file "+*p.Files[0].Path+" not-in-changes")
	}
	base, head := impactSnapshot(t, baseRevision, nil, packages...), impactSnapshot(t, headRevision, nil)
	base.Scope.Cgo, head.Scope.Cgo = new(true), new(true)
	for range 10 {
		checkRows(t, "unknown", unknownRows(compareImpact(t, base, head)), want...)
	}
}

func TestImpactNonUTF8Name(t *testing.T) {
	s := impactSnapshot(t, baseRevision, nil, impactPackage("app"))
	head := impactSnapshot(t, headRevision, nil, impactPackage("app"))
	r := compareImpact(t, s, head, "docs/\xff.md")
	checkRows(t, "unknown", unknownRows(r), "- file docs/\xff.md outside-inventory")
	if !strings.Contains(string(encodeReport(t, r)), "docs/\uFFFD.md") {
		t.Error("report does not mark the incorrect bytes")
	}
}

// TestImpactDataPaths uses names of files that do not exist below the test directory.
func TestImpactDataPaths(t *testing.T) {
	t.Chdir(t.TempDir())
	s, head := impactSnapshot(t, baseRevision, nil, impactPackage("absent")), impactSnapshot(t, headRevision, nil, impactPackage("absent"))
	r := compareImpact(t, s, head, "absent/absent.go", "etc/passwd")
	checkRows(t, "affected", affectedRows(r.Base), "absent - known changed-file [absent/absent.go]")
}

func checkImpactError(t *testing.T, name string, input ImpactInput, want string) {
	t.Helper()
	r, err := CompareImpact(t.Context(), input)
	if !errors.Is(err, ComparisonError(want)) || !cmp.Equal(r, ImpactReport{}) {
		t.Errorf("%s = %+v, %v; want %s", name, r, err, want)
	}
}

func TestImpactRejectsRevisions(t *testing.T) {
	base, head := impactSnapshot(t, baseRevision, nil, impactPackage("a")), impactSnapshot(t, headRevision, nil, impactPackage("a"))
	stale := strings.Repeat("c", 40)
	input := impactInput(t, base, head)
	input.BaseRevision = stale
	checkImpactError(t, "stale base", input, "base report has a different revision")
	input = impactInput(t, base, head)
	input.HeadRevision = stale
	checkImpactError(t, "stale head", input, "head report has a different revision")
	checkImpactError(t, "swapped", impactInput(t, head, base), "base report has a different revision")
}

// unknownSettings gives a function for each gap that clears its setting.
func unknownSettings() map[string]func(*InspectionScope) {
	return map[string]func(*InspectionScope){
		"goVersion": func(s *InspectionScope) { s.GoVersion = nil },
		"goos":      func(s *InspectionScope) { s.GOOS = nil },
		"goarch":    func(s *InspectionScope) { s.GOARCH = nil },
		"tags":      func(s *InspectionScope) { s.Tags = nil },
		"cgo":       func(s *InspectionScope) { s.Cgo = nil },
	}
}

func TestImpactRejectsIncompleteSnapshot(t *testing.T) {
	for setting, clearSetting := range unknownSettings() {
		for _, side := range []string{baseSide, headSide} {
			base, head := impactSnapshot(t, baseRevision, nil, impactPackage("a")), impactSnapshot(t, headRevision, nil, impactPackage("a"))
			changed := &base
			if side == headSide {
				changed = &head
			}
			clearSetting(&changed.Scope)
			changed.Gaps = []string{setting}
			checkImpactError(t, side+" "+setting, impactInput(t, base, head), side+" report is incomplete: unknown "+setting)
		}
	}
	unknown := impactPackage("a")
	unknown.Files[0].Imports = append(unknown.Files[0].Imports, InspectionImport{Path: "x", Kind: unknownImportKind, Line: new(3), Column: new(8)})
	base, head := impactSnapshot(t, baseRevision, nil, unknown), impactSnapshot(t, headRevision, nil, impactPackage("a"))
	checkImpactError(t, "module gap", impactInput(t, base, head), "base report is incomplete: evidence gap")

	// A proposal keeps the gaps.
	r, err := ProposeImpact(t.Context(), encodeReport(t, base), testModule+"a")
	if err != nil || !slices.Contains(r.Gaps, moduleSetting) {
		t.Errorf("proposal = %v, %v", r.Gaps, err)
	}
}

func TestImpactRejectsDifferentBuild(t *testing.T) {
	for item, change := range map[string]func(*InspectionScope){
		"goVersion": func(s *InspectionScope) { s.GoVersion = new("go1.27.4") },
		"goos":      func(s *InspectionScope) { s.GOOS = new("darwin") },
		"goarch":    func(s *InspectionScope) { s.GOARCH = new("arm64") },
		"tags":      func(s *InspectionScope) { s.Tags = []string{} },
		"cgo":       func(s *InspectionScope) { s.Cgo = new(true) },
	} {
		base, head := impactSnapshot(t, baseRevision, nil, impactPackage("a")), impactSnapshot(t, headRevision, nil, impactPackage("a"))
		change(&head.Scope)
		checkImpactError(t, item, impactInput(t, base, head), "head report is incompatible: different "+item)
	}
	base, head := impactSnapshot(t, baseRevision, nil), impactSnapshot(t, headRevision, nil)
	head.Scope.Module = "example.com/other"
	checkImpactError(t, "module", impactInput(t, base, head), "head report is incompatible: different module")
}

func TestImpactRejectsInputs(t *testing.T) {
	valid := impactInput(t, impactSnapshot(t, baseRevision, nil, impactPackage("a")), impactSnapshot(t, headRevision, nil, impactPackage("a")))
	const rewrite = " report is malformed; write it again with starchart inspect -snapshot REVISION"
	input := valid
	input.Base = nil
	checkImpactError(t, "base", input, "base"+rewrite)
	input = valid
	input.Head = nil
	checkImpactError(t, "head", input, "head"+rewrite)
	input = valid
	input.Changes = []byte("a.go")
	checkImpactError(t, "changes", input, string(ErrChangedFiles))

	for _, pkg := range []string{testModule + "absent", testModule + "a_test", ""} {
		if _, err := ProposeImpact(t.Context(), valid.Base, pkg); !errors.Is(err, ErrImpactPackage) {
			t.Errorf("package %q = %v", pkg, err)
		}
	}
	if _, err := ProposeImpact(t.Context(), nil, testModule+"a"); !errors.Is(err, ComparisonError("base"+rewrite)) {
		t.Errorf("empty base = %v", err)
	}
}

func TestChangedFiles(t *testing.T) {
	for input, want := range map[string]map[string]bool{
		"":                          {},
		"a.go\x00":                  {"a.go": true},
		"a b/c\nd.go\x00a.go\x00":   {"a b/c\nd.go": true, "a.go": true},
		"-x\x00-x\x00docs/\xff\x00": {"-x": true, "docs/\xff": true},
	} {
		got, err := parseChangedFiles([]byte(input))
		if err != nil || !cmp.Equal(want, got) {
			t.Errorf("list %q = %v, %v", input, got, err)
		}
	}
}

func TestChangedFilesRejectsMalformed(t *testing.T) {
	for _, input := range []string{"a.go", "a.go\n", "a.go\x00b.go", "\x00", "a.go\x00\x00", "/a.go\x00", "../a.go\x00", "a/../b.go\x00", "./a.go\x00", ".\x00", "a//b.go\x00", "a/\x00"} {
		if got, err := parseChangedFiles([]byte(input)); !errors.Is(err, ErrChangedFiles) || got != nil {
			t.Errorf("list %q = %v, %v", input, got, err)
		}
	}
}

func FuzzParseChangedFiles(f *testing.F) {
	for _, seed := range []string{"", "a.go\x00", "a.go", "../a\x00", "\xff\x00", "a\x00a\x00"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		names, err := parseChangedFiles(data)
		if err != nil {
			if !errors.Is(err, ErrChangedFiles) || names != nil {
				t.Fatalf("list = %v, %v", names, err)
			}
			return
		}
		for name := range names {
			if !strings.Contains(string(data), name+"\x00") || name == "" || strings.HasPrefix(name, "/") {
				t.Fatalf("name %q", name)
			}
		}
	})
}

func TestImpactCancellation(t *testing.T) {
	base, head := impactSnapshot(t, baseRevision, nil, impactPackage("a"), impactPackage("b", "a")), impactSnapshot(t, headRevision, nil, impactPackage("a"), impactPackage("b", "a"))
	input := impactInput(t, base, head, "a/a.go")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := CompareImpact(ctx, input); !errors.Is(err, context.Canceled) || !cmp.Equal(r, ImpactReport{}) {
		t.Errorf("comparison = %+v, %v", r, err)
	}
	if r, err := ProposeImpact(ctx, input.Base, testModule+"a"); !errors.Is(err, context.Canceled) || !cmp.Equal(r, ImpactReport{}) {
		t.Errorf("proposal = %+v, %v", r, err)
	}
}

func TestImpactStepLimit(t *testing.T) {
	// A chain of n importers has n(n+1)/2 steps. 706 gives 249571 steps and 707 gives 250278.
	chain := func(importers int) error {
		packages := []InspectionPackage{impactPackage("p0")}
		for i := 1; i <= importers; i++ {
			packages = append(packages, impactPackage(fmt.Sprintf("p%d", i), fmt.Sprintf("p%d", i-1)))
		}
		_, err := ProposeImpact(t.Context(), encodeReport(t, impactSnapshot(t, baseRevision, nil, packages...)), testModule+"p0")
		return err
	}
	if err := chain(706); err != nil {
		t.Errorf("below the limit: %v", err)
	}
	if err := chain(707); !errors.Is(err, errImpactSteps) {
		t.Errorf("above the limit: %v", err)
	}
}
