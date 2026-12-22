package code

import (
	"context"
	"errors"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func linkPathImport(p *packages.Package, literal string, target *packages.Package) {
	p.Imports[literal] = target
	for _, file := range p.Syntax {
		for _, spec := range file.Imports {
			value, err := strconv.Unquote(spec.Path.Value)
			if err != nil || value != literal {
				continue
			}
			object := types.NewPkgName(spec.Pos(), nil, target.Name, types.NewPackage(target.PkgPath, target.Name))
			if spec.Name == nil {
				p.TypesInfo.Implicits[spec] = object
			} else {
				p.TypesInfo.Defs[spec.Name] = object
			}
		}
	}
}

func TestInspectPathConflictingIdentity(t *testing.T) {
	for _, terminal := range []bool{false, true} {
		dir := pathFixture(t, map[string]string{})
		p := fakePathPackage(t, dir, "", "package m\nimport (_ \"one\"; _ \"two\")\n")
		a := &packages.Package{PkgPath: "example.com/dep", Name: "dep", Dir: t.TempDir()}
		b := *a
		roots := []*packages.Package{p}
		if !terminal {
			a = fakePathPackage(t, dir, "z", "package z\n")
			b = *a
			roots = append(roots, a, &b)
		}
		linkPathImport(p, "one", a)
		linkPathImport(p, "two", &b)
		r, err := fakePathQuery(t, dir, false, roots, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
		if !errors.Is(err, ErrInspectionIncomplete) || !cmp.Equal(r, InspectionPath{}) {
			t.Fatalf("terminal=%t report=%+v error=%v", terminal, r, err)
		}
	}
}

func TestInspectPathCompilerOnlyImport(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\n")
	z := fakePathPackage(t, dir, "z", "package z\n")
	p.Imports[z.PkgPath] = z
	p.CompiledGoFiles = []string{filepath.Join(dir, "compiler-generated.go")}
	r, err := fakePathQuery(t, dir, false, []*packages.Package{p, z}, productionSelector(p.PkgPath), productionSelector(z.PkgPath))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, false)
}

func workspacePathFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := inspectFixture(t, map[string]string{
		"go.work":         "go 1.27.0\nuse (\n ./selected\n ./peer\n)\n",
		"selected/go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"selected/p.go":   "package m\nimport _ \"example.com/peer\"\n",
		"selected/z/z.go": "package z\n",
		"peer/go.mod":     "module example.com/peer\n\ngo 1.27.0\n",
		"peer/p.go":       "package peer\nimport _ \"example.com/m/z\"\n",
	})
	t.Setenv("GOWORK", filepath.Join(dir, "go.work"))
	return filepath.Join(dir, "selected"), filepath.Join(dir, "peer")
}

func TestInspectPathWorkspacePeerBridge(t *testing.T) {
	dir, peer := workspacePathFixture(t)
	peerRoot, err := os.OpenRoot(peer)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = peerRoot.Close() }()
	before, err := peerRoot.ReadFile("p.go")
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/z"), false)
	_, err = InspectPath(t.Context(), dir, false, productionSelector("example.com/peer"), productionSelector("example.com/m/z"))
	if !errors.Is(err, ErrInspectionSource) {
		t.Fatalf("foreign source = %v", err)
	}
	after, err := peerRoot.ReadFile("p.go")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(before, after) {
		t.Fatal("foreign resource changed")
	}
}

func TestInspectPathWorkspacePeerTarget(t *testing.T) {
	dir, _ := workspacePathFixture(t)
	r := pathReport(t, dir, "example.com/m", "example.com/peer")
	requirePath(t, r, true, "example.com/peer")
	if r.To.Kind != "dependency" {
		t.Fatalf("peer = %+v", r.To)
	}
}

func TestInspectPathDependencyAndStandardTargets(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":     "module example.com/m\n\ngo 1.27.0\nrequire example.com/dep v1.0.0\nreplace example.com/dep => ./dep\n",
		"p.go":       "package m\nimport (_ \"unsafe\"; _ \"example.com/dep\")\n",
		"z/z.go":     "package z\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.27.0\n", "dep/p.go": "package dep\nimport _ \"example.com/m/z\"\n",
	})
	for _, tc := range []struct{ path, kind string }{{"unsafe", "standard"}, {"example.com/dep", "dependency"}} {
		r := pathReport(t, dir, "example.com/m", tc.path)
		requirePath(t, r, true, tc.path)
		if r.To.Kind != tc.kind {
			t.Fatalf("owner = %+v", r.To)
		}
	}
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/z"), false)
}

