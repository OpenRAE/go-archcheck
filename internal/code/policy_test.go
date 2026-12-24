package code

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

const policyModule = "example.com/m"

// policyModel has one layer and one component for each directory of the
// fixtures, and the package testkit as test support.
func policyModel(rules ...model.Rule) *model.Model {
	m := &model.Model{Version: 2, Module: policyModule, TestSupport: []string{policyModule + "/testkit/..."}, Rules: rules}
	for _, dir := range []string{"service", "facade", "store", "testkit"} {
		m.Layers = append(m.Layers, model.Layer{ID: dir, Directory: dir})
		m.Components = append(m.Components, model.Component{ID: dir, Packages: []string{policyModule + "/" + dir + "/..."}})
	}
	return m
}

// policyRule applies to the service layer and gives the prohibitions of change.
func policyRule(id string, tests bool, change func(*model.Rule)) model.Rule {
	r := model.Rule{ID: id, Description: " Keep out.\n", Fix: " Use the facade.\n", Scope: model.Scope{Layers: []string{"service"}, TestFiles: tests}}
	change(&r)
	return r
}

func reachRule(id string, tests bool, patterns ...string) model.Rule {
	return policyRule(id, tests, func(r *model.Rule) { r.ForbidReachable = patterns })
}

func methodRule(id string, tests bool, methods ...model.Method) model.Rule {
	return policyRule(id, tests, func(r *model.Rule) { r.ForbidMethods = methods })
}

// requireActive compares the location, the rule and the evidence of each
// finding, in the order that the command prints them.
func requireActive(t *testing.T, dir string, m *model.Model, want ...string) {
	t.Helper()
	findings, err := CheckActive(t.Context(), dir, m)
	if err != nil {
		t.Fatal(err)
	}
	requireFindings(t, findings, want...)
}

func requireFindings(t *testing.T, findings []finding.Finding, want ...string) {
	t.Helper()
	var got []string
	for _, f := range finding.Sort(findings) {
		message, ok := strings.CutSuffix(f.Message, " breaks the rule: Keep out.")
		if !ok || f.Fix != "Use the facade." {
			t.Errorf("finding = %+v, want the description and the fix of the rule", f)
		}
		got = append(got, f.Location+" "+f.Rule+" "+message)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings (-want +got):\n%s", diff)
	}
}

func importing(name string, targets ...string) string {
	var source strings.Builder
	source.WriteString("package " + name + "\n")
	for _, target := range targets {
		source.WriteString("import _ \"" + policyModule + "/" + target + "\"\n")
	}
	return source.String()
}

func TestCheckActiveNoProhibitions(t *testing.T) {
	m := policyModel(policyRule("no-exec", true, func(r *model.Rule) { r.ForbidImports, r.ForbidSymbols = []string{"os/exec"}, []string{"panic"} }))
	got, err := checkActiveWithLoader(t.Context(), t.TempDir(), m, func(*packages.Config, ...string) ([]*packages.Package, error) {
		t.Error("the check loaded packages without a new prohibition")
		return nil, nil
	})
	if err != nil || len(got) != 0 {
		t.Errorf("CheckActive() = %v, %v, want no findings", got, err)
	}
}

func TestCheckActiveSharedLoad(t *testing.T) {
	dir := pathFixture(t, map[string]string{"service/s.go": importing("service", "store"), "store/s.go": "package store\n"})
	method := model.Method{Package: policyModule + "/store", Receiver: "Client", Name: "Delete"}
	for _, tests := range []bool{false, true} {
		m := policyModel(reachRule("a", false, policyModule+"/store"), reachRule("b", false, policyModule+"/facade"), methodRule("c", tests, method),
			policyRule("old", true, func(r *model.Rule) { r.ForbidSymbols = []string{"panic"} }))
		loads := 0
		_, err := checkActiveWithLoader(t.Context(), dir, m, func(c *packages.Config, patterns ...string) ([]*packages.Package, error) {
			loads++
			if c.Tests != tests || !slices.Equal(patterns, []string{"./..."}) || !slices.Contains(c.Env, "GOPACKAGESDRIVER=off") {
				t.Errorf("load = tests %t, patterns %v, want tests %t of ./... without a driver", c.Tests, patterns, tests)
			}
			return load(c, patterns...)
		})
		if err != nil || loads != 1 {
			t.Errorf("CheckActive() made %d loads with error %v, want one load", loads, err)
		}
	}
}

