package code

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func pathFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	files["go.mod"] = "module example.com/m\n\ngo 1.27.0\n"
	return inspectFixture(t, files)
}

func productionSelector(path string) InspectionSelector {
	return InspectionSelector{Path: path, Variant: "production"}
}

func pathReport(t *testing.T, dir, from, to string) InspectionPath {
	t.Helper()
	r, err := InspectPath(t.Context(), dir, false, productionSelector(from), productionSelector(to))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func requirePath(t *testing.T, r InspectionPath, found bool, targets ...string) {
	t.Helper()
	if r.Version != "2" || r.Found != found || r.Steps == nil {
		t.Fatalf("path = %+v", r)
	}
	got := make([]string, 0, len(r.Steps))
	for _, s := range r.Steps {
		got = append(got, s.To.Path)
		if s.File == "" || filepath.IsAbs(s.File) || s.Line < 1 || s.Column < 1 {
			t.Fatalf("site = %+v", s)
		}
	}
	if !slices.Equal(got, targets) {
		t.Fatalf("steps = %v, want %v", got, targets)
	}
}

func TestInspectPathConnectedPackages(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\nimport _ \"example.com/m/z\"\n", "z/z.go": "package z\n"})
	r := pathReport(t, dir, "example.com/m", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/z")
	want := InspectionStep{To: InspectionEndpoint{Path: "example.com/m/z", Variant: "production", Kind: "main"}, File: "p.go", Line: 2, Column: 10}
	if diff := cmp.Diff(want, r.Steps[0]); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectPathShortest(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"p.go":   "package m\nimport (_ \"example.com/m/a\"; _ \"example.com/m/z\")\n",
		"a/a.go": "package a\nimport _ \"example.com/m/b\"\n", "b/b.go": "package b\nimport _ \"example.com/m/end\"\n",
		"z/z.go": "package z\nimport _ \"example.com/m/end\"\n", "end/e.go": "package end\n",
	})
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/end"), true, "example.com/m/z", "example.com/m/end")
}

func TestInspectPathRejectsLongerAndReverseRoutes(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\nimport _ \"example.com/m/z\"\n", "z/z.go": "package z\n"})
	requirePath(t, pathReport(t, dir, "example.com/m/z", "example.com/m"), false)
}

func TestInspectPathDisconnectedComponent(t *testing.T) {
	// Package names and component membership cannot add an import edge.
	dir := pathFixture(t, map[string]string{
		"a/a.go": "package same\nimport _ \"example.com/m/b\"\n", "b/b.go": "package same\n",
		"c/c.go": "package same\nimport _ \"example.com/m/d\"\n", "d/d.go": "package same\n",
		"architecture/model.yaml": "components: [{id: shared, packages: ['example.com/m/**']}]\n",
	})
	requirePath(t, pathReport(t, dir, "example.com/m/a", "example.com/m/d"), false)
}

func TestInspectPathUnreachableAndSelf(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\n", "z/z.go": "package z\n"})
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/z"), false)
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m"), true)
}

func TestInspectPathMissingEndpoints(t *testing.T) {
	for _, files := range []map[string]string{{}, {"p.go": "package m\n"}} {
		dir := pathFixture(t, files)
		for _, tc := range []struct {
			from, to string
			want     error
		}{
			{"missing", "also-missing", ErrInspectionSource}, {"example.com/m", "missing", ErrInspectionTarget},
		} {
			if len(files) == 1 {
				tc.want = ErrInspectionSource
			}
			r, err := InspectPath(t.Context(), dir, false, productionSelector(tc.from), productionSelector(tc.to))
			if !errors.Is(err, tc.want) || !cmp.Equal(r, InspectionPath{}) {
				t.Fatalf("report=%+v error=%v want=%v", r, err, tc.want)
			}
		}
	}
}

