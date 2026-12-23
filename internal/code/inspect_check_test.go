package code

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

const observedModule = "example.com/m"

// observedModel has two layers and components for the packages a, b and support.
func observedModel() *model.Model {
	return &model.Model{
		Version: 1,
		Module:  observedModule,
		Layers: []model.Layer{
			{ID: "top", Directory: "a", Uses: []string{"low"}},
			{ID: "low", Directory: "low"},
		},
		Components: []model.Component{
			{ID: "a", Packages: []string{observedModule + "/a/..."}, DependsOn: []string{"b"}},
			{ID: "b", Packages: []string{observedModule + "/low/b"}},
			{ID: "c", Packages: []string{observedModule + "/low/c"}},
			{ID: "support", Packages: []string{observedModule + "/low/support"}},
		},
		TestSupport: []string{observedModule + "/low/support"},
	}
}

func observe(t *testing.T, dir string, m *model.Model, query ObservationQuery) Observations {
	t.Helper()
	o, err := Observe(t.Context(), dir, m, "model.yaml", query)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func observedPackage(t *testing.T, o Observations, path, variant string) ObservedPackage {
	t.Helper()
	i := slices.IndexFunc(o.Packages, func(p ObservedPackage) bool { return p.Source.Path == path && p.Source.Variant == variant })
	if i < 0 {
		t.Fatalf("no package %s %s in %+v", path, variant, o.Packages)
	}
	return o.Packages[i]
}

// importRules gives "path:line:column" and the sorted rules of each import.
func importRules(p ObservedPackage) map[string][]string {
	result := map[string][]string{}
	for _, imp := range p.Imports {
		path := "C"
		if imp.To != nil {
			path = imp.To.Path
		}
		rules := []string{}
		for _, f := range imp.Findings {
			rules = append(rules, f.Rule)
		}
		result[path+":"+strconv.Itoa(imp.Line)+":"+strconv.Itoa(imp.Column)] = rules
	}
	return result
}

func TestObserveImportRulesAndSites(t *testing.T) {
	m := observedModel()
	m.Rules = []model.Rule{
		{ID: "no-exec", Description: "No processes.", Fix: "Use a job.", Scope: model.Scope{Layers: []string{"low"}}, ForbidImports: []string{"os/exec"}},
		// This ID is equal to a coverage rule. The finding must stay.
		{ID: finding.UnknownPackage, Description: "No sorting.", Fix: "Sort later.", Scope: model.Scope{Layers: []string{"low"}}, ForbidImports: []string{"sort"}},
	}
	dir := pathFixture(t, map[string]string{
		"a/a.go":           "package a\nimport (_ \"example.com/m/low/b\"; _ \"example.com/m/low/c\")\n",
		"low/b/b.go":       "package b\n//line fake.go:90\nimport (_ \"os/exec\"; _ \"example.com/m/a/x\"; _ \"sort\"; _ \"example.com/m/low/support\"; _ \"os\")\n",
		"low/c/c.go":       "package c\n",
		"low/support/s.go": "package support\n",
		"a/x/x.go":         "package x\n",
	})
	o := observe(t, dir, m, ObservationQuery{})
	want := map[string][]string{observedModule + "/low/b:2:11": {}, observedModule + "/low/c:2:36": {finding.ComponentDependency}}
	if diff := cmp.Diff(want, importRules(observedPackage(t, o, observedModule+"/a", "production"))); diff != "" {
		t.Error(diff)
	}
	b := observedPackage(t, o, observedModule+"/low/b", "production")
	want = map[string][]string{
		"os/exec:3:11":                       {"no-exec"},
		observedModule + "/a/x:3:24":         {finding.ComponentDependency, finding.LayerUse},
		"sort:3:47":                          {finding.UnknownPackage},
		observedModule + "/low/support:3:57": {finding.ComponentDependency, finding.TestSupport},
		"os:3:88":                            {},
	}
	if diff := cmp.Diff(want, importRules(b)); diff != "" {
		t.Error(diff)
	}
	first := finding.Finding{Location: "low/b/b.go:3", Rule: "no-exec", Message: `import of "os/exec" breaks the rule: No processes.`, Fix: "Use a job."}
	if diff := cmp.Diff([]finding.Finding{first}, b.Imports[0].Findings); diff != "" {
		t.Error(diff)
	}
	if b.Imports[0].File != "low/b/b.go" || b.Imports[0].To.Kind != "standard" || b.Imports[0].Module != nil {
		t.Errorf("site = %+v", b.Imports[0])
	}
}

func TestObserveSelectedBuild(t *testing.T) {
	m := observedModel()
	dir := pathFixture(t, map[string]string{
		"a/a_linux.go":       "package a\nimport _ \"example.com/m/low/c\"\n",
		"a/a_windows.go":     "package a\nimport _ \"example.com/m/low/b\"\n",
		"low/b/b.go":         "package b\n",
		"low/c/c.go":         "package c\n",
		"low/other_plan9.go": "package low\n",
	})
	for goos, want := range map[string]map[string][]string{
		"linux":   {observedModule + "/low/c:2:10": {finding.ComponentDependency}},
		"windows": {observedModule + "/low/b:2:10": {}},
	} {
		t.Setenv("GOOS", goos)
		o := observe(t, dir, m, ObservationQuery{})
		if o.Build.GOOS == nil || *o.Build.GOOS != goos || !slices.Contains(o.Gaps, "goVersion") || o.Path != nil {
			t.Errorf("%s: build %+v gaps %v path %v", goos, o.Build, o.Gaps, o.Path)
		}
		if diff := cmp.Diff(want, importRules(observedPackage(t, o, observedModule+"/a", "production"))); diff != "" {
			t.Errorf("%s: %s", goos, diff)
		}
		// The component "support" matches no package. Only the ordinary check reports it.
		for _, p := range o.Packages {
			if len(p.Findings) != 0 || p.Source.Path == observedModule+"/low" {
				t.Errorf("%s: module-wide evidence in %+v", goos, p)
			}
		}
	}
	g, err := Load(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(Check(m, "model.yaml", g), func(f finding.Finding) bool { return f.Rule == finding.UnknownPackage }) {
		t.Error("the ordinary check lost its coverage finding")
	}
}

func TestObserveOwnership(t *testing.T) {
	m := observedModel()
	dir := pathFixture(t, map[string]string{
		"low/free/f.go": "package free\nimport _ \"example.com/m/a\"\n",
		"a/a.go":        "package a\n",
		"out/o.go":      "package out\nimport _ \"example.com/m/a\"\n",
	})
	o := observe(t, dir, m, ObservationQuery{})
	free := observedPackage(t, o, observedModule+"/low/free", "production")
	if free.Owner != nil || len(free.Findings) != 1 || free.Findings[0].Rule != finding.Owner || free.Findings[0].Location != "model.yaml" {
		t.Errorf("free = %+v", free)
	}
	if diff := cmp.Diff(map[string][]string{observedModule + "/a:2:10": {finding.LayerUse}}, importRules(free)); diff != "" {
		t.Error(diff)
	}
	out := observedPackage(t, o, observedModule+"/out", "production")
	if len(out.Findings) != 2 || out.Findings[1].Rule != finding.Layer && out.Findings[0].Rule != finding.Layer {
		t.Errorf("out = %+v", out)
	}
	if a := observedPackage(t, o, observedModule+"/a", "production"); a.Owner == nil || *a.Owner != "a" || a.Findings == nil || a.Imports == nil {
		t.Errorf("a = %+v", a)
	}
	m.Components = nil
	free = observedPackage(t, observe(t, dir, m, ObservationQuery{}), observedModule+"/low/free", "production")
	if free.Owner != nil || len(free.Findings) != 0 {
		t.Errorf("ownership rule without components: %+v", free)
	}
}

func TestObserveVariants(t *testing.T) {
	m := observedModel()
	m.Rules = []model.Rule{{ID: "no-sort", Description: "No sorting.", Fix: "Fix.", Scope: model.Scope{Layers: []string{"low"}}, ForbidImports: []string{"sort"}}}
	dir := pathFixture(t, map[string]string{
		"low/b/b.go":       "package b\nimport _ \"sort\"\n",
		"low/b/b_test.go":  "package b\nimport _ \"sort\"\n",
		"low/b/x_test.go":  "package b_test\nimport (_ \"example.com/m/low/support\"; _ \"example.com/m/low/c\")\n",
		"low/c/c.go":       "package c\n",
		"low/support/s.go": "package support\n",
	})
	o := observe(t, dir, m, ObservationQuery{Tests: true})
	external := observedPackage(t, o, observedModule+"/low/b_test", "external")
	if external.Owner == nil || *external.Owner != "b" || len(external.Findings) != 0 || external.Source.ForTest == nil {
		t.Errorf("external = %+v", external)
	}
	if diff := cmp.Diff(map[string][]string{observedModule + "/low/support:2:11": {}, observedModule + "/low/c:2:42": {finding.ComponentDependency}}, importRules(external)); diff != "" {
		t.Error(diff)
	}
	internal := observedPackage(t, o, observedModule+"/low/b", "internal")
	byFile := map[string]int{}
	for _, imp := range internal.Imports {
		byFile[imp.File] = len(imp.Findings)
	}
	if diff := cmp.Diff(map[string]int{"low/b/b.go": 1, "low/b/b_test.go": 0}, byFile); diff != "" {
		t.Error(diff)
	}
}

// Go and the ordinary check read the test suffix from the name in the package,
// not from the target of a symbolic link.
func TestObserveLinkedTestFiles(t *testing.T) {
	m := observedModel()
	m.Rules = []model.Rule{{ID: "no-sort", Description: "No sorting.", Fix: "Fix.", Scope: model.Scope{Layers: []string{"low"}}, ForbidImports: []string{"sort"}}}
	dir := pathFixture(t, map[string]string{
		"low/b/b.go":                    "package b\n",
		"low/c/c.go":                    "package c\n",
		"low/b/testdata/shared_test.go": "package b\nimport _ \"sort\"\n",
		"low/c/testdata/shared.go":      "package c\nimport _ \"sort\"\n",
	})
	for link, target := range map[string]string{"low/b/link.go": "testdata/shared_test.go", "low/c/link_test.go": "testdata/shared.go"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip("symbolic links are not available")
		}
	}
	o := observe(t, dir, m, ObservationQuery{Tests: true})
	production := observedPackage(t, o, observedModule+"/low/b", "production")
	if diff := cmp.Diff(map[string][]string{"sort:2:10": {"no-sort"}}, importRules(production)); diff != "" {
		t.Error(diff)
	}
	if production.Imports[0].File != "low/b/testdata/shared_test.go" {
		t.Errorf("site = %+v", production.Imports[0])
	}
	if diff := cmp.Diff(map[string][]string{"sort:2:10": {}}, importRules(observedPackage(t, o, observedModule+"/low/c", "internal"))); diff != "" {
		t.Error(diff)
	}
	g, err := Load(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	ordinary := 0
	for _, f := range Check(m, "model.yaml", g) {
		if f.Rule == "no-sort" {
			ordinary++
		}
	}
	if ordinary != 1 {
		t.Errorf("the ordinary check gives %d findings", ordinary)
	}
}

func TestObservePathAgreement(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"a/a.go":     "package a\nimport _ \"example.com/m/low/b\"\n",
		"low/b/b.go": "package b\nimport _ \"example.com/m/low/c\"\n",
		"low/c/c.go": "package c\n",
	})
	a, c := productionSelector(observedModule+"/a"), productionSelector(observedModule+"/low/c")
	for _, q := range []PathQuery{{a, c}, {c, a}, {a, a}} {
		want, err := InspectPath(t.Context(), dir, false, q.From, q.To)
		if err != nil {
			t.Fatal(err)
		}
		o := observe(t, dir, observedModel(), ObservationQuery{Path: &q})
		if diff := cmp.Diff(&want, o.Path); diff != "" {
			t.Error(diff)
		}
	}
	for _, tc := range []struct {
		q    PathQuery
		want error
	}{{PathQuery{productionSelector("missing"), a}, ErrInspectionSource}, {PathQuery{a, productionSelector("missing")}, ErrInspectionTarget}} {
		if o, err := Observe(t.Context(), dir, observedModel(), "model.yaml", ObservationQuery{Path: &tc.q}); !errors.Is(err, tc.want) || !cmp.Equal(o, Observations{}) {
			t.Errorf("observations=%+v error=%v want=%v", o, err, tc.want)
		}
	}
}