// TestCheckActiveScope checks the source of the first edge or use: its
// layer, its component, test files, test support and external tests.
func TestCheckActiveScope(t *testing.T) {
	use := "import \"" + policyModule + "/store\"\nfunc use(c store.Client) { c.Delete() }\n"
	dir := pathFixture(t, map[string]string{
		"service/s.go":         "package service\n" + use,
		"service/s_test.go":    "package service\nimport \"" + policyModule + "/store\"\nvar _ = store.Client.Delete\n",
		"service/x_test.go":    "package service_test\n" + use,
		"service/kit/kit.go":   "package kit\n" + use,
		"facade/f.go":          "package facade\n" + use,
		"unowned/u.go":         "package unowned\n" + use,
		"store/s.go":           "package store\ntype Client struct{}\nfunc (Client) Delete() {}\n",
		"testkit/unrelated.go": "package testkit\n",
	})
	const production = "service/s.go:3 %[1]s use of example.com/m/store.Client.Delete at service/s.go:3:30"
	both := func(id string, tests bool) model.Rule {
		r := reachRule(id, tests, policyModule+"/store")
		r.ForbidMethods = []model.Method{{Package: policyModule + "/store", Receiver: "Client", Name: "Delete"}}
		return r
	}
	excepted := both("excepted", true)
	excepted.ExceptComponents = []string{"service"}
	elsewhere := both("facade-rule", false)
	elsewhere.Scope.Layers = []string{"facade"}
	elsewhere.ExceptComponents = []string{"service"}
	m := policyModel(both("prod", false), excepted, elsewhere)
	m.TestSupport = append(m.TestSupport, policyModule+"/service/kit")
	path := func(file string) string {
		return "path example.com/m/service -> example.com/m/store at " + file + ":2:8"
	}
	requireActive(t, dir, m,
		"facade/f.go:2 facade-rule path example.com/m/facade -> example.com/m/store at facade/f.go:2:8",
		"facade/f.go:3 facade-rule use of example.com/m/store.Client.Delete at facade/f.go:3:30",
		"service/s.go:2 prod "+path("service/s.go"),
		fmt.Sprintf(production, "prod"),
	)
	m.Rules = []model.Rule{both("all", true)}
	requireActive(t, dir, m,
		"service/kit/kit.go:2 all path example.com/m/service/kit -> example.com/m/store at service/kit/kit.go:2:8",
		"service/kit/kit.go:3 all use of example.com/m/store.Client.Delete at service/kit/kit.go:3:30",
		"service/s.go:2 all "+path("service/s.go"),
		fmt.Sprintf(production, "all"),
		"service/s_test.go:3 all use of example.com/m/store.Client.Delete at service/s_test.go:3:22",
		"service/x_test.go:2 all path example.com/m/service_test -> example.com/m/store at service/x_test.go:2:8",
		"service/x_test.go:3 all use of example.com/m/store.Client.Delete at service/x_test.go:3:30",
	)
}

func TestCheckActiveCancellationRetry(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"service/s.go": "package service\nimport \"example.com/m/store\"\nvar _ = store.Client.Delete\n",
		"store/s.go":   "package store\ntype Client struct{}\nfunc (Client) Delete() {}\n",
	})
	rule := reachRule("both", false, policyModule+"/store")
	rule.ForbidMethods = []model.Method{{Package: policyModule + "/store", Receiver: "Client", Name: "Delete"}}
	m := policyModel(rule)
	roots, err := load(&packages.Config{Context: t.Context(), Dir: dir, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, "./...")
	if err != nil {
		t.Fatal(err)
	}
	completed := false
	for at := 1; at < 1000 && !completed; at++ {
		got, err := checkActiveWithLoader(&checkpointContext{remaining: at, done: make(chan struct{})}, dir, m, graphLoader(roots))
		if err != nil && (!errors.Is(err, context.Canceled) || got != nil) {
			t.Fatalf("checkpoint %d = %v, %v, want only context.Canceled", at, got, err)
		}
		completed = err == nil
		if completed && len(got) != 2 {
			t.Fatalf("checkpoint %d = %v, want the complete result", at, got)
		}
	}
	if !completed {
		t.Fatal("no checkpoint gave a complete result")
	}
	requireActive(t, dir, m,
		"service/s.go:2 both path example.com/m/service -> example.com/m/store at service/s.go:2:8",
		"service/s.go:3 both use of example.com/m/store.Client.Delete at service/s.go:3:22",
	)
}

