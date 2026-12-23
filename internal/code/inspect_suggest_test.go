package code

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

const suggestModule = "example.com/m"

func suggestInventory(paths ...string) Inspection {
	r := Inspection{Version: "1", Scope: InspectionScope{Module: suggestModule}, Gaps: []string{}, Packages: []InspectionPackage{}}
	for _, p := range paths {
		r.Packages = append(r.Packages, InspectionPackage{Path: p, Variant: "production", Files: []InspectionFile{}})
	}
	return r
}

func suggestPackages(rels ...string) []string {
	paths := make([]string, len(rels))
	for i, rel := range rels {
		paths[i] = suggestModule + "/" + rel
	}
	return paths
}

func suggest(t *testing.T, r Inspection, m *model.Model) OwnershipInspection {
	t.Helper()
	got, err := suggestOwners(t.Context(), r, m)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func suggestModel(components ...model.Component) *model.Model {
	return &model.Model{Module: suggestModule, Layers: []model.Layer{{ID: "core", Directory: "internal/core"}}, Components: components}
}

func TestInspectSuggestGroups(t *testing.T) {
	r := suggestInventory(suggestPackages("internal/d", "apix", "api/v2/x", "internal/a/b/c", "api", "internal/a", "cmd/tool", "api/v2")...)
	got := suggest(t, r, nil)
	want := []OwnershipCandidate{
		{Directory: "api", Packages: suggestPackages("api", "api/v2", "api/v2/x"), Reason: "first-directory"},
		{Directory: "apix", Packages: suggestPackages("apix"), Reason: "first-directory"},
		{Directory: "cmd/tool", Packages: suggestPackages("cmd/tool"), Reason: "second-directory"},
		{Directory: "internal/a", Packages: suggestPackages("internal/a", "internal/a/b/c"), Reason: "second-directory"},
		{Directory: "internal/d", Packages: suggestPackages("internal/d"), Reason: "second-directory"},
	}
	if diff := cmp.Diff(want, got.Candidates); diff != "" {
		t.Fatal(diff)
	}
	if got.Query != "suggest" || got.Version != "1" || got.Model || len(got.Assignments) != 0 || len(got.OwnershipGaps) != 0 || len(got.Unresolved) != 0 {
		t.Fatalf("report = %+v", got)
	}
}

func TestInspectSuggestParentOverlap(t *testing.T) {
	for _, parent := range []string{"cmd", "internal"} {
		paths := suggestPackages(parent, parent+"/a", parent+"/v2/x")
		got := suggest(t, suggestInventory(paths...), nil)
		want := []OwnershipCandidate{{Directory: parent, Packages: paths, Reason: "parent-package"}}
		if diff := cmp.Diff(want, got.Candidates); diff != "" {
			t.Fatal(diff)
		}
		if len(got.Unresolved) != 0 {
			t.Fatalf("unresolved = %+v", got.Unresolved)
		}
	}
}

func TestInspectSuggestInvalidDirectory(t *testing.T) {
	r := suggestInventory(suggestPackages("Upper/x", "api/a+b", "api/ok", "internal/v2/x", "real_test")...)
	got := suggest(t, r, nil)
	want := []UnresolvedPackage{
		{Path: suggestModule + "/Upper/x", Directory: new("Upper"), Reason: "invalid-directory"},
		{Path: suggestModule + "/api/a+b", Directory: new("api"), Reason: "invalid-package"},
		{Path: suggestModule + "/internal/v2/x", Directory: new("internal/v2"), Reason: "invalid-directory"},
		{Path: suggestModule + "/real_test", Directory: new("real_test"), Reason: "invalid-directory"},
	}
	if diff := cmp.Diff(want, got.Unresolved); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff([]OwnershipCandidate{{Directory: "api", Packages: suggestPackages("api/ok"), Reason: "first-directory"}}, got.Candidates); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectSuggestRootPackage(t *testing.T) {
	r := suggestInventory(suggestModule, suggestModule+"/internal/core")
	owner := model.Component{ID: "core", Packages: []string{suggestModule + "/internal/core"}}
	for _, m := range []*model.Model{nil, suggestModel(owner)} {
		got := suggest(t, r, m)
		if diff := cmp.Diff([]UnresolvedPackage{{Path: suggestModule, Reason: "root-package"}}, got.Unresolved); diff != "" {
			t.Fatal(diff)
		}
		if len(got.OwnershipGaps) != 0 {
			t.Fatalf("gaps = %+v", got.OwnershipGaps)
		}
	}
}

func TestInspectSuggestEmpty(t *testing.T) {
	data, err := json.Marshal(suggest(t, suggestInventory(), nil))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"query":"suggest","version":"1","scope":{"module":"example.com/m","goVersion":null,"goos":null,"goarch":null,"tags":null,"cgo":null,"tests":false},"gaps":[],"model":false,"assignments":[],"ownershipGaps":[],"candidates":[],"unresolved":[],"packages":[]}`
	if string(data) != want {
		t.Fatalf("empty = %s", data)
	}
}

func TestInspectSuggestPartialModel(t *testing.T) {
	m := suggestModel(
		model.Component{ID: "exact", Packages: suggestPackages("internal/core/one")},
		model.Component{ID: "tree", Packages: suggestPackages("internal/core/sub/...")},
	)
	r := suggestInventory(suggestPackages("internal/core", "internal/core/one", "internal/core/one/child", "internal/core/sub", "internal/core/sub/x", "internal/corex", "lib")...)
	got := suggest(t, r, m)
	if diff := cmp.Diff([]OwnershipAssignment{
		{Path: suggestModule + "/internal/core/one", Layer: "core", Component: "exact"},
		{Path: suggestModule + "/internal/core/sub", Layer: "core", Component: "tree"},
		{Path: suggestModule + "/internal/core/sub/x", Layer: "core", Component: "tree"},
	}, got.Assignments); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff([]OwnershipGap{
		{Path: suggestModule + "/internal/core", Layer: new("core"), Reason: "missing-component"},
		{Path: suggestModule + "/internal/core/one/child", Layer: new("core"), Reason: "missing-component"},
		{Path: suggestModule + "/internal/corex", Reason: "missing-layer"},
		{Path: suggestModule + "/lib", Reason: "missing-layer"},
	}, got.OwnershipGaps); diff != "" {
		t.Fatal(diff)
	}
	if diff := cmp.Diff([]OwnershipCandidate{
		{Directory: "internal/core", Layer: new("core"), Packages: suggestPackages("internal/core", "internal/core/one/child"), Reason: "missing-component"},
		{Directory: "internal/corex", Packages: suggestPackages("internal/corex"), Reason: "second-directory"},
		{Directory: "lib", Packages: suggestPackages("lib"), Reason: "first-directory"},
	}, got.Candidates); diff != "" {
		t.Fatal(diff)
	}
	if !got.Model || len(got.Unresolved) != 0 {
		t.Fatalf("report = %+v", got)
	}
}

// A declared layer blocks a candidate above it, even when the build has no package in the layer.
func TestInspectSuggestDeclaredOverlap(t *testing.T) {
	got := suggest(t, suggestInventory(suggestPackages("internal", "internal/other")...), suggestModel())
	want := []UnresolvedPackage{
		{Path: suggestModule + "/internal", Directory: new("internal"), Reason: "layer-overlap"},
		{Path: suggestModule + "/internal/other", Directory: new("internal"), Reason: "layer-overlap"},
	}
	if diff := cmp.Diff(want, got.Unresolved); diff != "" {
		t.Fatal(diff)
	}
	if len(got.Candidates) != 0 || len(got.OwnershipGaps) != 2 {
		t.Fatalf("report = %+v", got)
	}
}

func TestInspectSuggestForeignModel(t *testing.T) {
	foreign := suggestModel()
	foreign.Module = "example.com/other"
	// The failed build proves that the module check runs before the Go load.
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n", "p.go": "package m\nvar _ = missing\n"})
	if r, err := InspectSuggest(t.Context(), dir, false, foreign); !errors.Is(err, ErrInspectionModel) || r.Query != "" {
		t.Fatalf("foreign model = %+v, %v", r, err)
	}
	if _, err := InspectSuggest(t.Context(), dir, false, suggestModel()); !errors.Is(err, ErrInspectionLoad) {
		t.Fatalf("local model = %v", err)
	}
	if _, err := suggestOwners(t.Context(), suggestInventory(), foreign); !errors.Is(err, ErrInspectionModel) {
		t.Fatalf("inventory check = %v", err)
	}
	if _, err := suggestOwners(t.Context(), suggestInventory("example.com/other/x"), nil); !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("foreign package = %v", err)
	}
	broken := inspectFixture(t, map[string]string{"go.mod": "go 1.27.0\n"})
	if _, err := InspectSuggest(t.Context(), broken, false, foreign); !errors.Is(err, ErrInspectionRoot) {
		t.Fatalf("invalid module file = %v", err)
	}
}

func TestInspectSuggestTestVariants(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":              "module example.com/m\n\ngo 1.27.0\n",
		"lib/p.go":            "package lib\n",
		"lib/p_test.go":       "package lib\n",
		"lib/x_test.go":       "package lib_test\nimport _ \"example.com/m/helper\"\n",
		"helper/h.go":         "package helper\nimport _ \"example.com/m/lib\"\n",
		"checks/only_test.go": "package checks\n",
	})
	for _, tests := range []bool{false, true} {
		got, err := InspectSuggest(t.Context(), dir, tests, nil)
		if err != nil {
			t.Fatal(err)
		}
		inventory, err := Inspect(t.Context(), dir, tests)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(inventory.Packages, got.Packages); diff != "" {
			t.Fatal(diff)
		}
		want := suggestPackages("helper", "lib")
		if tests {
			want = suggestPackages("checks", "helper", "lib")
		}
		var paths []string
		for _, c := range got.Candidates {
			paths = append(paths, c.Packages...)
		}
		if !slices.Equal(want, paths) || len(got.Unresolved) != 0 {
			t.Fatalf("tests=%t: paths = %q, unresolved = %+v", tests, paths, got.Unresolved)
		}
	}
}

func TestInspectSuggestNestedModule(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.27.0\nrequire example.com/m/nested v1.0.0\nreplace example.com/m/nested => ./nested\n",
		"lib/p.go":      "package lib\nimport _ \"example.com/m/nested\"\n",
		"nested/go.mod": "module example.com/m/nested\n\ngo 1.27.0\n",
		"nested/n.go":   "package nested\n",
	})
	got, err := InspectSuggest(t.Context(), dir, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]OwnershipCandidate{{Directory: "lib", Packages: suggestPackages("lib"), Reason: "first-directory"}}, got.Candidates); diff != "" {
		t.Fatal(diff)
	}
	imp := got.Packages[0].Files[0].Imports[0]
	if imp.Path != "example.com/m/nested" || imp.Kind != "dependency" || imp.Module == nil || *imp.Module != "example.com/m/nested" || imp.Line == nil || *imp.Line != 2 {
		t.Fatalf("import evidence = %+v", imp)
	}
}

func TestInspectSuggestCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := suggestInventory(suggestPackages("lib")...)
	if got, err := suggestOwners(ctx, r, nil); !errors.Is(err, context.Canceled) || got.Query != "" {
		t.Fatalf("canceled = %+v, %v", got, err)
	}
	if got := suggest(t, r, nil); len(got.Candidates) != 1 {
		t.Fatalf("retry = %+v", got)
	}
}
