package code

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func compareReports(t *testing.T, base, current ComponentInspection) ComponentComparison {
	t.Helper()
	r, err := compareComponentReports(t.Context(), base, current)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func wantDiff(t *testing.T, name string, want, got any) {
	t.Helper()
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s: %s", name, diff)
	}
}

func testImport(from, to string, line int) ComponentImport {
	return ComponentImport{From: testModule + from, To: testModule + to, Sites: componentSites(from+".go", [2]int{line, 8})}
}

func testEdge(from, to string, imports ...ComponentImport) ComponentEdge {
	return ComponentEdge{From: from, To: to, Imports: imports}
}

func noNeighbors() NeighborChanges { return NeighborChanges{Added: []string{}, Removed: []string{}} }

func TestCompareComponents(t *testing.T) {
	owners := map[string]string{"a": "a", "b": "b", "c": "c", "d": "d"}
	base := completeReport(owners, []string{"idle"}, "a>b", "b>c", "a>c")
	// A new b>a edge closes a cycle. The a>c edge is absent, and a>b has one more site.
	current := completeReport(owners, []string{"idle"}, "a>b", "b>c", "b>a", "a>b")
	got := compareReports(t, base, current)
	want := ComponentComparison{
		Query: "component-comparison", Version: "1", Scope: current.Scope, Gaps: []string{}, TestSupport: current.TestSupport,
		Packages: PackageChanges{Added: []ComponentAssignment{}, Removed: []ComponentAssignment{}, Reassigned: []ComponentReassignment{}},
		Imports:  ImportChanges{Added: []ComponentImport{testImport("b", "a", 3)}, Removed: []ComponentImport{testImport("a", "c", 3)}},
		Edges: EdgeChanges{
			Added: []ExplainedEdge{{
				Edge: testEdge("b", "a", testImport("b", "a", 3)),
				ReturnPath: []ComponentEdge{testEdge("a", "b", ComponentImport{
					From: testModule + "a", To: testModule + "b", Sites: componentSites("a.go", [2]int{1, 8}, [2]int{4, 8}),
				})},
			}},
			Removed: []ComponentEdge{testEdge("a", "c", testImport("a", "c", 3))},
		},
		Components: []ComponentChange{
			{
				ID: "a", Base: &ComponentCount{0, 2}, Current: &ComponentCount{1, 1}, Trend: &ComponentCount{1, -1},
				Incoming: NeighborChanges{[]string{"b"}, []string{}}, Outgoing: NeighborChanges{[]string{}, []string{"c"}},
			},
			{
				ID: "b", Base: &ComponentCount{1, 1}, Current: &ComponentCount{1, 2}, Trend: &ComponentCount{0, 1},
				Incoming: noNeighbors(), Outgoing: NeighborChanges{[]string{"a"}, []string{}},
			},
			{
				ID: "c", Base: &ComponentCount{2, 0}, Current: &ComponentCount{1, 0}, Trend: &ComponentCount{-1, 0},
				Incoming: NeighborChanges{[]string{}, []string{"a"}}, Outgoing: noNeighbors(),
			},
		},
	}
	wantDiff(t, "comparison", want, got)

	same := compareReports(t, base, base)
	if len(same.Imports.Added)+len(same.Imports.Removed)+len(same.Edges.Added)+len(same.Edges.Removed)+len(same.Components) != 0 || same.Components == nil {
		t.Errorf("equal reports = %+v", same)
	}
}

