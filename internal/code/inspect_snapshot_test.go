package code

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

// snapshotFixture has production, internal, external and recompiled variants.
func snapshotFixture(t *testing.T) string {
	t.Helper()
	dir := inspectFixture(t, map[string]string{
		"go.mod":            "module example.com/m\n\ngo 1.27.0\n",
		"lib/lib.go":        "package lib\n\nimport _ \"strings\"\n",
		"lib/lib_test.go":   "package lib\n\nimport _ \"example.com/m/kit\"\n",
		"lib/x_test.go":     "package lib_test\n\nimport (\n\t_ \"example.com/m/helper\"\n\t_ \"example.com/m/lib\"\n)\n",
		"helper/helper.go":  "package helper\n\nimport _ \"example.com/m/lib\"\n",
		"kit/kit.go":        "package kit\n",
		"app/app.go":        "package app\n\nimport _ \"example.com/m/helper\"\n",
		"app/x_test.go":     "package app_test\n\nimport _ \"example.com/m/app\"\n",
		"only/only_test.go": "package only\n\nimport _ \"example.com/m/kit\"\n",
	})
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	return dir
}

func snapshotModel() *model.Model {
	return &model.Model{Module: "example.com/m", Components: []model.Component{
		{ID: "lib", Packages: []string{"example.com/m/lib"}}, {ID: "app", Packages: []string{"example.com/m/app", "example.com/m/only"}},
	}}
}

func TestSnapshotRoundTrip(t *testing.T) {
	data, err := InspectSnapshot(t.Context(), snapshotFixture(t), baseRevision, snapshotModel())
	if err != nil {
		t.Fatal(err)
	}
	s, err := parseSnapshot(baseSide, data)
	if err != nil {
		t.Fatal(err)
	}
	want := []ComponentAssignment{{"example.com/m/app", "app"}, {"example.com/m/lib", "lib"}, {"example.com/m/only", "app"}}
	if diff := cmp.Diff(want, s.Assignments); diff != "" {
		t.Error(diff)
	}
	if s.Revision != baseRevision || !s.Model || len(s.Gaps) != 0 || !s.Scope.Tests || s.Scope.GoVersion == nil || s.Scope.Tags == nil {
		t.Errorf("snapshot = %+v", s)
	}
	// The derived graph selects the same variants as the typed graph.
	r, err := ProposeImpact(t.Context(), data, "example.com/m/lib")
	if err != nil {
		t.Fatal(err)
	}
	checkRows(t, "consumers", importerRows(r.Base.Consumers),
		"app production possible indirect-import: helper@app/app.go:3:10 lib@helper/helper.go:3:10",
		"helper production possible direct-import: lib@helper/helper.go:3:10")
	checkRows(t, "tests", importerRows(r.Base.Tests),
		"app_test external possible indirect-import: app@app/x_test.go:3:10 helper@app/app.go:3:10 lib@helper/helper.go:3:10",
		"lib internal known affected-package:", "lib_test external known affected-package:")
}

func TestSnapshotGraphMatchesTypedGraph(t *testing.T) {
	dir := snapshotFixture(t)
	_, _, graph, err := loadInspectionGraph(t.Context(), dir, true, load)
	if err != nil {
		t.Fatal(err)
	}
	want := map[InspectionSelector][]InspectionStep{}
	for from, steps := range graph.edges {
		for _, step := range steps {
			if step.To.Kind == inspectionMain {
				to := step.To.Selector()
				step.To = graph.endpoints[from]
				want[to] = append(want[to], step)
			}
		}
	}
	for _, steps := range want {
		slices.SortFunc(steps, compareInspectionSteps)
	}
	data, err := InspectSnapshot(t.Context(), dir, baseRevision, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := parseSnapshot(baseSide, data)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, newImpactEvidence(baseSide, s).reversedImports()); diff != "" {
		t.Error(diff)
	}
	recompiled := InspectionSelector{Path: "example.com/m/helper", Variant: recompiledVariant, ForTest: "example.com/m/lib"}
	if len(want[recompiled]) != 1 {
		t.Errorf("fixture has no recompiled import: %v", want)
	}
}

