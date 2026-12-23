package code

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

func componentModel() *model.Model {
	return &model.Model{
		Module:      "example.com/m",
		TestSupport: []string{"example.com/m/testkit/...", "example.com/m/kit"},
		Components: []model.Component{
			{ID: "e", Packages: []string{"example.com/m/e"}},
			{ID: "d", Packages: []string{"example.com/m/d"}},
			{ID: "c", Packages: []string{"example.com/m/c"}},
			{ID: "b", Packages: []string{"example.com/m/b/..."}},
			{ID: "a", Packages: []string{"example.com/m/a/..."}},
		},
	}
}

func componentFixture(t *testing.T) string {
	t.Helper()
	return inspectFixture(t, map[string]string{
		"go.mod":       "module example.com/m\n\ngo 1.27.0\n",
		"a/a.go":       "package a\nimport ( _ \"example.com/m/b\"; _ \"example.com/m/b\"; _ \"fmt\"; _ \"example.com/m/a/x\" )\n",
		"a/a2.go":      "package a\nimport _ \"example.com/m/b\"\n",
		"a/a_test.go":  "package a\nimport _ \"example.com/m/d\"\nvar _ = missing\n",
		"a/x/x.go":     "package x\nimport _ \"example.com/m/b\"\nimport _ \"example.com/m/c\"\n",
		"a/z/z.go":     "package z\n",
		"b/b.go":       "package b\nimport _ \"example.com/m/c\"\nimport _ \"example.com/m/testkit\"\n",
		"b/y/y.go":     "package y\nimport _ \"example.com/m/a/z\"\n",
		"c/c.go":       "package c\n",
		"d/d.go":       "package d\n",
		"testkit/t.go": "package testkit\nimport _ \"example.com/m/d\"\n",
	})
}

func componentSites(file string, positions ...[2]int) []InspectionSite {
	var sites []InspectionSite
	for _, p := range positions {
		sites = append(sites, InspectionSite{File: file, Line: p[0], Column: p[1]})
	}
	return sites
}

// wantComponents is the hand-counted result of componentFixture.
func wantComponents() ([]ComponentAssignment, []ComponentCoupling, []ComponentEdge) {
	const m = "example.com/m/"
	assignments := []ComponentAssignment{
		{m + "a", "a"}, {m + "a/x", "a"}, {m + "a/z", "a"}, {m + "b", "b"}, {m + "b/y", "b"}, {m + "c", "c"}, {m + "d", "d"},
	}
	rows := []ComponentCoupling{
		{ID: "a", Incoming: 1, Outgoing: 2, IncomingFrom: []string{"b"}, OutgoingTo: []string{"b", "c"}},
		{ID: "b", Incoming: 1, Outgoing: 2, IncomingFrom: []string{"a"}, OutgoingTo: []string{"a", "c"}},
		{ID: "c", Incoming: 2, Outgoing: 0, IncomingFrom: []string{"a", "b"}, OutgoingTo: []string{}},
		{ID: "d", IncomingFrom: []string{}, OutgoingTo: []string{}},
		{ID: "e", IncomingFrom: []string{}, OutgoingTo: []string{}},
	}
	edges := []ComponentEdge{
		{From: "a", To: "b", Imports: []ComponentImport{
			{From: m + "a", To: m + "b", Sites: append(componentSites("a/a.go", [2]int{2, 12}, [2]int{2, 33}), componentSites("a/a2.go", [2]int{2, 10})...)},
			{From: m + "a/x", To: m + "b", Sites: componentSites("a/x/x.go", [2]int{2, 10})},
		}},
		{From: "a", To: "c", Imports: []ComponentImport{{From: m + "a/x", To: m + "c", Sites: componentSites("a/x/x.go", [2]int{3, 10})}}},
		{From: "b", To: "a", Imports: []ComponentImport{{From: m + "b/y", To: m + "a/z", Sites: componentSites("b/y/y.go", [2]int{2, 10})}}},
		{From: "b", To: "c", Imports: []ComponentImport{{From: m + "b", To: m + "c", Sites: componentSites("b/b.go", [2]int{2, 10})}}},
	}
	return assignments, rows, edges
}

// wantInternal is the hand-counted list of imports within one component of componentFixture.
func wantInternal() []ComponentEdge {
	const m = "example.com/m/"
	return []ComponentEdge{{From: "a", To: "a", Imports: []ComponentImport{{From: m + "a", To: m + "a/x", Sites: componentSites("a/a.go", [2]int{2, 63})}}}}
}

func TestComponentMeasurement(t *testing.T) {
	dir, m := componentFixture(t), componentModel()
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	assignments, rows, edges := wantComponents()
	r, err := InspectComponents(t.Context(), dir, m, "")
	if err != nil {
		t.Fatal(err)
	}
	want := ComponentInspection{
		Query: "components", Version: "2",
		Scope:       InspectionScope{Module: "example.com/m", GoVersion: new(runtime.Version()), GOOS: new("linux"), GOARCH: new("amd64"), Tags: []string{}, Cgo: new(false)},
		Gaps:        []string{},
		TestSupport: []string{"example.com/m/kit", "example.com/m/testkit/..."},
		Assignments: assignments, Components: rows, Edges: edges, Internal: wantInternal(),
	}
	if diff := cmp.Diff(want, r); diff != "" {
		t.Error(diff)
	}
	if diff := cmp.Diff(componentModel(), m); diff != "" {
		t.Errorf("measurement changed the model: %s", diff)
	}

	// The filter keeps the full counts, the edges in both directions and every assignment.
	want.Component = new("b")
	want.Components = rows[1:2]
	want.Edges = []ComponentEdge{edges[0], edges[2], edges[3]}
	want.Internal = []ComponentEdge{}
	r, err = InspectComponents(t.Context(), dir, m, "b")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, r); diff != "" {
		t.Error(diff)
	}
	r, err = InspectComponents(t.Context(), dir, m, "d")
	if err != nil || len(r.Edges) != 0 || r.Edges == nil || len(r.Components) != 1 || r.Components[0].Incoming+r.Components[0].Outgoing != 0 {
		t.Errorf("isolated component = %+v, %v", r, err)
	}
}