func TestCompareOwnershipOnly(t *testing.T) {
	ids := []string{"a", "b", "c", "d", "e"}
	imports := []string{"a>shared", "a/x>a", "a/x>shared", "c>shared", "shared>d", "e>d"}
	owners := map[string]string{"a": "a", "a/x": "a", "shared": "a", "b": "b", "c": "c", "d": "d", "e": "e"}
	base := completeReport(owners, ids, imports...)
	owners["shared"] = "b"
	got := compareReports(t, base, completeReport(owners, ids, imports...))
	wantDiff(t, "imports", ImportChanges{Added: []ComponentImport{}, Removed: []ComponentImport{}}, got.Imports)
	wantDiff(t, "reassigned", []ComponentReassignment{{testModule + "shared", "a", "b"}}, got.Packages.Reassigned)

	// Component e has no import from or to the package, so its counts stay comparable.
	var affected []string
	for _, row := range got.Components {
		affected = append(affected, row.ID)
		if !row.OwnershipChanged || row.Trend != nil || row.Base == nil || row.Current == nil {
			t.Errorf("affected component = %+v", row)
		}
	}
	wantDiff(t, "affected components", []string{"a", "b", "c", "d"}, affected)
	var edges []string
	for _, e := range got.Edges.Added {
		edges = append(edges, e.Edge.From+">"+e.Edge.To)
	}
	wantDiff(t, "new edges", []string{"a>b", "b>d", "c>b"}, edges)
}

func TestCompareOwnershipAndImport(t *testing.T) {
	ids := []string{"a", "b", "e", "f"}
	base := completeReport(map[string]string{"a": "a", "shared": "a", "b": "b", "e": "e", "f": "f"}, ids, "a>shared")
	current := completeReport(map[string]string{"a": "a", "shared": "b", "b": "b", "e": "e", "f": "f"}, ids, "a>shared", "e>f")
	got := compareReports(t, base, current)
	wantDiff(t, "new imports", []ComponentImport{testImport("e", "f", 2)}, got.Imports.Added)
	trends := map[string]*ComponentCount{}
	for _, row := range got.Components {
		trends[row.ID] = row.Trend
	}
	wantDiff(t, "trends", map[string]*ComponentCount{"a": nil, "b": nil, "e": {0, 1}, "f": {1, 0}}, trends)
}

func TestCompareComponentIDs(t *testing.T) {
	base := completeReport(map[string]string{"a": "a", "b": "old", "gone": "a"}, nil, "a>b")
	current := completeReport(map[string]string{"a": "a", "b": "new", "fresh": "a"}, nil, "a>b")
	got := compareReports(t, base, current)
	wantDiff(t, "packages", PackageChanges{
		Added:      []ComponentAssignment{{testModule + "fresh", "a"}},
		Removed:    []ComponentAssignment{{testModule + "gone", "a"}},
		Reassigned: []ComponentReassignment{{testModule + "b", "old", "new"}},
	}, got.Packages)
	wantDiff(t, "components", []ComponentChange{
		{ID: "a", Base: &ComponentCount{0, 1}, Current: &ComponentCount{0, 1}, OwnershipChanged: true, Incoming: noNeighbors(), Outgoing: NeighborChanges{[]string{"new"}, []string{"old"}}},
		{ID: "new", Current: &ComponentCount{1, 0}, OwnershipChanged: true, Incoming: NeighborChanges{[]string{"a"}, []string{}}, Outgoing: noNeighbors()},
		{ID: "old", Base: &ComponentCount{1, 0}, OwnershipChanged: true, Incoming: NeighborChanges{[]string{}, []string{"a"}}, Outgoing: noNeighbors()},
	}, got.Components)

	// Added and removed packages do not withhold a trend, but an absent component has none.
	got = compareReports(t, completeReport(map[string]string{"a": "a"}, nil), completeReport(map[string]string{"a": "a", "b": "b"}, nil, "a>b"))
	wantDiff(t, "added package", []ComponentChange{
		{ID: "a", Base: &ComponentCount{}, Current: &ComponentCount{0, 1}, Trend: &ComponentCount{0, 1}, Incoming: noNeighbors(), Outgoing: NeighborChanges{[]string{"b"}, []string{}}},
		{ID: "b", Current: &ComponentCount{1, 0}, Incoming: NeighborChanges{[]string{"a"}, []string{}}, Outgoing: noNeighbors()},
	}, got.Components)
}