func TestObserveForeignPackages(t *testing.T) {
	dir, _ := workspacePathFixture(t)
	m := observedModel()
	m.Layers = append(m.Layers, model.Layer{ID: "root", Directory: "."})
	o := observe(t, dir, m, ObservationQuery{})
	for _, p := range o.Packages {
		if !strings.HasPrefix(p.Source.Path, observedModule) {
			t.Errorf("foreign source %+v", p)
		}
	}
	if root := observedPackage(t, o, observedModule, "production"); len(root.Imports) != 1 || root.Imports[0].To.Kind != "dependency" || *root.Imports[0].Module != "example.com/peer" {
		t.Errorf("root = %+v", root)
	}
}

func TestObserveUnknownModule(t *testing.T) {
	dir, graph := unknownPathGraph(t)
	o, err := observeWithLoader(t.Context(), dir, observedModel(), "model.yaml", ObservationQuery{}, func(*packages.Config, ...string) ([]*packages.Package, error) { return graph, nil })
	if err != nil {
		t.Fatal(err)
	}
	root := observedPackage(t, o, observedModule, "production")
	if !slices.Contains(o.Gaps, "module") || len(root.Imports) != 1 || root.Imports[0].To.Kind != "unknown" || root.Imports[0].Module != nil {
		t.Errorf("gaps %v root %+v", o.Gaps, root)
	}
}

