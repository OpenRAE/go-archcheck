package code

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func inspectFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	dir := t.TempDir()
	writeFiles(t, dir, files)
	return dir
}

func TestInspectActiveBuild(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":       "module example.com/m\n\ngo 1.27.0\n",
		"a.go":         "package m\nimport ( alias `example.com/m/z`; _ \"example.com/m/z\"; . \"example.com/m/z\" )\nvar _ = alias.N\nvar _ = N\n",
		"empty.go":     "package m\n",
		"z/z.go":       "package z\nconst N = 1\n",
		"m_linux.go":   "package m\n",
		"m_windows.go": "package m\n",
		"a_test.go":    "package m\nvar _ = missing\n",
	})
	for _, target := range []string{"linux", "windows"} {
		checkActiveBuild(t, dir, target)
	}
}

func checkActiveBuild(t *testing.T, dir, target string) {
	t.Helper()

	t.Setenv("GOOS", target)
	t.Setenv("GOARCH", "amd64")
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "1" || r.Scope.Module != "example.com/m" || r.Scope.Tests || len(r.Packages) != 2 {
		t.Fatalf("report = %+v", r)
	}
	p := r.Packages[0]
	var paths []string
	for _, f := range p.Files {
		paths = append(paths, *f.Path)
	}
	if diff := cmp.Diff([]string{"a.go", "empty.go", "m_" + target + ".go"}, paths); diff != "" {
		t.Fatal(diff)
	}
	if len(p.Files[0].Imports) != 3 || len(p.Files[1].Imports) != 0 {
		t.Fatalf("files = %+v", p.Files)
	}
	for _, imp := range p.Files[0].Imports {
		if imp.Path != "example.com/m/z" || imp.Kind != "main" || imp.Module == nil || *imp.Module != "example.com/m" || imp.Line == nil || *imp.Line != 2 {
			t.Fatalf("import = %+v", imp)
		}
	}
	again, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	a, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(again)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a, b) {
		t.Fatal("inventory changed between identical loads")
	}
}

func TestInspectScopeAndTags(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":    "module example.com/m\n\ngo 1.27.0\n",
		"plain.go":  "//go:build !special\n\npackage m\n",
		"tagged.go": "//go:build special\n\npackage m\n",
		"v1.go":     "//go:build amd64.v1 && !amd64.v2\n\npackage m\n",
		"v2.go":     "//go:build amd64.v2\n\npackage m\n",
	})
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("GOAMD64", "v2")
	t.Setenv("GOFLAGS", "-tags=special")
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Scope.GOOS == nil || *r.Scope.GOOS != "linux" || r.Scope.GOARCH == nil || *r.Scope.GOARCH != "amd64" || r.Scope.Cgo == nil || *r.Scope.Cgo || r.Scope.GoVersion != nil || r.Scope.Tags != nil {
		t.Fatalf("scope = %+v", r.Scope)
	}
	if diff := cmp.Diff([]string{"goVersion", "tags"}, r.Gaps); diff != "" {
		t.Fatal(diff)
	}
	var names []string
	for _, f := range r.Packages[0].Files {
		names = append(names, *f.Path)
	}
	if diff := cmp.Diff([]string{"tagged.go", "v2.go"}, names); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectTestVariants(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":            "module example.com/m\n\ngo 1.27.0\n",
		"p.go":              "package m\n",
		"p_test.go":         "package m\n",
		"x_test.go":         "package m_test\nimport _ \"example.com/m/helper\"\n",
		"helper/h.go":       "package helper\nimport _ \"example.com/m\"\n",
		"real.test/main.go": "package main\nfunc main() {}\n",
	})
	r, err := Inspect(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var identities []string
	for _, p := range r.Packages {
		identities = append(identities, p.Path+":"+p.Variant)
		if p.Variant != "production" && (p.ForTest == nil || *p.ForTest != "example.com/m") {
			t.Fatalf("forTest = %+v", p)
		}
		if p.Path == "example.com/m" && p.Variant == "internal" && len(p.Files) != 2 {
			t.Fatalf("internal files = %+v", p.Files)
		}
	}
	want := []string{"example.com/m:internal", "example.com/m:production", "example.com/m/helper:production", "example.com/m/helper:recompiled", "example.com/m/real.test:production", "example.com/m_test:external"}
	if diff := cmp.Diff(want, identities); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectPhysicalSites(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\n//line /private/marker.go:900\nimport _ /*é*/ `example.com/m/z`\n",
		"z/z.go": "package z\n",
	})
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	imp := r.Packages[0].Files[0].Imports[0]
	if imp.Line == nil || *imp.Line != 3 || imp.Column == nil || *imp.Column != 17 {
		t.Fatalf("site = %+v", imp)
	}
}