// serviceLoader changes the evidence of the service package after the load.
func serviceLoader(change func(*packages.Package)) inspectionLoader {
	return func(c *packages.Config, patterns ...string) ([]*packages.Package, error) {
		roots, err := load(c, patterns...)
		for _, p := range roots {
			if change != nil && p.PkgPath == policyModule+"/service" {
				change(p)
			}
		}
		return roots, err
	}
}

func TestCheckActiveDependencyEvidence(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"service/s.go": "package service\nimport \"bytes\"\nfunc use(b *bytes.Buffer) { b.Reset() }\n",
	})
	m := policyModel(methodRule("method", false, model.Method{Package: "bytes", Receiver: "Buffer", Name: "Reset"}))
	for name, tc := range map[string]struct {
		change func(dependency *packages.Package)
		want   int
		err    error
	}{
		"complete":      {func(*packages.Package) {}, 1, nil},
		"no file names": {func(p *packages.Package) { p.GoFiles = nil }, 1, nil},
		"no types":      {func(p *packages.Package) { p.Types = nil }, 0, ErrInspectionIncomplete},
		"ill-typed":     {func(p *packages.Package) { p.IllTyped = true }, 0, ErrInspectionIncomplete},
	} {
		t.Run(name, func(t *testing.T) {
			loader := serviceLoader(func(service *packages.Package) { tc.change(service.Imports["bytes"]) })
			got, err := checkActiveWithLoader(t.Context(), dir, m, loader)
			if !errors.Is(err, tc.err) || len(got) != tc.want {
				t.Errorf("CheckActive() = %v, %v, want %d findings and error %v", got, err, tc.want, tc.err)
			}
		})
	}
}

func TestCheckActiveIncompleteEvidence(t *testing.T) {
	m := policyModel(reachRule("path", false, policyModule+"/store"), methodRule("method", false, model.Method{Package: policyModule + "/store", Receiver: "Client", Name: "Delete"}))
	for name, tc := range map[string]struct {
		files  map[string]string
		change func(service *packages.Package)
		want   error
	}{
		"no module":       {nil, nil, ErrInspectionRoot},
		"type error":      {map[string]string{"service/s.go": "package service\nvar _ = missing\n"}, nil, ErrInspectionLoad},
		"no import":       {nil, func(p *packages.Package) { clear(p.Imports) }, ErrInspectionIncomplete},
		"ill-typed":       {nil, func(p *packages.Package) { p.IllTyped = true }, ErrInspectionIncomplete},
		"no selections":   {nil, func(p *packages.Package) { p.TypesInfo.Selections = nil }, ErrInspectionIncomplete},
		"empty selection": {nil, func(p *packages.Package) { clear(p.TypesInfo.Selections) }, ErrInspectionIncomplete},
		"no uses":         {nil, func(p *packages.Package) { clear(p.TypesInfo.Uses) }, ErrInspectionIncomplete},
		"no syntax":       {nil, func(p *packages.Package) { p.Syntax = nil }, ErrInspectionIncomplete},
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{
				"service/s.go": "package service\nimport \"example.com/m/store\"\nvar _ = store.Client.Delete\n",
				"store/s.go":   "package store\ntype Client struct{}\nfunc (Client) Delete() {}\n",
			}
			maps.Copy(files, tc.files)
			dir := pathFixture(t, files)
			if name == "no module" {
				dir = t.TempDir()
			}
			got, err := checkActiveWithLoader(t.Context(), dir, m, serviceLoader(tc.change))
			if !errors.Is(err, tc.want) || err.Error() != tc.want.Error() || got != nil {
				t.Errorf("CheckActive() = %v, %v, want only %v", got, err, tc.want)
			}
		})
	}
}