func variantFixture(t *testing.T) string {
	t.Helper()
	return pathFixture(t, map[string]string{
		"p.go": "package m\n", "p_test.go": "package m\n",
		"x_test.go":         "package m_test\nimport _ \"example.com/m/helper\"\n",
		"helper/h.go":       "package helper\nimport _ \"example.com/m\"\n",
		"real.test/main.go": "package main\nfunc main() {}\n",
		"only/p_test.go":    "package only\nimport _ \"example.com/m\"\n",
	})
}

func TestInspectPathIncompatibleVariants(t *testing.T) {
	dir := variantFixture(t)
	from := InspectionSelector{Path: "example.com/m_test", Variant: "external", ForTest: "example.com/m"}
	r, err := InspectPath(t.Context(), dir, true, from, productionSelector("example.com/m"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, false)
}

func TestInspectPathCompatibleVariants(t *testing.T) {
	dir := variantFixture(t)
	from := InspectionSelector{Path: "example.com/m_test", Variant: "external", ForTest: "example.com/m"}
	to := InspectionSelector{Path: "example.com/m", Variant: "internal", ForTest: "example.com/m"}
	r, err := InspectPath(t.Context(), dir, true, from, to)
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "example.com/m/helper", "example.com/m")
	if r.Steps[0].To.Variant != "recompiled" || r.Steps[0].To.ForTest == nil || *r.Steps[0].To.ForTest != "example.com/m" {
		t.Fatalf("variant lost: %+v", r.Steps)
	}
	// An internal test legitimately imports a production package with no forTest.
	r, err = InspectPath(t.Context(), dir, true, InspectionSelector{Path: "example.com/m/only", Variant: "internal", ForTest: "example.com/m/only"}, productionSelector("example.com/m"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "example.com/m")
}

func TestInspectPathExcludedPackages(t *testing.T) {
	dir := variantFixture(t)
	for _, path := range []string{"example.com/m.test", "example.com/m/only", "C"} {
		_, err := InspectPath(t.Context(), dir, true, productionSelector(path), productionSelector("example.com/m"))
		if !errors.Is(err, ErrInspectionSource) {
			t.Fatalf("source %q = %v", path, err)
		}
		_, err = InspectPath(t.Context(), dir, true, productionSelector("example.com/m"), productionSelector(path))
		if !errors.Is(err, ErrInspectionTarget) {
			t.Fatalf("target %q = %v", path, err)
		}
	}
}

func TestInspectPathRealTestCommandAndTestOnlyPackage(t *testing.T) {
	dir := variantFixture(t)
	for _, selector := range []InspectionSelector{productionSelector("example.com/m/real.test"), {Path: "example.com/m/only", Variant: "internal", ForTest: "example.com/m/only"}} {
		r, err := InspectPath(t.Context(), dir, true, selector, selector)
		if err != nil {
			t.Fatal(err)
		}
		requirePath(t, r, true)
	}
}

func buildPathFixture(t *testing.T) string {
	t.Helper()
	return pathFixture(t, map[string]string{
		"p.go":         "package m\nimport _ \"example.com/m/a\"\n",
		"a/a_linux.go": "package a\nimport _ \"example.com/m/z\"\n", "a/a_windows.go": "package a\n",
		"z/z_linux.go": "package z\n", "z/z_windows.go": "package z\nimport _ \"example.com/m/end\"\n",
		"end/e.go": "package end\n",
	})
}

func TestInspectPathMutuallyExclusiveFiles(t *testing.T) {
	dir := buildPathFixture(t)
	for _, goos := range []string{"linux", "windows"} {
		t.Setenv("GOOS", goos)
		requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/end"), false)
	}
}

func TestInspectPathActiveBuild(t *testing.T) {
	dir := buildPathFixture(t)
	t.Setenv("GOOS", "linux")
	r := pathReport(t, dir, "example.com/m", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/a", "example.com/m/z")
	if r.Steps[1].File != "a/a_linux.go" {
		t.Fatalf("inactive file: %+v", r.Steps)
	}
}

func TestInspectPathOriginalImports(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"p.go":   "// Code generated by fixture. DO NOT EDIT.\npackage m\nimport ( alias `example.com/m/z`; _ \"example.com/m/z\"; . \"example.com/m/z\" )\nvar _ = alias.N\nvar _ = N\n",
		"z/z.go": "package z\nconst N = 1\n",
	})
	r := pathReport(t, dir, "example.com/m", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/z")
	if r.Steps[0].File != "p.go" || r.Steps[0].Line != 3 || r.Steps[0].Column != 16 {
		t.Fatalf("site = %+v", r.Steps)
	}
}

func TestInspectPathRepeatedImports(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"z.go": "package m\nimport _ \"example.com/m/z\"\n", "a.go": "package m\nimport (_ \"example.com/m/z\"; _ `example.com/m/z`)\n", "z/z.go": "package z\n",
	})
	r := pathReport(t, dir, "example.com/m", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/z")
	if s := r.Steps[0]; s.File != "a.go" || s.Line != 2 || s.Column != 11 {
		t.Fatalf("representative = %+v", s)
	}
	inventory, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Packages[0].Files) != 2 || len(inventory.Packages[0].Files[0].Imports) != 2 || len(inventory.Packages[0].Files[1].Imports) != 1 {
		t.Fatalf("occurrences lost: %+v", inventory)
	}
}