func unknownPathGraph(t *testing.T) (string, []*packages.Package) {
	t.Helper()
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\nimport _ \"mystery\"\n")
	z := fakePathPackage(t, dir, "z", "package z\n")
	unknown := p.Imports["mystery"]
	unknown.Imports = map[string]*packages.Package{z.PkgPath: z}
	return dir, []*packages.Package{p, z}
}

func TestInspectPathUnknownOwnerBridge(t *testing.T) {
	dir, roots := unknownPathGraph(t)
	r, err := fakePathQuery(t, dir, false, roots, productionSelector("example.com/m"), productionSelector("example.com/m/z"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, false)
}

func TestInspectPathUnknownOwnerTarget(t *testing.T) {
	dir, roots := unknownPathGraph(t)
	r, err := fakePathQuery(t, dir, false, roots, productionSelector("example.com/m"), productionSelector("mystery"))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "mystery")
	if r.To.Kind != "unknown" || !slices.Contains(r.Gaps, "module") {
		t.Fatalf("owner evidence = %+v", r)
	}
}

func TestInspectPathForeignReplacementAndFalseStandard(t *testing.T) {
	dir, roots := unknownPathGraph(t)
	other := t.TempDir()
	r, err := inspectPathWithLoader(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("mystery"), func(_ *packages.Config, patterns ...string) ([]*packages.Package, error) {
		if slices.Equal(patterns, []string{"std"}) {
			return []*packages.Package{{PkgPath: "mystery", Dir: other}}, nil
		}
		return roots, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, "mystery")
	if r.To.Kind != "unknown" || !slices.Contains(r.Gaps, "module") {
		t.Fatalf("false standard = %+v", r)
	}
	_, err = fakePathQuery(t, dir, false, roots, productionSelector("mystery"), productionSelector("example.com/m/z"))
	if !errors.Is(err, ErrInspectionSource) {
		t.Fatalf("unknown source = %v", err)
	}
}

func TestInspectPathCgoOriginalSource(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"p.go": "package m\n/* int number = 1; */\nimport \"C\"\nimport _ \"example.com/m/z\"\nvar _ = C.number\n", "z/z.go": "package z\n",
	})
	t.Setenv("CGO_ENABLED", "1")
	r := pathReport(t, dir, "example.com/m", "example.com/m/z")
	requirePath(t, r, true, "example.com/m/z")
	if r.Steps[0].File != "p.go" || r.Steps[0].Line != 4 || r.Scope.Cgo == nil || !*r.Scope.Cgo {
		t.Fatalf("original cgo site = %+v", r)
	}
}

func TestInspectPathRejectsCAndGeneratedSites(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\nimport \"C\"\nimport _ \"example.com/m/z\"\n")
	z := fakePathPackage(t, dir, "z", "package z\n")
	p.Imports[z.PkgPath] = z
	p.Syntax = nil // Original cgo source is the only permitted syntax fallback.
	roots := []*packages.Package{p, z}
	r, err := fakePathQuery(t, dir, false, roots, productionSelector(p.PkgPath), productionSelector(z.PkgPath))
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, z.PkgPath)
	_, err = fakePathQuery(t, dir, false, roots, productionSelector(p.PkgPath), productionSelector("C"))
	if !errors.Is(err, ErrInspectionTarget) {
		t.Fatalf("C endpoint = %v", err)
	}
	if err = os.Remove(p.GoFiles[0]); err != nil {
		t.Fatal(err)
	}
	_, err = fakePathQuery(t, dir, false, roots, productionSelector(p.PkgPath), productionSelector(z.PkgPath))
	if !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("generated fallback = %v", err)
	}
}

func TestInspectPathOutsideSourceAndInvalidFilename(t *testing.T) {
	dir := outsideSourceFixture(t)
	r, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"))
	if !errors.Is(err, ErrInspectionIncomplete) || !cmp.Equal(r, InspectionPath{}) {
		t.Fatalf("outside source: %+v %v", r, err)
	}
	for _, name := range []string{"bad\xff.go", "../outside.go"} {
		t.Run(strconv.Quote(name), func(t *testing.T) {
			dir := pathFixture(t, map[string]string{})
			p := fakePathPackage(t, dir, "", "package m\n")
			invalidName := filepath.Join(dir, name)
			if err := os.Rename(p.GoFiles[0], invalidName); err != nil {
				t.Fatal(err)
			}
			p.GoFiles = []string{invalidName}
			_, err := fakePathQuery(t, dir, false, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Fatalf("invalid file = %v", err)
			}
		})
	}
}

