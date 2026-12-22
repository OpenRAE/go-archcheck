package code

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"

	"github.com/autarchy-ai/starchart/internal/model"
)

const semanticSourceText = `package m
import alias "example.com/m/dep"
const C = 7
var V int
var Callback func()
type T struct { Field func() }
func (T) M() {}
func (*T) P() {}
func (T) init() {}
type E struct { T }
type I interface { M() }
type J interface { I }
type K I
type Alias = T
type Empty interface {}
type PI interface { P() }
type Never interface { No() }
type G[A any] struct { X A }
func (G[A]) M() {}
type GI[A any] interface { M(A) }
type Constraint interface { ~int }
type GA[A any] = G[A]
type Inst = GA[int]
func F() {}
func private() {}
func Generic[A any](x A) A { return x }
var _ = alias.N
`

func semanticFixture(t *testing.T) (string, []*packages.Package) {
	t.Helper()
	dir := inspectFixture(t, map[string]string{
		"go.mod":           "module example.com/m\n\ngo 1.27.0\n",
		"p.go":             semanticSourceText,
		"dep/d.go":         "package dep\nconst N = 1\n",
		"p_test.go":        "package m\nfunc OnlyTest() { F() }\n",
		"external_test.go": "package m_test\nimport m \"example.com/m\"\nfunc Other() { m.F() }\n",
	})
	roots, err := load(&packages.Config{Context: t.Context(), Dir: dir, Env: append(os.Environ(), "GOPACKAGESDRIVER=off"), Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, "./...")
	if err != nil {
		t.Fatal(err)
	}
	return dir, roots
}

func selected(t *testing.T, input string, methods bool) Selector {
	t.Helper()
	s, err := ParseSelector(input, methods)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func graphLoader(roots []*packages.Package) inspectionLoader {
	return func(*packages.Config, ...string) ([]*packages.Package, error) { return roots, nil }
}

func TestSemanticLoadContract(t *testing.T) {
	dir, roots := semanticFixture(t)
	calls := 0
	loader := func(c *packages.Config, patterns ...string) ([]*packages.Package, error) {
		calls++
		if c.Context != t.Context() || c.Dir != dir || c.Tests || c.Mode != packages.LoadAllSyntax|packages.NeedModule|packages.NeedForTest || !slices.Equal(patterns, []string{"./..."}) {
			t.Fatalf("load = %+v, %v", c, patterns)
		}
		checkInspectionDriver(t, c.Env)
		return roots, nil
	}
	r, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m.F", true), loader)
	if err != nil || len(r.Results) != 1 || calls != 1 {
		t.Fatalf("query = %+v, %v, calls=%d", r, err, calls)
	}
	calls = 0
	comparison, err := inspectImplementsWithLoader(t.Context(), dir, selected(t, "example.com/m.T", false), selected(t, "example.com/m.I", false), loader)
	if err != nil || comparison.Value == nil || comparison.Pointer == nil || calls != 1 {
		t.Fatalf("comparison = %+v, %v, calls=%d", comparison, err, calls)
	}
	for _, failure := range []error{errors.New("private marker"), context.Canceled} {
		_, err = inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m.F", true), func(*packages.Config, ...string) ([]*packages.Package, error) { return nil, failure })
		if !errors.Is(err, ErrInspectionLoad) {
			t.Fatalf("load error=%v", err)
		}
	}
}

func TestSemanticCompleteness(t *testing.T) {
	dir, roots := semanticFixture(t)
	p := semanticFixturePackage(t, roots)
	for _, tc := range []struct {
		name    string
		corrupt func(*packages.Package)
	}{
		{"ill typed", func(p *packages.Package) { p.IllTyped = true }},
		{"types", func(p *packages.Package) { p.Types = nil }},
		{"fset", func(p *packages.Package) { p.Fset = nil }},
		{"info", func(p *packages.Package) { p.TypesInfo = nil }},
		{"type map", func(p *packages.Package) { p.TypesInfo.Types = nil }},
		{"defs", func(p *packages.Package) { p.TypesInfo.Defs = nil }},
		{"uses", func(p *packages.Package) { p.TypesInfo.Uses = nil }},
		{"selections", func(p *packages.Package) { p.TypesInfo.Selections = nil }},
		{"instances", func(p *packages.Package) { p.TypesInfo.Instances = nil }},
		{"definition entry", func(p *packages.Package) {
			p.TypesInfo.Defs = maps.Clone(p.TypesInfo.Defs)
			for id := range p.TypesInfo.Defs {
				if id.Name == "F" {
					delete(p.TypesInfo.Defs, id)
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyPackage := *p
			info := *p.TypesInfo
			copyPackage.TypesInfo = &info
			tc.corrupt(&copyPackage)
			_, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m.F", true), graphLoader([]*packages.Package{&copyPackage}))
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Fatalf("corrupt evidence = %v", err)
			}
		})
	}
}

func TestSemanticExternal(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":       "module example.com/m\n\ngo 1.27.0\nrequire example.com/other v0.0.0\nreplace example.com/other => ./other\n",
		"p.go":         "package m\nimport d \"example.com/other\"\nvar _ = d.N\n",
		"other/go.mod": "module example.com/other\n\ngo 1.27.0\n",
		"other/p.go":   "package other\nconst N = 1\nvar _ = N\n",
	})
	r, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/other.N", true))
	if err != nil || len(r.Results) != 1 {
		t.Fatalf("external=%+v %v", r, err)
	}
	if r.Results[0].Declaration.Site != nil || !slices.Contains(r.Gaps, "site") {
		t.Fatalf("external site=%+v", r)
	}
	want := []InspectionReference{{
		Package: InspectionIdentity{Path: "example.com/m", Variant: "production"},
		Site:    InspectionSite{File: "p.go", Line: 3, Column: 11}, Use: "reference", From: InspectionFrom{Kind: "package"},
	}}
	if diff := cmp.Diff(want, r.Results[0].References); diff != "" {
		t.Fatal(diff)
	}
}

func TestSemanticCgoOriginalSource(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"cgo.go": "package m\n/* int number = 1; */\nimport \"C\"\nvar _ = C.number\nfunc Cgo(){ F() }\n",
		"p.go":   "package m\nfunc F(){}\nfunc Use(){ F(); Cgo() }\n",
	})
	t.Setenv("CGO_ENABLED", "1")
	roots, err := load(&packages.Config{Context: t.Context(), Dir: dir, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, "./...")
	if err != nil {
		if strings.Contains(err.Error(), "C compiler") && strings.Contains(err.Error(), "not found") {
			t.Skip("no C compiler")
		}
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		column int
		site   *InspectionSite
	}{
		{"F", 13, &InspectionSite{File: "p.go", Line: 2, Column: 6}},
		{"Cgo", 18, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := symbolUses(t, dir, roots, "example.com/m."+tc.name)
			if len(r.Results) != 1 || !slices.Contains(r.Gaps, "syntax") || slices.Contains(r.Gaps, "site") != (tc.site == nil) {
				t.Fatalf("cgo evidence=%+v", r)
			}
			if diff := cmp.Diff(tc.site, r.Results[0].Declaration.Site); diff != "" {
				t.Fatal(diff)
			}
			want := []InspectionReference{{
				Package: InspectionIdentity{Path: "example.com/m", Variant: "production"},
				Site:    InspectionSite{File: "p.go", Line: 3, Column: tc.column}, Use: "call",
				From: InspectionFrom{Kind: "func", Name: new("Use"), Line: new(3), Column: new(6)},
			}}
			if diff := cmp.Diff(want, r.Results[0].References); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestSemanticArchitecture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "architecture", "model.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	checkSemanticArchitecture(t, data)
}

func checkSemanticArchitecture(t *testing.T, data []byte) {
	t.Helper()
	m, findings, err := model.Parse(data, "architecture/model.yaml")
	if err != nil || len(findings) != 0 {
		t.Fatalf("model=%v %v", findings, err)
	}
	for _, tc := range []struct {
		path, module string
		allowed      bool
	}{
		{"golang.org/x/tools/go/types/typeutil", "golang.org/x/tools", true},
		{"golang.org/x/tools/go/types/typeutil/child", "golang.org/x/tools", false},
		{"golang.org/x/tools/go/types/objectpath", "golang.org/x/tools", false},
		{"golang.org/x/tools/go/types/typeutil", "example.com/other", false},
		{"os/exec", "", false},
	} {
		g := Graph{Module: m.Module, Packages: []Package{{Path: m.Module + "/internal/code", Files: []File{{Name: "internal/code/inspect_symbol.go", Imports: []Import{imp(tc.path, tc.module, 1)}}}}}}
		got := Check(m, "architecture/model.yaml", g)
		// Ignore model components absent from this deliberately small graph.
		allowed := true
		for _, f := range got {
			if f.Location == "internal/code/inspect_symbol.go:1" {
				allowed = false
			}
		}
		if allowed != tc.allowed {
			t.Errorf("permission %s (%s) = %v: %v", tc.path, tc.module, allowed, got)
		}
	}
}

func semanticFixturePackage(t *testing.T, roots []*packages.Package) *packages.Package {
	t.Helper()
	for _, p := range roots {
		if p.PkgPath == "example.com/m" {
			return p
		}
	}
	t.Fatal("fixture has no package example.com/m")
	return nil
}

func TestSemanticStandard(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\nimport (\"io\"; \"strings\")\nvar _ io.Writer\nvar _ = strings.Clone\n",
	})
	for _, name := range []string{"strings.Clone", "io.Writer.Write"} {
		r, err := InspectSymbol(t.Context(), dir, false, selected(t, name, true))
		if err != nil || len(r.Results) != 1 {
			t.Fatalf("standard=%+v %v", r, err)
		}
		if r.Results[0].Declaration.Site != nil || !slices.Contains(r.Gaps, "site") {
			t.Fatal("standard declaration exposed a host site")
		}
	}
}

func TestSemanticBuildEnvironment(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":       "module example.com/m\n\ngo 1.27.0\n",
		"p.go":         "package m\ntype T struct{}\ntype I interface{M()}\n",
		"p_linux.go":   "package m\nfunc (T) M(){}\n",
		"p_windows.go": "package m\n",
	})
	for _, target := range []string{"linux", "windows"} {
		t.Setenv("GOOS", target)
		t.Setenv("GOARCH", "amd64")
		r, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/m.T", true))
		if err != nil || r.Scope.GOOS == nil || *r.Scope.GOOS != target {
			t.Fatalf("target=%+v %v", r, err)
		}
		comparison, err := InspectImplements(t.Context(), dir, selected(t, "example.com/m.T", false), selected(t, "example.com/m.I", false))
		if err != nil || comparison.Value == nil || *comparison.Value != (target == "linux") {
			t.Fatalf("target comparison=%+v %v", comparison, err)
		}
	}
}

func checkSemanticBoundary(t *testing.T, dir string, want error) {
	t.Helper()
	if want == nil {
		return
	}
	_, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/m.T", true))
	if !errors.Is(err, want) {
		t.Fatalf("symbol boundary=%v want %v", err, want)
	}
	_, err = InspectImplements(t.Context(), dir, selected(t, "example.com/m.T", false), selected(t, "example.com/m.I", false))
	if !errors.Is(err, want) {
		t.Fatalf("comparison boundary=%v want %v", err, want)
	}
}