func TestInspectDifferentVolume(t *testing.T) {
	dir := t.TempDir()
	volume := filepath.VolumeName(dir)
	if volume == "" {
		t.Skip("requires Windows volume paths")
	}
	root := `Z:\module`
	if strings.EqualFold(volume, "Z:") {
		root = `Y:\module`
	}
	p := fakeInspectionPackage(t, dir, "package m\nimport _ \"fmt\"\n")
	_, err := inspectFile(p, p.GoFiles[0], root, "example.com/m", nil, nil)
	if !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("outside source error = %v", err)
	}
}

func TestInspectOwnership(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.27.0\nrequire example.com/dep v1.0.0\nreplace example.com/dep => ./dep\n",
		"p.go":       "package m\nimport (_ \"fmt\"; _ \"example.com/dep\")\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.27.0\n", "dep/d.go": "package dep\n",
	})
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	imports := r.Packages[0].Files[0].Imports
	if len(imports) != 2 || imports[0].Kind != "dependency" || imports[0].Module == nil || *imports[0].Module != "example.com/dep" || imports[0].Replacement == nil || *imports[0].Replacement != "local" || imports[1].Kind != "standard" || imports[1].Module != nil {
		t.Fatalf("owners = %+v", imports)
	}
	if slices.Contains(r.Gaps, "module") {
		t.Fatalf("gaps = %v", r.Gaps)
	}
}