func TestInspectPathInvalidPositionAndLineDirective(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\n//line /private/fake.go:1234\nimport _ \"fmt\"\n")
	r, err := fakePathQuery(t, dir, false, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector("fmt"))
	if err != nil {
		t.Fatal(err)
	}
	if r.Steps[0].File != "p.go" || r.Steps[0].Line != 3 {
		t.Fatalf("directive redirected site: %+v", r)
	}
	p.Syntax[0].Imports[0].Path.ValuePos = token.NoPos
	_, err = fakePathQuery(t, dir, false, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector("fmt"))
	if !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("invalid position = %v", err)
	}
}

func TestInspectPathMissingOrMismatchedTarget(t *testing.T) {
	for _, mutate := range []func(*packages.Package){
		func(p *packages.Package) { p.Syntax = nil },
		func(p *packages.Package) { p.Imports = nil },
		func(p *packages.Package) { p.TypesInfo = nil },
		func(p *packages.Package) { p.Imports["fmt"].PkgPath = "other" },
		func(p *packages.Package) {
			p.TypesInfo.Defs[p.Syntax[0].Imports[0].Name] = types.NewPkgName(1, nil, "fmt", nil)
		},
	} {
		dir := pathFixture(t, map[string]string{})
		p := fakePathPackage(t, dir, "", "package m\nimport _ \"fmt\"\n")
		mutate(p)
		_, err := fakePathQuery(t, dir, false, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
		if !errors.Is(err, ErrInspectionIncomplete) {
			t.Fatalf("incomplete typed target = %v", err)
		}
	}
}

func TestInspectPathTypedImport(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\nimport _ \"example.com/m/z\"\n")
	z := fakePathPackage(t, dir, "z", "package z\n")
	z.ForTest = "example.com/m/other"
	p.Imports[z.PkgPath] = z
	r, err := fakePathQuery(t, dir, true, []*packages.Package{p, z}, productionSelector(p.PkgPath), InspectionSelector{Path: z.PkgPath, Variant: "recompiled", ForTest: z.ForTest})
	if err != nil {
		t.Fatal(err)
	}
	requirePath(t, r, true, z.PkgPath)
	if r.Steps[0].To.ForTest == nil || *r.Steps[0].To.ForTest != z.ForTest {
		t.Fatalf("actual target lost: %+v", r)
	}
}

func TestInspectPathConflictingModuleDeclaration(t *testing.T) {
	for _, declaration := range []string{"module example.com/m\nmodule example.com/other\n", "module example.com/m private-marker\n", "module /private/marker\n"} {
		dir := inspectFixture(t, map[string]string{"go.mod": declaration, "p.go": "package m\n"})
		_, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m"))
		if !errors.Is(err, ErrInspectionRoot) {
			t.Fatalf("declaration = %v", err)
		}
	}
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\n")
	for _, module := range []*packages.Module{nil, {Path: "example.com/other", Dir: dir}, {Path: "example.com/m"}} {
		p.Module = module
		_, err := fakePathQuery(t, dir, false, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
		if !errors.Is(err, ErrInspectionIncomplete) {
			t.Fatalf("module conflict = %v", err)
		}
	}
}

func TestInspectPathAlternateModule(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\n", "alternate.mod": "module example.com/other\n\ngo 1.27.0\n"})
	r, err := inspectPathWithLoader(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m"), func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
		config.BuildFlags = []string{"-modfile=" + filepath.Join(dir, "alternate.mod")}
		return load(config, patterns...)
	})
	if !errors.Is(err, ErrInspectionIncomplete) || !cmp.Equal(r, InspectionPath{}) {
		t.Fatalf("alternate module = %+v %v", r, err)
	}
}

func TestInspectPathPhysicalModuleRoot(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\n"})
	link := filepath.Join(t.TempDir(), "module")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	requirePath(t, pathReport(t, link, "example.com/m", "example.com/m"), true)
}

func TestInspectPathRejectsOverlayAndMalformedFlags(t *testing.T) {
	overlayRegression(t, func(t *testing.T, dir string) {
		t.Helper()
		_, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m/z"))
		if !errors.Is(err, ErrInspectionLoad) {
			t.Fatalf("overlay = %v", err)
		}
	})
	for _, flags := range []string{"'-tags=unfinished", "\"-tags=unfinished"} {
		dir := pathFixture(t, map[string]string{"p.go": "package m\n"})
		t.Setenv("GOFLAGS", flags)
		_, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m"))
		if !errors.Is(err, ErrInspectionLoad) {
			t.Fatalf("malformed flags = %v", err)
		}
	}
	dir := pathFixture(t, map[string]string{"p.go": "package m\n"})
	t.Setenv("GOENV", dir)
	if err := os.Unsetenv("GOFLAGS"); err != nil {
		t.Fatal(err)
	}
	_, err := InspectPath(t.Context(), dir, false, productionSelector("example.com/m"), productionSelector("example.com/m"))
	if !errors.Is(err, ErrInspectionLoad) {
		t.Fatalf("unreadable saved flags = %v", err)
	}
}