func TestInspectPathPhysicalSites(t *testing.T) {
	dir := pathFixture(t, map[string]string{"sub/p.go": "package sub\nimport _ \"example.com/m/z\"\n", "z/z.go": "package z\n"})
	r := pathReport(t, dir, "example.com/m/sub", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/z")
	if r.Steps[0].File != "sub/p.go" {
		t.Fatalf("file = %q", r.Steps[0].File)
	}
}

func TestInspectPathLiteralByteColumns(t *testing.T) {
	for _, quote := range []string{"\"", "`"} {
		dir := pathFixture(t, map[string]string{"p.go": "package m\n//line /private/marker.go:900\nimport _ /*é*/ " + quote + "example.com/m/z" + quote + "\n", "z/z.go": "package z\n"})
		r := pathReport(t, dir, "example.com/m", "example.com/m/z")
		if s := r.Steps[0]; s.File != "p.go" || s.Line != 3 || s.Column != 17 {
			t.Fatalf("physical site = %+v", s)
		}
	}
}

func fakePathQuery(t *testing.T, dir string, tests bool, roots []*packages.Package, from, to InspectionSelector) (InspectionPath, error) {
	t.Helper()
	return inspectPathWithLoader(t.Context(), dir, tests, from, to, func(_ *packages.Config, patterns ...string) ([]*packages.Package, error) {
		if slices.Equal(patterns, []string{"std"}) {
			return nil, errors.New("optional ownership unavailable")
		}
		return roots, nil
	})
}

func fakePathPackage(t *testing.T, root, suffix, source string) *packages.Package {
	t.Helper()
	dir := filepath.Join(root, suffix)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := fakeInspectionPackage(t, dir, source)
	p.PkgPath = "example.com/m"
	if suffix != "" {
		p.PkgPath += "/" + suffix
	}
	p.Module = &packages.Module{Path: "example.com/m", Dir: root}
	return p
}

func TestInspectPathCyclicGraph(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	a := fakePathPackage(t, dir, "", "package m\nimport _ \"example.com/m/b\"\n")
	b := fakePathPackage(t, dir, "b", "package b\nimport _ \"example.com/m\"\n")
	z := fakePathPackage(t, dir, "z", "package z\n")
	a.Imports[b.PkgPath] = b
	b.Imports[a.PkgPath] = a
	for _, tc := range []struct {
		target string
		found  bool
	}{{b.PkgPath, true}, {z.PkgPath, false}} {
		r, err := fakePathQuery(t, dir, false, []*packages.Package{a, b, z}, productionSelector(a.PkgPath), productionSelector(tc.target))
		if err != nil {
			t.Fatal(err)
		}
		if tc.found {
			requirePath(t, r, true, b.PkgPath)
		} else {
			requirePath(t, r, false)
		}
	}
}

func TestInspectPathGoImportCycle(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\nimport _ \"example.com/m/z\"\n", "z/z.go": "package z\nimport _ \"example.com/m\"\n"})
	_, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"))
	if !errors.Is(err, ErrInspectionLoad) {
		t.Fatalf("cycle error = %v", err)
	}
}