func TestObserveCgoImport(t *testing.T) {
	dir := pathFixture(t, map[string]string{})
	p := fakePathPackage(t, dir, "low/b", "package b\nimport \"C\"\n")
	o, err := observeWithLoader(t.Context(), dir, observedModel(), "model.yaml", ObservationQuery{}, func(*packages.Config, ...string) ([]*packages.Package, error) { return []*packages.Package{p}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(map[string][]string{"C:2:8": {}}, importRules(observedPackage(t, o, observedModule+"/low/b", "production"))); diff != "" {
		t.Error(diff)
	}
}

func TestObserveFailures(t *testing.T) {
	dir := pathFixture(t, map[string]string{"a/a.go": "package a\n"})
	other := observedModel()
	other.Module = "example.com/other"
	broken := pathFixture(t, map[string]string{"a/a.go": "package a\nvar _ = missing\n"})
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	check := func(ctx context.Context, dir string, m *model.Model, want error) {
		t.Helper()
		if o, err := Observe(ctx, dir, m, "model.yaml", ObservationQuery{}); !errors.Is(err, want) || !cmp.Equal(o, Observations{}) {
			t.Errorf("observations=%+v error=%v want=%v", o, err, want)
		}
	}
	check(t.Context(), dir, other, ErrInspectionModule)
	check(canceled, dir, observedModel(), context.Canceled)
	check(t.Context(), broken, observedModel(), ErrInspectionLoad)
	check(t.Context(), t.TempDir(), observedModel(), ErrInspectionRoot)
}