func TestPolicyReachable(t *testing.T) {
	const store = policyModule + "/store"
	dir := pathFixture(t, map[string]string{
		"service/s.go":       importing("service", "facade", "service/b", "service/a"),
		"service/a/a.go":     importing("a", "store/deep"),
		"service/b/b.go":     importing("b", "store/deep", "store"),
		"facade/f.go":        importing("facade", "facade/inner"),
		"facade/inner/i.go":  importing("inner", "store"),
		"store/s.go":         "package store\n",
		"store/deep/d.go":    "package deep\n",
		"storehouse/s.go":    "package storehouse\n",
		"service/none/n.go":  importing("none", "storehouse"),
		"service/line/li.go": "package line\n//line /private/x.go:900\nimport _ \"example.com/m/store\"\n",
	})
	// The first source gives a shortest path through b, which imports the
	// store directly. For the deep package, a sorts before b.
	want := []string{
		"service/a/a.go:2 r path example.com/m/service/a -> example.com/m/store/deep at service/a/a.go:2:10",
		"service/b/b.go:2 r path example.com/m/service/b -> example.com/m/store/deep at service/b/b.go:2:10",
		"service/b/b.go:3 r path example.com/m/service/b -> example.com/m/store at service/b/b.go:3:10",
		"service/line/li.go:3 r path example.com/m/service/line -> example.com/m/store at service/line/li.go:3:10",
		"service/s.go:3 r path example.com/m/service -> example.com/m/service/b at service/s.go:3:10 -> example.com/m/store at service/b/b.go:3:10",
		"service/s.go:4 r path example.com/m/service -> example.com/m/service/a at service/s.go:4:10 -> example.com/m/store/deep at service/a/a.go:2:10",
	}
	for range 3 {
		requireActive(t, dir, policyModel(reachRule("r", false, store+"/...", store, store+"/deep")), want...)
	}
	// An indirect path crosses a component outside the scope, and the source
	// itself matches no pattern without an import.
	facade := reachRule("f", false, store, policyModule+"/facade")
	facade.Scope.Layers = []string{"facade"}
	requireActive(t, dir, policyModel(facade),
		"facade/f.go:2 f path example.com/m/facade -> example.com/m/facade/inner at facade/f.go:2:10 -> example.com/m/store at facade/inner/i.go:2:10",
		"facade/inner/i.go:2 f path example.com/m/facade/inner -> example.com/m/store at facade/inner/i.go:2:10",
	)
	requireActive(t, dir, policyModel(reachRule("absent", false, policyModule+"/absent/...")))
}

// TestPolicyReachableProductionPath checks that a shorter path through test
// support neither counts for a production rule nor hides a longer path.
func TestPolicyReachableProductionPath(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"service/s.go":      importing("service", "testkit", "facade"),
		"testkit/k.go":      importing("testkit", "store"),
		"facade/f.go":       importing("facade", "facade/inner"),
		"facade/inner/i.go": importing("inner", "store"),
		"store/s.go":        "package store\n",
	})
	long := "path example.com/m/service -> example.com/m/facade at service/s.go:3:10 -> example.com/m/facade/inner at facade/f.go:2:10 -> example.com/m/store at facade/inner/i.go:2:10"
	short := "path example.com/m/service -> example.com/m/testkit at service/s.go:2:10 -> example.com/m/store at testkit/k.go:2:10"
	m := policyModel(reachRule("prod", false, policyModule+"/store"), reachRule("tests", true, policyModule+"/store"))
	requireActive(t, dir, m, "service/s.go:2 tests "+short, "service/s.go:3 prod "+long)
	// A production import of test support itself is an ordinary edge.
	requireActive(t, dir, policyModel(reachRule("kit", false, policyModule+"/testkit")),
		"service/s.go:2 kit path example.com/m/service -> example.com/m/testkit at service/s.go:2:10")
}