func TestComponentReturnPath(t *testing.T) {
	owners := map[string]string{"a": "a", "b": "b", "c": "c", "d": "d", "e": "e"}
	// Two paths of equal length lead from b back to a. The path through c comes first.
	for _, imports := range [][]string{
		{"a>b", "b>c", "c>a", "b>d", "d>a", "b>e"},
		{"b>e", "d>a", "b>d", "c>a", "b>c", "a>b"},
	} {
		r := completeReport(owners, nil, imports...)
		explained, err := explainEdges(t.Context(), r.Edges, r.Edges)
		if err != nil {
			t.Fatal(err)
		}
		paths := map[string]string{}
		for _, e := range explained {
			var path strings.Builder
			for _, step := range e.ReturnPath {
				path.WriteString(step.From + ">" + step.To + " ")
				if len(step.Imports) != 1 || len(step.Imports[0].Sites) != 1 {
					t.Errorf("step without its site = %+v", step)
				}
			}
			paths[e.Edge.From+">"+e.Edge.To] = path.String()
		}
		wantDiff(t, "return paths", map[string]string{
			"a>b": "b>c c>a ", "b>c": "c>a a>b ", "c>a": "a>b b>c ", "b>d": "d>a a>b ", "d>a": "a>b b>d ", "b>e": "",
		}, paths)
	}
}

func TestExplainComponentEdge(t *testing.T) {
	dir, m := componentFixture(t), componentModel()
	_, _, edges := wantComponents()
	r, err := ExplainComponentEdge(t.Context(), dir, m, "a", "b")
	if err != nil {
		t.Fatal(err)
	}
	wantDiff(t, "edge", ExplainedEdge{Edge: edges[0], ReturnPath: []ComponentEdge{edges[2]}}, ExplainedEdge{Edge: r.Edge, ReturnPath: r.ReturnPath})
	wantDiff(t, "header", []string{"component-edge", "1"}, []string{r.Query, r.Version})
	// Host settings leave gaps, and this query permits them.
	wantDiff(t, "gaps", []string{"goarch", "goos"}, r.Gaps)
	r, err = ExplainComponentEdge(t.Context(), dir, m, "a", "c")
	if err != nil || r.ReturnPath == nil || len(r.ReturnPath) != 0 {
		t.Errorf("edge without a cycle = %+v, %v", r, err)
	}
	// Component a has internal imports, which are not a dependency on itself.
	for _, pair := range []componentPair{{"a", "a"}, {"c", "a"}} {
		if _, err := ExplainComponentEdge(t.Context(), dir, m, pair.from, pair.to); !errors.Is(err, ErrComponentEdge) {
			t.Errorf("absent edge %v = %v", pair, err)
		}
	}
	// The directory does not exist, so the ID check precedes the load.
	for _, pair := range []componentPair{{"x", "a"}, {"a", "x"}} {
		if _, err := ExplainComponentEdge(t.Context(), "/no/such/dir", m, pair.from, pair.to); !errors.Is(err, ErrComponentUnknown) {
			t.Errorf("unknown component %v = %v", pair, err)
		}
	}
	if _, err := ExplainComponentEdge(t.Context(), "/no/such/dir", m, "a", "b"); !errors.Is(err, ErrInspectionRoot) {
		t.Errorf("load error = %v", err)
	}
}

func TestCompareCurrentBuild(t *testing.T) {
	dir, m := componentFixture(t), componentModel()
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	current, err := InspectComponents(t.Context(), dir, m, "")
	if err != nil {
		t.Fatal(err)
	}
	data := encodeReport(t, current)
	r, err := CompareComponents(t.Context(), dir, m, data)
	if err != nil || len(r.Components) != 0 || r.Query != "component-comparison" {
		t.Errorf("equal builds = %+v, %v", r, err)
	}
	// The base check precedes the load.
	if _, err := CompareComponents(t.Context(), "/no/such/dir", m, data[1:]); !errors.Is(err, ErrBaseMalformed) {
		t.Errorf("malformed base = %v", err)
	}
	if _, err := CompareComponents(t.Context(), "/no/such/dir", m, data); !errors.Is(err, ErrInspectionRoot) {
		t.Errorf("load error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := compareComponentReports(ctx, completeReport(map[string]string{"a": "a", "b": "b"}, nil), completeReport(map[string]string{"a": "a", "b": "b"}, nil, "a>b")); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled search = %v", err)
	}
}