func TestInspectPathSelectorCannotChangeLoad(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\nimport _ \"fmt\"\n")
	for _, selector := range []string{"example.com/m", "-overlay=private-marker", "example.com/..."} {
		r, err := inspectPathWithLoader(t.Context(), dir, false, productionSelector(selector), productionSelector("fmt"), func(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
			checkInspectionDriver(t, config.Env)
			if slices.Equal(patterns, []string{"./..."}) {
				return []*packages.Package{p}, nil
			}
			if slices.Equal(patterns, []string{"std"}) {
				return nil, errors.New("private marker")
			}
			t.Fatalf("selector escaped into query: %v", patterns)
			return nil, nil
		})
		if selector == p.PkgPath {
			if err != nil {
				t.Fatal(err)
			}
			requirePath(t, r, true, "fmt")
		} else if !errors.Is(err, ErrInspectionSource) {
			t.Fatalf("hostile selector = %v", err)
		}
	}
}

func TestInspectPathLateEvidenceFailure(t *testing.T) {
	for _, mutate := range []func(*packages.Package){
		func(p *packages.Package) { p.Module.Error = &packages.ModuleError{Err: "private-marker"} },
		func(p *packages.Package) { p.Module.Path = "/private/marker" },
		func(p *packages.Package) {
			p.Module.Replace = &packages.Module{Path: "../private-marker", Error: &packages.ModuleError{Err: "marker"}}
		},
		func(p *packages.Package) { p.Module.Dir = t.TempDir() },
		func(p *packages.Package) { p.Syntax = nil },
		func(p *packages.Package) { p.Errors = []packages.Error{{Msg: "private-marker"}} },
	} {
		dir := pathFixture(t, map[string]string{})
		p := fakePathPackage(t, dir, "", "package m\n")
		bad := fakePathPackage(t, dir, "later", "package later\n")
		mutate(bad)
		r, err := fakePathQuery(t, dir, false, []*packages.Package{p, bad}, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
		if err == nil || !cmp.Equal(r, InspectionPath{}) {
			t.Fatalf("late failure produced answer: %+v %v", r, err)
		}
	}
}

func TestInspectPathCompleteEmptySearch(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\n", "z/z.go": "package z\n"})
	requirePath(t, pathReport(t, dir, "example.com/m", "example.com/m/z"), false)
}

func TestInspectPathDoesNotInferHostSettings(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "", "package m\n")
	t.Setenv("GOOS", "")
	t.Setenv("GOARCH", "")
	t.Setenv("CGO_ENABLED", "")
	r, err := fakePathQuery(t, dir, true, []*packages.Package{p}, productionSelector(p.PkgPath), productionSelector(p.PkgPath))
	if err != nil {
		t.Fatal(err)
	}
	if r.Scope.GOOS != nil || r.Scope.GOARCH != nil || r.Scope.Cgo != nil || r.Scope.GoVersion != nil || r.Scope.Tags != nil {
		t.Fatalf("inferred scope = %+v", r.Scope)
	}
	if diff := cmp.Diff([]string{"cgo", "goVersion", "goarch", "goos", "tags"}, r.Gaps); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectPathScopeAndGaps(t *testing.T) {
	dir := pathFixture(t, map[string]string{"p.go": "package m\n"})
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	r := pathReport(t, dir, "example.com/m", "example.com/m")
	if r.Scope.GOOS == nil || *r.Scope.GOOS != "linux" || r.Scope.GOARCH == nil || *r.Scope.GOARCH != "amd64" || r.Scope.Cgo == nil || *r.Scope.Cgo {
		t.Fatalf("scope = %+v", r.Scope)
	}
	if diff := cmp.Diff([]string{"goVersion", "tags"}, r.Gaps); diff != "" {
		t.Fatal(diff)
	}
}

func TestInspectPathCanceledDuringLoad(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	for _, at := range []int{1, 2} {
		ctx, cancel := context.WithCancel(t.Context())
		p := fakePathPackage(t, dir, "", "package m\nimport _ \"fmt\"\n")
		calls := 0
		_, err := inspectPathWithLoader(ctx, dir, false, productionSelector(p.PkgPath), productionSelector("fmt"), func(*packages.Config, ...string) ([]*packages.Package, error) {
			calls++
			if calls == at {
				cancel()
				return nil, errors.New("marker")
			}
			return []*packages.Package{p}, nil
		})
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("load cancellation %d = %v", at, err)
		}
	}
}