func alternativeGraph(t *testing.T) (string, []*packages.Package) {
	t.Helper()
	dir := pathFixture(t, map[string]string{})
	a := fakePathPackage(t, dir, "", "package m\nimport (_ \"example.com/m/z\"; _ \"example.com/m/a\")\n")
	b := fakePathPackage(t, dir, "a", "package a\nimport _ \"example.com/m/end\"\n")
	c := fakePathPackage(t, dir, "z", "package z\nimport _ \"example.com/m/end\"\n")
	end := fakePathPackage(t, dir, "end", "package end\n")
	a.Imports[b.PkgPath] = b
	a.Imports[c.PkgPath] = c
	b.Imports[end.PkgPath] = end
	c.Imports[end.PkgPath] = end
	return dir, []*packages.Package{a, b, c, end}
}

func TestInspectPathEqualAlternatives(t *testing.T) {
	dir, roots := alternativeGraph(t)
	r, err := fakePathQuery(t, dir, false, roots, productionSelector("example.com/m"), productionSelector("example.com/m/end"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "example.com/m/a", "example.com/m/end")
}

func TestInspectPathPermutedAlternatives(t *testing.T) {
	dir, roots := alternativeGraph(t)
	var previous []byte
	for i := range 8 {
		slices.Reverse(roots)
		for _, p := range roots {
			for _, file := range p.Syntax {
				slices.Reverse(file.Imports)
			}
		}
		if i%2 == 0 {
			roots = append(roots[1:], roots[0])
		}
		r, err := fakePathQuery(t, dir, false, roots, productionSelector("example.com/m"), productionSelector("example.com/m/end"))
		if err != nil {
			t.Fatal(err)
		}
		requirePath(t, r, true, "example.com/m/a", "example.com/m/end")
		data, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && !slices.Equal(previous, data) {
			t.Fatal("permutation changed report")
		}
		previous = data
	}
}

func TestInspectPathRepeatedSiteOrder(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"z.go": "package m\nimport _ \"example.com/m/z\"\n",
		"a.go": "package m\nimport (\n _ \"example.com/m/z\"\n _ `example.com/m/z`\n)\n", "z/z.go": "package z\n",
	})
	for range 4 {
		r, err := inspectPathWithLoader(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"), func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
			roots, err := load(config, patterns...)
			slices.Reverse(roots)
			for _, p := range roots {
				slices.Reverse(p.GoFiles)
				slices.Reverse(p.Syntax)
				for _, file := range p.Syntax {
					slices.Reverse(file.Imports)
				}
			}
			return roots, err
		})
		if err != nil {
			t.Fatal(err)
		}
		requirePath(t, r, true, "example.com/m/z")
		if s := r.Steps[0]; s.File != "a.go" || s.Line != 3 || s.Column != 4 {
			t.Fatalf("encounter-order site = %+v", s)
		}
	}
}

func TestInspectPathRepeatedSiteColumnOrder(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"p.go":   "package m\nimport (_ \"example.com/m/z\"; _ `example.com/m/z`)\n",
		"z/z.go": "package z\n",
	})
	r, err := inspectPathWithLoader(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"), func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
		roots, err := load(config, patterns...)
		for _, p := range roots {
			if p.PkgPath == "example.com/m" {
				reverseSameLineImports(t, p)
			}
		}
		return roots, err
	})
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "example.com/m/z")
	if s := r.Steps[0]; s.File != "p.go" || s.Line != 2 || s.Column != 11 {
		t.Fatalf("column-order site = %+v; want p.go:2:11", s)
	}
}