// TestPolicyReachableVariants checks that a path stays in the copies that one
// test binary links.
func TestPolicyReachableVariants(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"service/s.go":      "package service\n",
		"service/x_test.go": importing("service_test", "facade"),
		"facade/f.go":       importing("facade", "service"),
		"store/s.go":        "package store\n",
		"store/s_test.go":   importing("store", "testkit"),
		"testkit/k.go":      "package testkit\n",
		"service/i_test.go": importing("service", "store"),
	})
	// The external test reaches the internal copy of the service, whose test
	// file imports the store. The test file of the store is in another binary.
	m := policyModel(reachRule("tests", true, policyModule+"/store", policyModule+"/testkit"))
	requireActive(t, dir, m,
		"service/i_test.go:2 tests path example.com/m/service -> example.com/m/store at service/i_test.go:2:10",
		"service/x_test.go:2 tests path example.com/m/service_test -> example.com/m/facade at service/x_test.go:2:10 -> example.com/m/service at facade/f.go:2:10 -> example.com/m/store at service/i_test.go:2:10",
	)
	m.Rules[0].Scope.TestFiles = false
	requireActive(t, dir, m)
}

func TestPolicyReachableExclusiveBuilds(t *testing.T) {
	files := map[string]string{
		"service/s.go":              importing("service", "facade"),
		"facade/f_linux.go":         importing("facade", "facade/inner"),
		"facade/f_windows.go":       "package facade\n",
		"facade/inner/i_linux.go":   "package inner\n",
		"facade/inner/i_windows.go": importing("inner", "store"),
		"store/s.go":                "package store\n",
	}
	dir := pathFixture(t, files)
	m := policyModel(reachRule("r", false, policyModule+"/store"))
	for _, goos := range []string{"linux", "windows"} {
		t.Setenv("GOOS", goos)
		requireActive(t, dir, m)
	}
	writeFiles(t, dir, map[string]string{"facade/inner/i_linux.go": importing("inner", "store")})
	requireActive(t, dir, m)
	t.Setenv("GOOS", "linux")
	requireActive(t, dir, m, "service/s.go:2 r path example.com/m/service -> example.com/m/facade at service/s.go:2:10 -> example.com/m/facade/inner at facade/f_linux.go:2:10 -> example.com/m/store at facade/inner/i_linux.go:2:10")
}

func TestPolicyReachableForeignModule(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.work":               "go 1.27.0\nuse (\n ./selected\n ./peer\n)\n",
		"selected/go.mod":       "module example.com/m\n\ngo 1.27.0\n",
		"selected/service/s.go": "package service\nimport _ \"example.com/m/peer\"\n",
		"selected/store/s.go":   "package store\n",
		"peer/go.mod":           "module example.com/m/peer\n\ngo 1.27.0\n",
		"peer/p.go":             "package peer\nimport _ \"example.com/m/store\"\n",
	})
	t.Setenv("GOWORK", dir+"/go.work")
	// The peer has a path below the module, but it is another module.
	requireActive(t, dir+"/selected", policyModel(reachRule("r", false, policyModule+"/...")))
}

func TestPolicyMethod(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"store/s.go": `package store
type Client struct{}
func (Client) Get() {}
func (*Client) Delete() {}
type Alias = Client
type Wrapper struct{ *Client }
type Box[T any] struct{}
func (*Box[T]) Put(T) {}
type Remover interface{ Delete() }
type Wide interface{ Remover }
`,
		"service/s.go": `package service
import (
	"bytes"
	"example.com/m/store"
)
func use(c *store.Client, a store.Alias, w store.Wrapper, r store.Remover, wide store.Wide, b *store.Box[int], buf *bytes.Buffer) {
	c.Get()
	c.Delete()
	a.Delete()
	w.Delete()
	f := w.Delete; f()
	_ = (*store.Client).Delete
	r.Delete()
	wide.Delete()
	b.Put(1)
	buf.Reset(); buf.Reset()
}
`,
	})
	const file = "service/s.go"
	for _, tc := range []struct {
		pkg, receiver, name string
		sites               []string
	}{
		{policyModule + "/store", "Client", "Get", []string{"7:4"}},
		{policyModule + "/store", "Client", "Delete", []string{"10:4", "11:9", "12:22", "8:4", "9:4"}},
		{policyModule + "/store", "Remover", "Delete", []string{"13:4", "14:7"}},
		{policyModule + "/store", "Box", "Put", []string{"15:4"}},
		{"bytes", "Buffer", "Reset", []string{"16:19", "16:6"}},
	} {
		method := model.Method{Package: tc.pkg, Receiver: tc.receiver, Name: tc.name}
		var want []string
		for _, id := range []string{"one", "two"} {
			for _, site := range tc.sites {
				line, _, _ := strings.Cut(site, ":")
				want = append(want, fmt.Sprintf("%s:%s %s use of %s at %s:%s", file, line, id, method, file, site))
			}
		}
		slices.SortStableFunc(want, func(a, b string) int {
			return strings.Compare(strings.Join(strings.Fields(a)[:2], "\x00"), strings.Join(strings.Fields(b)[:2], "\x00"))
		})
		// Two rules can forbid the same method.
		other := model.Method{Package: policyModule + "/store", Receiver: "Client", Name: "Absent"}
		requireActive(t, dir, policyModel(methodRule("one", false, method), methodRule("two", false, other, method)), want...)
	}
}