func TestInspectionOwnerEvidence(t *testing.T) {
	standardDir := t.TempDir()
	cases := []struct {
		name                string
		target              *packages.Package
		std                 map[string]string
		kind                string
		module, replacement *string
	}{
		{"unknown", &packages.Package{PkgPath: "unrecognized", Dir: standardDir}, nil, "unknown", nil, nil},
		{"standard match", &packages.Package{PkgPath: "fmt", Dir: standardDir}, map[string]string{"fmt": standardDir}, "standard", nil, new("none")},
		{"standard wrong directory", &packages.Package{PkgPath: "fmt", Dir: standardDir}, map[string]string{"fmt": t.TempDir()}, "unknown", nil, nil},
		{"standard wrong path", &packages.Package{PkgPath: "other", Dir: standardDir}, map[string]string{"fmt": standardDir}, "unknown", nil, nil},
		{"version replacement", &packages.Package{PkgPath: "example.com/d", Module: &packages.Module{Path: "example.com/d", Replace: &packages.Module{Path: "example.com/r", Version: "v1.0.0"}}}, nil, "dependency", new("example.com/d"), new("module")},
		{"workspace peer", &packages.Package{PkgPath: "example.com/peer", Module: &packages.Module{Path: "example.com/peer", Main: true}}, nil, "dependency", new("example.com/peer"), new("none")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			imp, err := inspectionOwner(tc.target, "example.com/m", tc.std)
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(InspectionImport{Path: tc.target.PkgPath, Kind: tc.kind, Module: tc.module, Replacement: tc.replacement}, imp); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestInspectErrors(t *testing.T) {
	for _, tc := range []struct {
		name, mod, source string
		tests             bool
		want              error
	}{
		{"no module", "", "package m\n", false, ErrInspectionRoot},
		{"invalid module", "module /private/marker\n", "package m\n", false, ErrInspectionRoot},
		{"duplicate module", "module example.com/m\nmodule example.com/other\n", "package m\n", false, ErrInspectionRoot},
		{"extra module operand", "module example.com/m private-marker\n", "package m\n", false, ErrInspectionRoot},
		{"empty", "module example.com/m\n\ngo 1.27.0\n", "", false, nil},
		{"syntax", "module example.com/m\n\ngo 1.27.0\n", "package m\nfunc f(\n", false, ErrInspectionLoad},
		{"types", "module example.com/m\n\ngo 1.27.0\n", "package m\nvar _ int = \"marker\"\n", false, ErrInspectionLoad},
		{"missing dependency", "module example.com/m\n\ngo 1.27.0\n", "package m\nimport _ \"example.com/marker\"\n", false, ErrInspectionLoad},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{}
			if tc.mod != "" {
				files["go.mod"] = tc.mod
			}
			if tc.source != "" {
				files["p.go"] = tc.source
			}
			dir := inspectFixture(t, files)
			checkSemanticBoundary(t, dir, tc.want)
			r, err := Inspect(t.Context(), dir, tc.tests)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
			if err == nil && (r.Packages == nil || len(r.Packages) != 0) {
				t.Fatalf("empty inventory = %+v", r)
			}
		})
	}
}

func TestInspectInvalidTestCode(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n", "p.go": "package m\n", "p_test.go": "package m\nvar _ = missing\n"})
	if _, err := Inspect(t.Context(), dir, true); !errors.Is(err, ErrInspectionLoad) {
		t.Fatalf("tests error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Inspect(ctx, dir, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation = %v", err)
	}
}

func fakeInspectionPackage(t *testing.T, dir, source string) *packages.Package {
	t.Helper()
	name := filepath.Join(dir, "p.go")
	if err := os.WriteFile(name, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	syntax, err := parser.ParseFile(fset, name, source, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	p := &packages.Package{PkgPath: "example.com/m", Name: "m", Dir: dir, Module: &packages.Module{Path: "example.com/m", Dir: dir}, GoFiles: []string{name}, Fset: fset, Syntax: []*ast.File{syntax}, TypesInfo: &types.Info{Implicits: map[ast.Node]types.Object{}, Defs: map[*ast.Ident]types.Object{}}, Imports: map[string]*packages.Package{}}
	for _, spec := range syntax.Imports {
		path, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		target := &packages.Package{PkgPath: path, Name: filepath.Base(path), Dir: dir}
		p.Imports[path] = target
		object := types.NewPkgName(spec.Pos(), nil, target.Name, types.NewPackage(path, target.Name))
		if spec.Name == nil {
			p.TypesInfo.Implicits[spec] = object
		} else {
			p.TypesInfo.Defs[spec.Name] = object
		}
	}
	return p
}

func TestInspectLoadContract(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
	p := fakeInspectionPackage(t, dir, "package m\nimport _ \"fmt\"\n")
	calls := 0
	query := func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
		calls++
		if config.Context != t.Context() || config.Dir != dir || config.Env == nil {
			t.Fatalf("config=%+v", config)
		}
		checkInspectionDriver(t, config.Env)
		if calls == 1 {
			if !slices.Equal(patterns, []string{"./..."}) || config.Mode != packages.LoadAllSyntax|packages.NeedModule|packages.NeedForTest || config.Tests {
				t.Fatalf("typed query: %+v %v", config, patterns)
			}
			return []*packages.Package{p}, nil
		}
		if calls != 2 || !slices.Equal(patterns, []string{"std"}) || config.Tests || config.Mode != packages.NeedName|packages.NeedFiles {
			t.Fatalf("metadata query: %+v %v", config, patterns)
		}
		return nil, errors.New("private marker")
	}
	r, err := inspectWithLoader(t.Context(), dir, false, query)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || r.Packages[0].Files[0].Imports[0].Kind != "unknown" || !slices.Contains(r.Gaps, "module") {
		t.Fatalf("unknown = %+v (%d calls)", r, calls)
	}
}

func TestInspectIncompleteEvidence(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*packages.Package)
	}{
		{"missing module", func(p *packages.Package) { p.Module = nil }},
		{"missing module directory", func(p *packages.Package) { p.Module.Dir = "" }},
		{"missing file set", func(p *packages.Package) { p.Fset = nil }},
		{"missing imported type", func(p *packages.Package) {
			p.TypesInfo.Defs[p.Syntax[0].Imports[0].Name] = types.NewPkgName(1, nil, "fmt", nil)
		}},
		{"missing name", func(p *packages.Package) { p.Name = "" }},
		{"missing path", func(p *packages.Package) { p.PkgPath = "" }},
		{"host path", func(p *packages.Package) { p.PkgPath = "/private/marker" }},
		{"invalid UTF8", func(p *packages.Package) { p.Name = "\xff" }},
		{"missing files", func(p *packages.Package) { p.GoFiles = nil }},
		{"missing syntax", func(p *packages.Package) { p.Syntax = nil }},
		{"missing types", func(p *packages.Package) { p.TypesInfo = nil }},
		{"missing import", func(p *packages.Package) { p.Imports = nil }},
		{"wrong typed target", func(p *packages.Package) { p.Imports["fmt"].PkgPath = "other" }},
		{"module error", func(p *packages.Package) { p.Module.Error = &packages.ModuleError{Err: "marker"} }},
		{"missing source", func(p *packages.Package) { p.GoFiles = []string{filepath.Join(p.Dir, "missing.go")} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
			p := fakeInspectionPackage(t, dir, "package m\nimport _ \"fmt\"\n")
			tc.mutate(p)
			_, err := inspectWithLoader(t.Context(), dir, false, func(*packages.Config, ...string) ([]*packages.Package, error) { return []*packages.Package{p}, nil })
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestInspectConflictingIdentity(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
	p := fakeInspectionPackage(t, dir, "package m\n")
	other := *p
	_, err := inspectWithLoader(t.Context(), dir, false, func(*packages.Config, ...string) ([]*packages.Package, error) {
		return []*packages.Package{p, &other}, nil
	})
	if !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("conflict = %v", err)
	}
}

func TestInspectCgoOriginalSource(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\n/* int number = 1; */\nimport \"C\"\nimport _ \"example.com/m/z\"\nvar _ = C.number\n",
		"z/z.go": "package z\n",
	})
	t.Setenv("CGO_ENABLED", "1")
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Scope.Cgo == nil || !*r.Scope.Cgo {
		t.Fatalf("cgo = %v", r.Scope.Cgo)
	}
	f := r.Packages[0].Files[0]
	if len(r.Packages[0].Files) != 1 || f.Path == nil || *f.Path != "p.go" || len(f.Imports) != 2 {
		t.Fatalf("original source = %+v", f)
	}
	if f.Imports[0].Path != "C" || f.Imports[0].Kind != "cgo" || f.Imports[0].Module != nil || f.Imports[0].Replacement == nil || *f.Imports[0].Replacement != "none" || *f.Imports[0].Line != 3 || *f.Imports[0].Column != 8 {
		t.Fatalf("cgo import = %+v", f.Imports[0])
	}
	if f.Imports[1].Kind != "main" || *f.Imports[1].Line != 4 {
		t.Fatalf("real import = %+v", f.Imports[1])
	}
}

func TestInspectionCgoEvidence(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
	p := fakeInspectionPackage(t, dir, "package m\nimport \"C\"\n")
	p.Syntax = nil
	t.Setenv("CGO_ENABLED", "")
	r, err := inspectWithLoader(t.Context(), dir, false, func(*packages.Config, ...string) ([]*packages.Package, error) { return []*packages.Package{p}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if r.Scope.Cgo == nil || !*r.Scope.Cgo || slices.Contains(r.Gaps, "cgo") {
		t.Fatalf("scope = %+v gaps %v", r.Scope, r.Gaps)
	}
}

func checkInspectionDriver(t *testing.T, env []string) {
	t.Helper()
	settings := map[string]string{}
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		settings[key] = value
	}
	if settings["GOPACKAGESDRIVER"] != "off" {
		t.Fatal("external driver not disabled")
	}
}

func TestInspectionRejectsCorruptSitesAndTargets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*packages.Package)
	}{
		{"missing physical position", func(p *packages.Package) { p.Syntax[0].Imports[0].Path.ValuePos = token.NoPos }},
		{"invalid target UTF8", func(p *packages.Package) {
			p.Imports["fmt"].PkgPath = "\xff"
			p.TypesInfo.Defs[p.Syntax[0].Imports[0].Name] = types.NewPkgName(1, nil, "fmt", types.NewPackage("\xff", "fmt"))
		}},
		{"absolute target", func(p *packages.Package) {
			p.Imports["fmt"].PkgPath = "/private/marker"
			p.TypesInfo.Defs[p.Syntax[0].Imports[0].Name] = types.NewPkgName(1, nil, "fmt", types.NewPackage("/private/marker", "fmt"))
		}},
		{"absolute forTest", func(p *packages.Package) { p.ForTest = "/private/marker" }},
		{"invalid literal", func(p *packages.Package) { p.Syntax[0].Imports[0].Path.Value = "invalid" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
			p := fakeInspectionPackage(t, dir, "package m\nimport _ \"fmt\"\n")
			tc.mutate(p)
			_, err := inspectWithLoader(t.Context(), dir, true, func(*packages.Config, ...string) ([]*packages.Package, error) { return []*packages.Package{p}, nil })
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Fatalf("error=%v", err)
			}
		})
	}
}