func reverseSameLineImports(t *testing.T, p *packages.Package) {
	t.Helper()
	for _, file := range p.Syntax {
		if len(file.Imports) != 2 || file.Imports[0].Path.Value != `"example.com/m/z"` || file.Imports[1].Path.Value != "`example.com/m/z`" {
			t.Fatal("fixture must import the same target twice")
		}
		slices.Reverse(file.Imports)
		first := p.Fset.PositionFor(file.Imports[0].Path.Pos(), false)
		second := p.Fset.PositionFor(file.Imports[1].Path.Pos(), false)
		if first.Line != second.Line || first.Column <= second.Column {
			t.Fatalf("imports must have reversed columns on one physical line: %v, %v", first, second)
		}
	}
}

func TestInspectPathCancellation(t *testing.T) {
	dir, roots := alternativeGraph(t)
	for at := 1; at <= 80; at++ {
		ctx := &checkpointContext{remaining: at, done: make(chan struct{})}
		r, err := inspectPathWithLoader(ctx, dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/end"), func(*packages.Config, ...string) ([]*packages.Package, error) { return roots, nil })
		if ctx.remaining <= 0 && (!errors.Is(err, context.Canceled) || !cmp.Equal(r, InspectionPath{})) {
			t.Fatalf("checkpoint %d: %+v %v", at, r, err)
		}
	}
}

func TestInspectPathRetryAfterCancellation(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\nimport _ \"example.com/m/z\"\n", "z/z.go": "package z\n"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := InspectPath(ctx, dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"))
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	a := pathReport(t, dir, "example.com/m", "example.com/m/z")
	b := pathReport(t, dir, "example.com/m", "example.com/m/z")
	if diff := cmp.Diff(a, b); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectPathLargeGraph(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	const count = 256
	roots := make([]*packages.Package, count)
	for i := range roots {
		source := "package p\n"
		if i+1 < count {
			source = fmt.Sprintf("package p\nimport _ \"example.com/m/p%d\"\n", i+1)
		}
		roots[i] = fakePathPackage(t, dir, fmt.Sprintf("p%d", i), source)
	}
	for i := 0; i+1 < count; i++ {
		roots[i].Imports[roots[i+1].PkgPath] = roots[i+1]
	}
	r, err := fakePathQuery(t, dir, false, roots, productionSelector(roots[0].PkgPath), productionSelector(roots[count-1].PkgPath))
	if err != nil || !r.Found || len(r.Steps) != count-1 {
		t.Fatalf("large path: %d %v", len(r.Steps), err)
	}
	if strings.Contains(r.Steps[0].File, dir) {
		t.Fatal("absolute file disclosed")
	}
}

func TestInspectPathLargeFanOut(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	const count = 128
	imports := make([]string, count)
	roots := make([]*packages.Package, 0, count+1)
	for i := range count {
		name := fmt.Sprintf("p%03d", i)
		roots = append(roots, fakePathPackage(t, dir, name, "package p\n"))
		imports[i] = fmt.Sprintf("_ %q\n", "example.com/m/"+name)
	}
	source := "package m\nimport (\n" + strings.Join(imports, "") + ")\n"
	p := fakePathPackage(t, dir, "", source)
	for _, target := range roots {
		p.Imports[target.PkgPath] = target
	}
	roots = append(roots, p)
	r, err := fakePathQuery(t, dir, false, roots, productionSelector(p.PkgPath), productionSelector("example.com/m/p127"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "example.com/m/p127")
	if r.Steps[0].Line != 130 || r.Steps[0].Column != 3 {
		t.Fatalf("fan-out site = %+v", r.Steps[0])
	}
}