func TestSnapshotRejectsForeignModel(t *testing.T) {
	m := snapshotModel()
	m.Module = "example.com/other"
	if data, err := InspectSnapshot(t.Context(), snapshotFixture(t), baseRevision, m); !errors.Is(err, ErrComponentModule) || data != nil {
		t.Errorf("foreign model = %q, %v", data, err)
	}
	if data, err := InspectSnapshot(t.Context(), t.TempDir(), baseRevision, m); !errors.Is(err, ErrInspectionRoot) || data != nil {
		t.Errorf("no module = %q, %v", data, err)
	}
}

func TestSnapshotCaptureErrors(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n", "a.go": "package m\nvar _ = missing\n"})
	if data, err := InspectSnapshot(t.Context(), dir, baseRevision, nil); !errors.Is(err, ErrInspectionLoad) || data != nil {
		t.Errorf("failed build = %q, %v", data, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if data, err := InspectSnapshot(ctx, dir, baseRevision, nil); !errors.Is(err, context.Canceled) || data != nil {
		t.Errorf("canceled = %q, %v", data, err)
	}
}

func TestSnapshotLimit(t *testing.T) {
	size := func(extra int) ([]byte, error) {
		s := impactSnapshot(t, baseRevision, nil, impactVariant("a", productionVariant, "", strings.Repeat("a", extra)))
		return s.encode()
	}
	small, err := size(1)
	if err != nil {
		t.Fatal(err)
	}
	extra := SnapshotLimit - len(small) + 1
	if data, err := size(extra); err != nil || len(data) != SnapshotLimit {
		t.Errorf("at the limit = %d bytes, %v", len(data), err)
	}
	if data, err := size(extra + 1); !errors.Is(err, errSnapshotLimit) || data != nil {
		t.Errorf("above the limit = %d bytes, %v", len(data), err)
	}
}

// sampleSnapshot has each variant and each kind of import.
func sampleSnapshot(t *testing.T) revisionSnapshot {
	t.Helper()
	lib := impactPackage("lib")
	site := func(i InspectionImport) InspectionImport {
		i.Line, i.Column = new(20), new(8)
		return i
	}
	lib.Files[0].Imports = []InspectionImport{
		site(InspectionImport{Path: "fmt", Kind: standardImportKind, Replacement: new("none")}),
		site(InspectionImport{Path: "example.org/x", Kind: "dependency", Module: new("example.org/x"), Replacement: new("local")}),
		site(InspectionImport{Path: "example.org/y", Kind: "dependency", Module: new("example.org/y"), Replacement: new("module")}),
		site(InspectionImport{Path: "example.org/z", Kind: "dependency", Module: new("example.org/z"), Replacement: new("none")}),
		site(InspectionImport{Path: "unknown", Kind: unknownImportKind}),
	}
	return impactSnapshot(t, baseRevision, map[string]string{"app": "app", "lib": "lib"},
		lib, impactPackage("app", "lib"), impactVariant("lib", internalVariant, "lib", "lib/lib_test.go"),
		impactTest("lib", "app", "lib"), impactVariant("app", recompiledVariant, "lib", "app/app.go", "lib"))
}

func checkMalformed(t *testing.T, name string, data []byte) {
	t.Helper()
	s, err := parseSnapshot(headSide, data)
	if !errors.Is(err, ComparisonError("head report is malformed; write it again with starchart inspect -snapshot REVISION")) || !cmp.Equal(s, revisionSnapshot{}) {
		t.Errorf("%s = %+v, %v", name, s, err)
	}
}

func TestSnapshotAccepts(t *testing.T) {
	for name, s := range map[string]revisionSnapshot{"sample": sampleSnapshot(t), "empty": impactSnapshot(t, baseRevision, nil)} {
		got, err := parseSnapshot(baseSide, encodeReport(t, s))
		if diff := cmp.Diff(s, got); err != nil || diff != "" {
			t.Errorf("%s = %v, %s", name, err, diff)
		}
	}
	cgo := impactSnapshot(t, baseRevision, nil, impactPackage("a"))
	cgo.Scope.Cgo = new(true)
	cgo.Packages[0].Files[0].Imports = []InspectionImport{{Path: "C", Kind: cgoImportKind, Replacement: new("none"), Line: new(3), Column: new(8)}}
	if _, err := parseSnapshot(baseSide, encodeReport(t, cgo)); err != nil {
		t.Errorf("cgo = %v", err)
	}
	for setting, clearSetting := range unknownSettings() {
		s := impactSnapshot(t, baseRevision, nil, impactPackage("a"))
		clearSetting(&s.Scope)
		s.Gaps = []string{setting}
		if _, err := parseSnapshot(baseSide, encodeReport(t, s)); err != nil {
			t.Errorf("unknown %s = %v", setting, err)
		}
	}
}

func TestSnapshotVersion(t *testing.T) {
	want := ComparisonError("base report is incompatible: not snapshot report version 2")
	for name, change := range map[string]func(*revisionSnapshot){
		"query": func(s *revisionSnapshot) { s.Query = "suggest" }, "version": func(s *revisionSnapshot) { s.Version = "1" },
	} {
		s := sampleSnapshot(t)
		change(&s)
		if _, err := parseSnapshot(baseSide, encodeReport(t, s)); !errors.Is(err, want) {
			t.Errorf("%s = %v", name, err)
		}
	}
	if _, err := parseSnapshot(baseSide, []byte("null\n")); !errors.Is(err, want) {
		t.Errorf("null = %v", err)
	}
}

func TestSnapshotRejectsChangedText(t *testing.T) {
	valid := string(encodeReport(t, sampleSnapshot(t)))
	for name, text := range map[string]string{
		"empty": "", "short": valid[:len(valid)/2], "no line feed": strings.TrimSuffix(valid, "\n"), "second value": valid + "{}\n", "space": " " + valid,
		"extra field":      strings.Replace(valid, `"model":true`, `"model":true,"extra":1`, 1),
		"null gaps":        strings.Replace(valid, `"gaps":["module"]`, `"gaps":null`, 1),
		"null imports":     strings.Replace(valid, `"imports":[]`, `"imports":null`, 1),
		"absent field":     strings.Replace(valid, `"model":true,`, "", 1),
		"other type":       strings.Replace(valid, `"model":true`, `"model":1`, 1),
		"null packages":    strings.Replace(string(encodeReport(t, impactSnapshot(t, baseRevision, nil))), `"packages":[]`, `"packages":null`, 1),
		"null assignments": strings.Replace(string(encodeReport(t, impactSnapshot(t, baseRevision, nil))), `"assignments":[]`, `"assignments":null`, 1),
	} {
		if text == valid {
			t.Fatalf("%s: no change", name)
		}
		checkMalformed(t, name, []byte(text))
	}
}

// samplePackage gives the package with the variant in the sample.
func samplePackage(s *revisionSnapshot, name, variant string) *InspectionPackage {
	i := slices.IndexFunc(s.Packages, func(p InspectionPackage) bool { return p.Path == testModule+name && p.Variant == variant })
	return &s.Packages[i]
}

func sampleImport(s *revisionSnapshot, path string) *InspectionImport {
	imports := samplePackage(s, "lib", productionVariant).Files[0].Imports
	return &imports[slices.IndexFunc(imports, func(i InspectionImport) bool { return i.Path == path })]
}

func TestSnapshotRejectsChangedReport(t *testing.T) {
	production := func(change func(*InspectionPackage)) func(*revisionSnapshot) {
		return func(s *revisionSnapshot) { change(samplePackage(s, "app", productionVariant)) }
	}
	imported := func(path string, change func(*InspectionImport)) func(*revisionSnapshot) {
		return func(s *revisionSnapshot) { change(sampleImport(s, path)) }
	}
	appImport := func(change func(*InspectionImport)) func(*revisionSnapshot) {
		return production(func(p *InspectionPackage) { change(&p.Files[0].Imports[0]) })
	}
	for name, change := range map[string]func(*revisionSnapshot){
		"revision":         func(s *revisionSnapshot) { s.Revision = "abc" },
		"no tests":         func(s *revisionSnapshot) { s.Scope.Tests = false },
		"module":           func(s *revisionSnapshot) { s.Scope.Module = "../m" },
		"other module":     func(s *revisionSnapshot) { s.Scope.Module = "example.com/other" },
		"goVersion":        func(s *revisionSnapshot) { s.Scope.GoVersion = new("1.27") },
		"goos":             func(s *revisionSnapshot) { s.Scope.GOOS = new("plan10") },
		"target pair":      func(s *revisionSnapshot) { s.Scope.GOARCH = new("wasm") },
		"tag order":        func(s *revisionSnapshot) { s.Scope.Tags = []string{"b", "a"} },
		"false gap":        func(s *revisionSnapshot) { s.Gaps = []string{"goos", "module"} },
		"absent gap":       func(s *revisionSnapshot) { s.Gaps = []string{} },
		"package order":    func(s *revisionSnapshot) { slices.Reverse(s.Packages) },
		"repeated package": func(s *revisionSnapshot) { s.Packages = slices.Insert(s.Packages, 0, s.Packages[0]) },
		"absent target": func(s *revisionSnapshot) {
			s.Packages = slices.DeleteFunc(s.Packages, func(p InspectionPackage) bool { return p.Path == testModule+"lib" && p.Variant == productionVariant })
		},
		"assignment order":       func(s *revisionSnapshot) { slices.Reverse(s.Assignments) },
		"repeated assignment":    func(s *revisionSnapshot) { s.Assignments = append(s.Assignments, s.Assignments[1]) },
		"absent package":         func(s *revisionSnapshot) { s.Assignments[1].Package = testModule + "z" },
		"empty component":        func(s *revisionSnapshot) { s.Assignments[1].Component = "" },
		"owners without model":   func(s *revisionSnapshot) { s.Model = false },
		"package name":           production(func(p *InspectionPackage) { p.Name = "a b" }),
		"package path":           production(func(p *InspectionPackage) { p.Path = "../app" }),
		"foreign package":        production(func(p *InspectionPackage) { p.Path = "example.org/app" }),
		"variant":                production(func(p *InspectionPackage) { p.Variant = "private-marker" }),
		"production for a test":  production(func(p *InspectionPackage) { p.ForTest = new(testModule + "lib") }),
		"internal of production": production(func(p *InspectionPackage) { p.Variant = internalVariant }),
		"no files":               production(func(p *InspectionPackage) { p.Files = []InspectionFile{} }),
		"null file":              production(func(p *InspectionPackage) { p.Files[0].Path = nil }),
		"parent file":            production(func(p *InspectionPackage) { p.Files[0].Path = new("../app.go") }),
		"root file":              production(func(p *InspectionPackage) { p.Files[0].Path = new(".") }),
		"internal path":          func(s *revisionSnapshot) { samplePackage(s, "lib", internalVariant).ForTest = new(testModule + "app") },
		"external path": func(s *revisionSnapshot) {
			samplePackage(s, "lib_test", externalVariant).Path = testModule + "lib_text"
		},
		"recompiled path": func(s *revisionSnapshot) {
			samplePackage(s, "app", recompiledVariant).ForTest = new(testModule + "app")
		},
		"foreign test":           func(s *revisionSnapshot) { samplePackage(s, "app", recompiledVariant).ForTest = new("example.org/lib") },
		"null line":              appImport(func(i *InspectionImport) { i.Line = nil }),
		"null column":            appImport(func(i *InspectionImport) { i.Column = nil }),
		"zero line":              appImport(func(i *InspectionImport) { i.Line = new(0) }),
		"zero column":            appImport(func(i *InspectionImport) { i.Column = new(0) }),
		"unknown kind":           appImport(func(i *InspectionImport) { i.Kind = "private-marker" }),
		"main module":            appImport(func(i *InspectionImport) { i.Module = new("example.org/m") }),
		"main without module":    appImport(func(i *InspectionImport) { i.Module = nil }),
		"main replacement":       appImport(func(i *InspectionImport) { i.Replacement = new("local") }),
		"hidden as dependency":   appImport(func(i *InspectionImport) { i.Kind, i.Module = "dependency", new("example.org/x") }),
		"hidden as standard":     appImport(func(i *InspectionImport) { i.Kind, i.Module = standardImportKind, nil }),
		"standard module":        imported("fmt", func(i *InspectionImport) { i.Module = new("std") }),
		"standard replacement":   imported("fmt", func(i *InspectionImport) { i.Replacement = nil }),
		"import path":            imported("fmt", func(i *InspectionImport) { i.Path = "../fmt" }),
		"dependency module":      imported("example.org/x", func(i *InspectionImport) { i.Module = new("example.com/m") }),
		"dependency null":        imported("example.org/x", func(i *InspectionImport) { i.Module = nil }),
		"dependency bad module":  imported("example.org/x", func(i *InspectionImport) { i.Module = new("..") }),
		"dependency replacement": imported("example.org/x", func(i *InspectionImport) { i.Replacement = new("other") }),
		"dependency no value":    imported("example.org/x", func(i *InspectionImport) { i.Replacement = nil }),
		"unknown module":         imported("unknown", func(i *InspectionImport) { i.Module = new("x") }),
		"unknown replacement":    imported("unknown", func(i *InspectionImport) { i.Replacement = new("none") }),
		"cgo path":               imported("fmt", func(i *InspectionImport) { i.Kind = cgoImportKind }),
	} {
		s := sampleSnapshot(t)
		change(&s)
		checkMalformed(t, name, encodeReport(t, s))
	}
}

func FuzzParseSnapshot(f *testing.F) {
	valid := `{"query":"snapshot","version":"2","revision":"` + baseRevision + `","scope":{"module":"m","goVersion":null,"goos":null,"goarch":null,"tags":null,"cgo":null,"tests":true},"gaps":["cgo","goVersion","goarch","goos","tags"],"model":false,"assignments":[],"packages":[{"path":"m","name":"m","variant":"production","forTest":null,"files":[{"path":"m.go","imports":[]}]}],"declarations":[],"interfaceUses":[]}` + "\n"
	if _, err := parseSnapshot(baseSide, []byte(valid)); err != nil {
		f.Fatal(err)
	}
	declarations := strings.Replace(valid, `"declarations":[],"interfaceUses":[]`, `"declarations":[`+
		`{"package":"m","kind":"type","receiver":null,"name":"T","signature":null,"typeParameters":[],"parameters":[],"results":[],"site":{"file":"m.go","line":3,"column":6},"uses":[]},`+
		`{"package":"m","kind":"method","receiver":"T","name":"M","signature":"func()","typeParameters":[],"parameters":[],"results":[],"site":{"file":"m.go","line":5,"column":10},"uses":[{"file":"m.go","use":"call","sites":[[7,3]]}]}],`+
		`"interfaceUses":[{"name":"M","parameters":0,"results":0,"uses":[{"file":"m.go","use":"dynamic-call","sites":[[9,3]]}]}]`, 1)
	if _, err := parseSnapshot(baseSide, []byte(declarations)); err != nil {
		f.Fatal(err)
	}
	for _, seed := range []string{valid, declarations, "", "null", "{}", strings.Replace(valid, `"m.go"`, "null", 1), strings.Replace(valid, `[{"path":"m.go","imports":[]}]`, "null", 1)} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := parseSnapshot(baseSide, data)
		if err != nil {
			if _, ok := errors.AsType[ComparisonError](err); !ok {
				t.Fatalf("unexpected category: %v", err)
			}
			return
		}
		var decoded any
		if err := json.Unmarshal(data, &decoded); err != nil || string(encodeReport(t, s)) != string(data) {
			t.Fatalf("accepted text that is not canonical: %q", data)
		}
		proposeAll(t, data, s)
	})
}

// proposeAll selects each package and declaration of a valid snapshot.
func proposeAll(t *testing.T, data []byte, s revisionSnapshot) {
	t.Helper()
	for _, p := range s.Packages {
		if _, err := ProposeImpact(t.Context(), data, ownedPackage(p)); err != nil {
			t.Fatalf("valid snapshot: %v", err)
		}
	}
	for _, d := range s.Declarations {
		key := d.key()
		selector := Selector{candidates: [2]selectorCandidate{{key.pkg, key.receiver, key.name}}}
		if _, err := ProposeDeclarationImpact(t.Context(), data, selector); err != nil {
			t.Fatalf("valid declaration: %v", err)
		}
	}
}