func TestInspectionCanceledDuringLoad(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
	for _, at := range []int{1, 2} {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		p := fakeInspectionPackage(t, dir, "package m\nimport _ \"fmt\"\n")
		calls := 0
		_, err := inspectWithLoader(ctx, dir, false, func(*packages.Config, ...string) ([]*packages.Package, error) {
			calls++
			if calls == at {
				cancel()
				return nil, errors.New("private marker")
			}
			return []*packages.Package{p}, nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation after load %d=%v", at, err)
		}
	}
}

func TestInspectionScopeUnknown(t *testing.T) {
	s := inspectionScope("example.com/m", true, []string{"GOOS=private-marker", "GOARCH=private-marker", "CGO_ENABLED=private-marker", "GOFLAGS=-tags=private-marker"})
	if s.GOOS != nil || s.GOARCH != nil || s.Cgo != nil || s.GoVersion != nil || s.Tags != nil || !s.Tests {
		t.Fatalf("unknown settings = %+v", s)
	}
	r := Inspection{Scope: s, Packages: []InspectionPackage{}}
	if err := finishInspection(&r); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"cgo", "goVersion", "goarch", "goos", "tags"}, r.Gaps); diff != "" {
		t.Fatal(diff)
	}
}

func BenchmarkInspect(b *testing.B) {
	b.Setenv("GOWORK", "off")
	b.Setenv("GOPROXY", "off")
	b.Setenv("GOTOOLCHAIN", "local")
	b.Setenv("CGO_ENABLED", "0")
	b.Setenv("GOFLAGS", "")
	b.Setenv("GOENV", "off")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Inspect(b.Context(), "../..", false); err != nil {
			b.Fatal(err)
		}
	}
}