func componentInventory(imports ...InspectionImport) Inspection {
	return Inspection{Scope: InspectionScope{Module: "example.com/m"}, Gaps: []string{"goVersion", "tags"}, Packages: []InspectionPackage{
		{Path: "example.com/m/a", Files: []InspectionFile{{Path: new("a.go"), Imports: imports}}},
		{Path: "example.com/m/b"},
	}}
}

func componentImport(path, kind string) InspectionImport {
	return InspectionImport{Path: path, Kind: kind, Line: new(2), Column: new(8)}
}

func TestComponentEvidence(t *testing.T) {
	noLine, noColumn := componentImport("example.com/m/b", "main"), componentImport("example.com/m/b", "main")
	noLine.Line, noColumn.Column = nil, nil
	noFile := componentInventory(componentImport("example.com/m/b", "main"))
	noFile.Packages[0].Files[0].Path = nil
	noOwner := componentInventory()
	noOwner.Packages = append(noOwner.Packages, InspectionPackage{Path: "example.com/m/other"})
	foreign := componentInventory()
	foreign.Scope.Module = "example.com/other"
	for name, tc := range map[string]struct {
		inventory Inspection
		want      error
	}{
		"missing owner":  {noOwner, ErrComponentNoOwner},
		"foreign module": {foreign, ErrComponentModule},
		"unknown import": {componentInventory(componentImport("example.com/x", "unknown")), ErrInspectionIncomplete},
		"absent target":  {componentInventory(componentImport("example.com/m/c", "main")), ErrInspectionIncomplete},
		"missing file":   {noFile, ErrInspectionIncomplete},
		"missing line":   {componentInventory(noLine), ErrInspectionIncomplete},
		"missing column": {componentInventory(noColumn), ErrInspectionIncomplete},
	} {
		// Component d is outside the incomplete evidence, but the filter cannot hide it.
		for _, id := range []string{"", "d"} {
			r, err := measureComponents(t.Context(), tc.inventory, componentModel(), id)
			if !errors.Is(err, tc.want) || r.Query != "" {
				t.Errorf("%s with filter %q = %+v, %v; want %v", name, id, r, err, tc.want)
			}
		}
	}
}

func TestComponentExcludedImports(t *testing.T) {
	r, err := measureComponents(t.Context(), componentInventory(
		componentImport("fmt", "standard"), componentImport("example.com/x", "dependency"), componentImport("C", "cgo"),
		componentImport("example.com/m/testkit/sub", "main"),
	), componentModel(), "")
	if err != nil || r.Query != "components" || len(r.Edges) != 0 {
		t.Fatalf("excluded imports = %+v, %v", r, err)
	}
	// Two records of one physical site are one site.
	b := componentImport("example.com/m/b", "main")
	r, err = measureComponents(t.Context(), componentInventory(b, b), componentModel(), "")
	if err != nil || len(r.Edges) != 1 || len(r.Edges[0].Imports) != 1 || len(r.Edges[0].Imports[0].Sites) != 1 {
		t.Fatalf("duplicate site = %+v, %v", r, err)
	}
	m := componentModel()
	m.TestSupport = nil
	if r, err = measureComponents(t.Context(), componentInventory(), m, ""); err != nil || r.TestSupport == nil {
		t.Fatalf("absent test support = %+v, %v", r, err)
	}
}

func TestComponentSelection(t *testing.T) {
	// The directory does not exist, so each error precedes the load.
	if _, err := InspectComponents(t.Context(), "/no/such/dir", componentModel(), "x"); !errors.Is(err, ErrComponentUnknown) {
		t.Errorf("unknown component = %v", err)
	}
	if _, err := InspectComponents(t.Context(), "/no/such/dir", &model.Model{}, ""); !errors.Is(err, ErrComponentsEmpty) {
		t.Errorf("no components = %v", err)
	}
	if _, err := InspectComponents(t.Context(), "/no/such/dir", componentModel(), "a"); !errors.Is(err, ErrInspectionRoot) {
		t.Errorf("load error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := measureComponents(ctx, componentInventory(), componentModel(), ""); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled measurement = %v", err)
	}
}

func TestComponentOrder(t *testing.T) {
	r := componentInventory(componentImport("example.com/m/b", "main"), componentImport("example.com/m/b", "main"))
	r.Packages[0].Files[0].Imports[0].Line = new(10)
	r.Packages[1].Files = []InspectionFile{{Path: new("b.go"), Imports: []InspectionImport{componentImport("example.com/m/a", "main")}}}
	want, err := measureComponents(t.Context(), r, componentModel(), "")
	if err != nil || len(want.Edges) != 2 {
		t.Fatalf("measurement = %+v, %v", want, err)
	}
	if sites := want.Edges[0].Imports[0].Sites; len(sites) != 2 || sites[0].Line != 2 || sites[1].Line != 10 {
		t.Errorf("sites = %+v", sites)
	}
	slices.Reverse(r.Packages)
	got, err := measureComponents(t.Context(), r, componentModel(), "")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Error(diff)
	}
}