func TestPolicyMethodDistinctReceivers(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"store/s.go":   "package store\ntype A struct{}\nfunc (A) Delete() {}\ntype B struct{}\nfunc (B) Delete() {}\n",
		"facade/f.go":  "package facade\ntype A struct{}\nfunc (A) Delete() {}\n",
		"service/s.go": "package service\nimport (\"example.com/m/facade\"; \"example.com/m/store\")\nfunc use(a store.A, b store.B, f facade.A) {\n\ta.Delete()\n\tb.Delete()\n\tf.Delete()\n}\n",
	})
	requireActive(t, dir, policyModel(methodRule("r", false, model.Method{Package: policyModule + "/store", Receiver: "B", Name: "Delete"})),
		"service/s.go:5 r use of example.com/m/store.B.Delete at service/s.go:5:4")
}

// TestPolicyMethodAbsentDeclaration checks that a method that the complete
// build does not declare gives no finding.
func TestPolicyMethodAbsentDeclaration(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"store/s.go":   "package store\ntype A struct{}\nfunc (A) Delete() {}\ntype Embeds struct{ A }\ntype Alias = A\n",
		"service/s.go": "package service\nimport \"example.com/m/store\"\nfunc use(a store.A) { a.Delete() }\n",
	})
	store := policyModule + "/store"
	requireActive(t, dir, policyModel(methodRule("r", false,
		model.Method{Package: "example.com/absent", Receiver: "A", Name: "Delete"},
		model.Method{Package: store, Receiver: "Absent", Name: "Delete"},
		model.Method{Package: store, Receiver: "A", Name: "Absent"},
		model.Method{Package: store, Receiver: "Embeds", Name: "Delete"},
		model.Method{Package: store, Receiver: "Alias", Name: "Delete"},
	)))
}

// TestPolicyMethodCgoSyntaxGap checks that a source without original typed
// syntax stops a method rule only when the rule applies to the source.
func TestPolicyMethodCgoSyntaxGap(t *testing.T) {
	dir := pathFixture(t, map[string]string{
		"store/s.go":   "package store\n/* int number = 1; */\nimport \"C\"\ntype A struct{}\nfunc (A) Delete() { _ = C.number }\n",
		"service/s.go": "package service\nimport \"example.com/m/store\"\nfunc use(a store.A) { a.Delete() }\n",
	})
	t.Setenv("CGO_ENABLED", "1")
	rule := methodRule("r", false, model.Method{Package: policyModule + "/store", Receiver: "A", Name: "Delete"})
	requireActive(t, dir, policyModel(rule), "service/s.go:3 r use of example.com/m/store.A.Delete at service/s.go:3:25")
	rule.Scope.Layers = []string{"service", "store"}
	got, err := CheckActive(t.Context(), dir, policyModel(rule))
	if !errors.Is(err, ErrInspectionIncomplete) || got != nil {
		t.Errorf("CheckActive() = %v, %v, want only %v", got, err, ErrInspectionIncomplete)
	}
	rule.ForbidMethods, rule.ForbidReachable = nil, []string{policyModule + "/store"}
	requireActive(t, dir, policyModel(rule), "service/s.go:2 r path example.com/m/service -> example.com/m/store at service/s.go:2:8")
}