func TestInspectionCgoEscapedLiteral(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n"})
	p := fakeInspectionPackage(t, dir, "package m\nimport \"\\x43\"\n")
	p.Syntax = nil
	r, err := inspectWithLoader(t.Context(), dir, false, func(*packages.Config, ...string) ([]*packages.Package, error) { return []*packages.Package{p}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Packages[0].Files[0].Imports[0].Kind; got != "cgo" {
		t.Fatalf("kind = %q", got)
	}
}

func TestInspectionExternalDirectory(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.27.0\n", "sub/external_test.go": "package m_test\n"})
	companion := fakeInspectionPackage(t, dir, "package m\n")
	p := *companion
	p.PkgPath = "example.com/m_test"
	p.Name = "m_test"
	p.ForTest = "example.com/m"
	p.Dir = filepath.Join(dir, "sub")
	p.GoFiles = []string{filepath.Join(p.Dir, "external_test.go")}
	p.Fset = token.NewFileSet()
	syntax, err := parser.ParseFile(p.Fset, p.GoFiles[0], nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	p.Syntax = []*ast.File{syntax}
	r, err := inspectWithLoader(t.Context(), dir, true, func(*packages.Config, ...string) ([]*packages.Package, error) {
		return []*packages.Package{companion, &p}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Packages[1].Variant; got != "recompiled" {
		t.Fatalf("variant = %q", got)
	}
}

func TestInspectWorkspacePeer(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.work":         "go 1.27.0\nuse (\n ./selected\n ./peer\n)\n",
		"selected/go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"selected/p.go":   "package m\nimport _ \"example.com/peer\"\n",
		"peer/go.mod":     "module example.com/peer\n\ngo 1.27.0\n",
		"peer/p.go":       "package peer\ntype T struct{}\ntype I interface{}\n",
	})
	t.Setenv("GOWORK", filepath.Join(dir, "go.work"))
	r, err := Inspect(t.Context(), filepath.Join(dir, "selected"), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Packages) != 1 {
		t.Fatalf("workspace roots = %+v", r.Packages)
	}
	imp := r.Packages[0].Files[0].Imports[0]
	if imp.Kind != "dependency" || imp.Module == nil || *imp.Module != "example.com/peer" || imp.Replacement == nil || *imp.Replacement != "none" {
		t.Fatalf("workspace owner = %+v", imp)
	}
	peer, peerErr := InspectImplements(t.Context(), filepath.Join(dir, "selected"), selected(t, "example.com/peer.T", false), selected(t, "example.com/peer.I", false))
	if peerErr != nil || peer.Type.Site != nil || peer.Interface.Site != nil || peer.Value == nil || !*peer.Value {
		t.Fatalf("workspace query=%+v %v", peer, peerErr)
	}
}

func TestInspectionCanceledEntries(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := inspectionEntries(ctx, nil, "", "", false, nil, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("entries after cancellation = %v", err)
	}
}

func TestInspectionCanceledGraph(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := inspectionGraph(ctx, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("graph after cancellation = %v", err)
	}
}

func TestInspectionCanceledMetadata(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := standardPackages(ctx, packages.Config{}, nil, func(*packages.Config, ...string) ([]*packages.Package, error) {
		t.Fatal("queried metadata after cancellation")
		return nil, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("metadata after cancellation = %v", err)
	}
}
