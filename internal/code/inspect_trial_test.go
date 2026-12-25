package code

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// trialBuild gives a complete production build. Each import has the form
// "from>to" with package names below the test module. Its line is its position.
func trialBuild(imports ...string) Inspection {
	files := map[string][]InspectionImport{}
	for i, imp := range imports {
		from, to, _ := strings.Cut(imp, ">")
		files[from] = append(files[from], InspectionImport{
			Path: testModule + to, Kind: inspectionMain, Module: new("example.com/m"), Line: new(i + 1), Column: new(8),
		})
		if _, ok := files[to]; !ok {
			files[to] = []InspectionImport{}
		}
	}
	build := Inspection{Version: "1", Scope: completeReport(nil, nil).Scope, Gaps: []string{}}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		build.Packages = append(build.Packages, InspectionPackage{
			Path: testModule + name, Name: "p", Variant: productionVariant,
			Files: []InspectionFile{{Path: new(name + ".go"), Imports: files[name]}},
		})
	}
	return build
}

// trialModel has one layer. Each owner has the form "component=package,package".
// Every component can depend on api, so only the dependencies on others give findings.
func trialModel(owners ...string) *model.Model {
	m := &model.Model{
		Version: 1, Module: "example.com/m", TestSupport: []string{testModule + "p/kit", testModule + "p/tool/..."},
		Layers: []model.Layer{{ID: "core", Directory: "p"}},
	}
	for _, owner := range owners {
		id, packages, _ := strings.Cut(owner, "=")
		c := model.Component{ID: id, DependsOn: []string{"api"}}
		for name := range strings.SplitSeq(packages, ",") {
			c.Packages = append(c.Packages, testModule+"p/"+name)
		}
		m.Components = append(m.Components, c)
	}
	return m
}

func apiAndStore() *model.Model { return trialModel("api=client,jobs,types", "store=store") }

func omit(from, to string) Trial {
	return Trial{From: "api", To: "store", OmitFrom: testModule + "p/" + from, OmitTo: testModule + "p/" + to}
}

func runTrial(t *testing.T, build Inspection, m *model.Model, trial Trial) ComponentTrial {
	t.Helper()
	r, err := tryComponents(t.Context(), build, m, trial)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func edgeNames(edges []ComponentEdge) string {
	names := make([]string, 0, len(edges))
	for _, e := range edges {
		names = append(names, e.From+">"+e.To)
	}
	return strings.Join(names, " ")
}

// apiFinding is the finding of a dependency of api on store that the model does not list.
func apiFinding(location, pkg string) finding.Finding {
	return finding.Finding{
		Location: location, Rule: finding.ComponentDependency,
		Message: `component "api" imports "` + testModule + "p/" + pkg + `" of component "store", but the model does not list that dependency`,
		Fix:     `Use a component that "api" depends on, or add the dependency in a design step.`,
	}
}

func TestTrialRemainingPair(t *testing.T) {
	r := runTrial(t, trialBuild("p/client>p/store", "p/client>p/store", "p/jobs>p/store", "p/store>p/types"), apiAndStore(), omit("client", "store"))
	client := ComponentImport{From: testModule + "p/client", To: testModule + "p/store", Sites: componentSites("p/client.go", [2]int{1, 8}, [2]int{2, 8})}
	jobs, back := testImport("p/jobs", "p/store", 3), testEdge("store", "api", testImport("p/store", "p/types", 4))
	wantDiff(t, "header", []string{"component-trial", "1"}, []string{r.Query, r.Version})
	wantDiff(t, "assumption", TrialAssumption{Omitted: &client}, r.Assumption)
	wantDiff(t, "imports", ImportChanges{Added: []ComponentImport{}, Removed: []ComponentImport{client}}, r.Imports)
	wantDiff(t, "edges", EdgeChanges{Added: []ExplainedEdge{}, Removed: []ComponentEdge{}}, r.Edges)
	wantDiff(t, "support", []SupportChange{{From: "api", To: "store", Added: []ComponentImport{}, Removed: []ComponentImport{client}}}, r.Support)
	wantDiff(t, "cycle", &TrialCycle{
		From: "api", To: "store",
		Before: CycleWitness{Found: true, Sites: 4, ForwardPath: []ComponentEdge{testEdge("api", "store", client, jobs)}, ReturnPath: []ComponentEdge{back}},
		After:  CycleWitness{Found: true, Sites: 2, ForwardPath: []ComponentEdge{testEdge("api", "store", jobs)}, ReturnPath: []ComponentEdge{back}},
	}, r.Cycle)
	wantDiff(t, "permissions", PolicyChanges{Added: []PolicyEntry{}, Removed: []PolicyEntry{}}, r.Permissions)
}

func TestTrialAlternatePath(t *testing.T) {
	m := trialModel("api=client", "queue=queue", "store=store")
	build := trialBuild("p/client>p/store", "p/client>p/queue", "p/queue>p/store", "p/store>p/client")
	r := runTrial(t, build, m, omit("client", "store"))
	wantDiff(t, "removed edges", "api>store", edgeNames(r.Edges.Removed))
	wantDiff(t, "before", "api>store", edgeNames(r.Cycle.Before.ForwardPath))
	wantDiff(t, "after", "api>queue queue>store", edgeNames(r.Cycle.After.ForwardPath))
	if !r.Cycle.After.Found || r.Cycle.After.Sites != 3 || len(r.Support) != 0 || r.Support == nil {
		t.Errorf("alternate path = %+v, %v", r.Cycle.After, r.Support)
	}
	// Both paths of this cycle use the dependency of b on c, and its site counts one time.
	m = trialModel("a=a", "b=b", "c=c", "d=d")
	build = trialBuild("p/a>p/d", "p/a>p/b", "p/b>p/c", "p/c>p/d", "p/d>p/b", "p/c>p/a")
	r = runTrial(t, build, m, Trial{From: "a", To: "d", OmitFrom: testModule + "p/a", OmitTo: testModule + "p/d"})
	wantDiff(t, "return path", "d>b b>c c>a", edgeNames(r.Cycle.After.ReturnPath))
	wantDiff(t, "forward path", "a>b b>c c>d", edgeNames(r.Cycle.After.ForwardPath))
	wantDiff(t, "distinct sites", 5, r.Cycle.After.Sites)
}

func TestTrialRemoval(t *testing.T) {
	r := runTrial(t, trialBuild("p/client>p/store", "p/store>p/types"), apiAndStore(), omit("client", "store"))
	wantDiff(t, "removed edges", "api>store", edgeNames(r.Edges.Removed))
	wantDiff(t, "after", CycleWitness{
		Sites: 1, ForwardPath: []ComponentEdge{}, ReturnPath: []ComponentEdge{testEdge("store", "api", testImport("p/store", "p/types", 2))},
	}, r.Cycle.After)
	wantDiff(t, "findings", FindingChanges{
		Added: []finding.Finding{}, Removed: []finding.Finding{apiFinding("p/client.go:1", "store")},
	}, r.Findings)
}

func TestTrialOwnerChange(t *testing.T) {
	m := trialModel("api=client,shared", "jobs=jobs", "store=store")
	proposed := trialModel("api=client", "jobs=jobs", "store=store,shared")
	build := trialBuild("p/client>p/shared", "p/client>p/store", "p/shared>p/store", "p/jobs>p/store", "p/store>p/client")
	r := runTrial(t, build, m, Trial{From: "api", To: "store", Model: proposed, ModelName: "next.yaml"})
	wantDiff(t, "assumption", TrialAssumption{Model: new("next.yaml")}, r.Assumption)
	wantDiff(t, "reassigned", []ComponentReassignment{{testModule + "p/shared", "api", "store"}}, r.Packages.Reassigned)
	wantDiff(t, "imports", ImportChanges{Added: []ComponentImport{}, Removed: []ComponentImport{}}, r.Imports)
	// The retained dependency gains one pair and loses a different one.
	wantDiff(t, "support", []SupportChange{{
		From: "api", To: "store", Added: []ComponentImport{testImport("p/client", "p/shared", 1)}, Removed: []ComponentImport{testImport("p/shared", "p/store", 3)},
	}}, r.Support)
	// The finding of jobs is in both views, so it is absent.
	wantDiff(t, "findings", FindingChanges{
		Added:   []finding.Finding{apiFinding("p/client.go:1", "shared")},
		Removed: []finding.Finding{apiFinding("p/shared.go:3", "store")},
	}, r.Findings)
	// A new dependency is an added edge and not a change of support.
	r = runTrial(t, build, m, Trial{Model: trialModel("api=client", "jobs=jobs,shared", "store=store")})
	if len(r.Edges.Added) != 1 || r.Edges.Added[0].Edge.To != "jobs" || len(r.Support) != 2 {
		t.Errorf("new dependency = %+v, %+v", r.Edges.Added, r.Support)
	}
	// Without a selected dependency, no cycle is in the report.
	if r = runTrial(t, build, m, Trial{Model: proposed, ModelName: "next.yaml"}); r.Cycle != nil {
		t.Errorf("cycle = %+v", r.Cycle)
	}
}

func TestTrialPermissionGrant(t *testing.T) {
	granted := apiAndStore()
	granted.Components[0].DependsOn = []string{"store"}
	r := runTrial(t, trialBuild("p/client>p/store"), apiAndStore(), Trial{Model: granted, ModelName: "next.yaml"})
	wantDiff(t, "permissions", PolicyChanges{
		Added:   []PolicyEntry{{"components.depends_on", "api", "store"}},
		Removed: []PolicyEntry{{"components.depends_on", "api", "api"}},
	}, r.Permissions)
	wantDiff(t, "findings", []finding.Finding{apiFinding("p/client.go:1", "store")}, r.Findings.Removed)
	if len(r.Imports.Removed)+len(r.Edges.Removed) != 0 {
		t.Errorf("a grant removed a dependency: %+v, %+v", r.Imports, r.Edges)
	}
}

func ruleModel() *model.Model {
	m := apiAndStore()
	m.Rules = []model.Rule{{ID: "no-store", Description: "Text.", Fix: "Fix.", Scope: model.Scope{Layers: []string{"core"}, TestFiles: true},
		ExceptComponents: []string{"store"}, ForbidImports: []string{testModule + "p/store"}}}
	return m
}

// ruleEntries gives the complete rule of ruleModel with an ID and an exception.
func ruleEntries(id, exception string) []PolicyEntry {
	return []PolicyEntry{
		{"rules.except_components", id, exception},
		{"rules.forbid_imports", id, testModule + "p/store"},
		{"rules.scope.layers", id, "core"},
		{"rules.scope.test_files", id, "true"},
	}
}

// A rule that only one model has is one restriction with its exceptions. No
// entry of a dropped rule can look like a removed permission.
func TestTrialRuleChange(t *testing.T) {
	none := PolicyChanges{Added: []PolicyEntry{}, Removed: []PolicyEntry{}}
	build := trialBuild("p/client>p/store")
	r := runTrial(t, build, ruleModel(), Trial{Model: apiAndStore(), ModelName: "next.yaml"})
	wantDiff(t, "dropped rule", PolicyChanges{Added: []PolicyEntry{}, Removed: ruleEntries("no-store", "store")}, r.Restrictions)
	wantDiff(t, "permissions of a dropped rule", none, r.Permissions)
	if len(r.Findings.Added) != 0 || len(r.Findings.Removed) != 1 || r.Findings.Removed[0].Rule != "no-store" {
		t.Errorf("findings of a dropped rule = %+v", r.Findings)
	}
	r = runTrial(t, build, apiAndStore(), Trial{Model: ruleModel(), ModelName: "next.yaml"})
	wantDiff(t, "new rule", PolicyChanges{Added: ruleEntries("no-store", "store"), Removed: []PolicyEntry{}}, r.Restrictions)
	wantDiff(t, "permissions of a new rule", none, r.Permissions)

	renamed := ruleModel()
	renamed.Rules[0].ID, renamed.Rules[0].ExceptComponents = "store-ban", []string{"api"}
	r = runTrial(t, build, ruleModel(), Trial{Model: renamed, ModelName: "next.yaml"})
	wantDiff(t, "renamed rule", PolicyChanges{Added: ruleEntries("store-ban", "api"), Removed: ruleEntries("no-store", "store")}, r.Restrictions)
	wantDiff(t, "permissions of a renamed rule", none, r.Permissions)

	excepted := ruleModel()
	excepted.Rules[0].ExceptComponents = []string{"api", "store"}
	r = runTrial(t, build, ruleModel(), Trial{Model: excepted, ModelName: "next.yaml"})
	wantDiff(t, "restrictions of a new exception", none, r.Restrictions)
	wantDiff(t, "new exception", PolicyChanges{Added: []PolicyEntry{{"rules.except_components", "no-store", "api"}}, Removed: []PolicyEntry{}}, r.Permissions)
}

func TestTrialPolicyFields(t *testing.T) {
	m := &model.Model{
		Layers:      []model.Layer{{ID: "l", Directory: "d", Uses: []string{"u2", "u1"}, External: []model.External{{Path: "e", Reason: "Text."}}, Isolated: true}},
		Components:  []model.Component{{ID: "c", DependsOn: []string{"o"}, Modules: []string{"mod"}, Packages: []string{"p"}}},
		TestModules: []string{"tm"},
		Rules: []model.Rule{{
			ID: "r", Description: "Text.", Scope: model.Scope{Layers: []string{"l"}, TestFiles: true}, ExceptComponents: []string{"c"},
			ForbidImports: []string{"i"}, ForbidSymbols: []string{"s"}, ForbidReachable: []string{"a"},
			ForbidMethods: []model.Method{{Package: "p", Receiver: "R", Name: "M"}},
		}},
	}
	wantDiff(t, "permissions", []PolicyEntry{
		{"components.depends_on", "c", "o"}, {"components.modules", "c", "mod"},
		{"layers.directory", "l", "d"}, {"layers.external", "l", "e"}, {"layers.uses", "l", "u1"}, {"layers.uses", "l", "u2"},
		{"rules.except_components", "r", "c"}, {"test_modules", "", "tm"},
	}, permissions(m, m))
	wantDiff(t, "restrictions", []PolicyEntry{
		{"layers.isolated", "l", "true"}, {"rules.forbid_imports", "r", "i"}, {"rules.forbid_methods", "r", "p.R.M"},
		{"rules.forbid_reachable", "r", "a"}, {"rules.forbid_symbols", "r", "s"}, {"rules.scope.layers", "r", "l"}, {"rules.scope.test_files", "r", "true"},
	}, restrictions(m, m))
	m.Layers[0].Isolated, m.Rules[0].Scope.TestFiles = false, false
	for _, e := range restrictions(m, m) {
		if e.Value == "false" {
			t.Errorf("an absent restriction has the entry %+v", e)
		}
	}
}

func TestTrialInternalAndSupportPairs(t *testing.T) {
	build := trialBuild("p/client>p/types", "p/client>p/kit")
	r := runTrial(t, build, apiAndStore(), Trial{OmitFrom: testModule + "p/client", OmitTo: testModule + "p/types"})
	wantDiff(t, "internal import", []ComponentImport{testImport("p/client", "p/types", 1)}, r.Imports.Removed)
	r = runTrial(t, build, apiAndStore(), Trial{OmitFrom: testModule + "p/client", OmitTo: testModule + "p/kit"})
	if len(r.Imports.Removed) != 0 || len(r.Findings.Removed) != 1 || r.Findings.Removed[0].Rule != finding.TestSupport {
		t.Errorf("test support import = %+v, %+v", r.Imports, r.Findings)
	}
}

// checkTrialError requires the error and no part of a report.
func checkTrialError(t *testing.T, name string, build Inspection, m *model.Model, trial Trial, want error) {
	t.Helper()
	r, err := tryComponents(t.Context(), build, m, trial)
	if !errors.Is(err, want) || !cmp.Equal(r, ComponentTrial{}) {
		t.Errorf("%s = %+v, %v; want %v", name, r, err, want)
	}
}

func TestTrialStaleSelection(t *testing.T) {
	build := trialBuild("p/client>p/store", "p/store>p/types")
	imports := &build.Packages[0].Files[0].Imports
	*imports = append(*imports,
		InspectionImport{Path: "fmt", Kind: standardImportKind, Line: new(8), Column: new(8)},
		InspectionImport{Path: "example.org/dep", Kind: dependencyImportKind, Module: new("example.org/dep"), Line: new(9), Column: new(8)})
	checkTrialError(t, "absent import", build, apiAndStore(), omit("jobs", "store"), ErrPackageImport)
	checkTrialError(t, "reversed import", build, apiAndStore(), omit("store", "client"), ErrPackageImport)
	for _, target := range []string{"fmt", "example.org/dep"} {
		checkTrialError(t, target, build, apiAndStore(), Trial{OmitFrom: testModule + "p/client", OmitTo: target}, ErrPackageImport)
	}
	trial := omit("client", "store")
	trial.To = "api"
	checkTrialError(t, "absent edge", build, apiAndStore(), trial, ErrComponentEdge)
}

func TestTrialIncompleteBuild(t *testing.T) {
	for want, change := range map[string]func(*Inspection){
		"unknown goVersion": func(r *Inspection) { r.Scope.GoVersion = nil },
		"unknown goos":      func(r *Inspection) { r.Scope.GOOS = nil },
		"unknown goarch":    func(r *Inspection) { r.Scope.GOARCH = nil },
		"unknown tags":      func(r *Inspection) { r.Scope.Tags = nil },
		"unknown cgo":       func(r *Inspection) { r.Scope.Cgo = nil },
		"evidence gap":      func(r *Inspection) { r.Gaps = []string{"module"} },
	} {
		build := trialBuild("p/client>p/store", "p/store>p/types")
		change(&build)
		// An incomplete build cannot show that a selection is absent.
		for _, trial := range []Trial{omit("client", "store"), omit("jobs", "store"), {From: "store", To: "store", Model: apiAndStore()}} {
			checkTrialError(t, want, build, apiAndStore(), trial, ComparisonError("current report is incomplete: "+want))
		}
	}
	build := trialBuild("p/client>p/kit")
	build.Packages[0].Files[0].Imports[0].Line = nil
	checkTrialError(t, "import without a line", build, apiAndStore(), Trial{OmitFrom: testModule + "p/client", OmitTo: testModule + "p/kit"}, ErrInspectionIncomplete)
	checkTrialError(t, "finding without a line", build, apiAndStore(), Trial{Model: apiAndStore()}, ErrInspectionIncomplete)
}

func TestTrialIncompatibleModel(t *testing.T) {
	for want, change := range map[string]func(*model.Model){
		"version":      func(m *model.Model) { m.Version = 2 },
		"module":       func(m *model.Model) { m.Module = "example.com/other" },
		"test_support": func(m *model.Model) { m.TestSupport = m.TestSupport[:1] },
	} {
		proposed := apiAndStore()
		change(proposed)
		// The directory does not exist, so this check precedes the load.
		_, err := TryComponents(t.Context(), "/no/such/dir", apiAndStore(), Trial{Model: proposed})
		if !errors.Is(err, ComparisonError("proposed model is incompatible: different "+want)) {
			t.Errorf("%s = %v", want, err)
		}
	}
	proposed := apiAndStore()
	slices.Reverse(proposed.TestSupport)
	if _, err := TryComponents(t.Context(), "/no/such/dir", apiAndStore(), Trial{Model: proposed}); !errors.Is(err, ErrInspectionRoot) {
		t.Errorf("reordered test support = %v", err)
	}
	if r := runTrial(t, trialBuild("p/client>p/store"), apiAndStore(), Trial{Model: proposed}); r.Query != "component-trial" {
		t.Errorf("reordered test support = %+v", r)
	}
}

func TestTrialMissingOwner(t *testing.T) {
	build := trialBuild("p/client>p/store")
	checkTrialError(t, "proposed model", build, apiAndStore(), Trial{Model: trialModel("api=client")}, errTrialOwner)
	checkTrialError(t, "current model", build, trialModel("api=client"), Trial{Model: apiAndStore()}, ErrComponentNoOwner)
}

func TestTrialKeepsInputs(t *testing.T) {
	inputs := func() (Inspection, *model.Model, *model.Model) {
		return trialBuild("p/client>p/store", "p/client>p/types", "p/client>p/store", "p/store>p/types"), apiAndStore(), trialModel("store=store,types", "api=client")
	}
	build, m, proposed := inputs()
	before, err := measureComponents(t.Context(), build, m, "")
	if err != nil {
		t.Fatal(err)
	}
	runTrial(t, build, m, omit("client", "store"))
	runTrial(t, build, m, Trial{Model: proposed})
	checkTrialError(t, "failure", build, m, omit("client", "jobs"), ErrPackageImport)
	checkTrialError(t, "failure", build, m, Trial{Model: trialModel("api=client")}, errTrialOwner)
	wantBuild, wantModel, wantProposed := inputs()
	wantDiff(t, "build", wantBuild, build)
	wantDiff(t, "model", wantModel, m)
	wantDiff(t, "proposed model", wantProposed, proposed)
	after, err := measureComponents(t.Context(), build, m, "")
	if err != nil {
		t.Fatal(err)
	}
	wantDiff(t, "report", before, after)
}

func TestTrialUnevaluated(t *testing.T) {
	want := []string{
		"compilation", "tests", "runtime behavior", "symbol rules", "import path rules", "method rules", "test files", "files outside this build",
		"component patterns without a package", "owners of test support packages", "design records",
	}
	build := trialBuild("p/client>p/store")
	for _, trial := range []Trial{omit("client", "store"), {Model: apiAndStore(), ModelName: "next.yaml"}} {
		r := runTrial(t, build, apiAndStore(), trial)
		wantDiff(t, "unevaluated", want, r.Unevaluated)
		if (r.Assumption.Omitted == nil) == (r.Assumption.Model == nil) {
			t.Errorf("assumption = %+v", r.Assumption)
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encodeReport(t, runTrial(t, build, apiAndStore(), omit("client", "store"))), &fields); err != nil || string(fields["query"]) != `"component-trial"` || fields["unevaluated"] == nil {
		t.Errorf("fields = %v, %v", fields, err)
	}
}

func TestTrialCancellation(t *testing.T) {
	build := trialBuild("p/client>p/store", "p/store>p/types")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if findings, err := directFindings(ctx, build, apiAndStore()); !errors.Is(err, context.Canceled) || findings != nil {
		t.Errorf("canceled checks = %v, %v", findings, err)
	}
	for budget := range 1000 {
		r, err := tryComponents(&checkpointContext{remaining: budget, done: make(chan struct{})}, build, apiAndStore(), omit("client", "store"))
		if err == nil {
			if budget < 8 {
				t.Errorf("a trial made only %d context checks", budget)
			}
			return
		}
		if !errors.Is(err, context.Canceled) || !cmp.Equal(r, ComponentTrial{}) {
			t.Fatalf("canceled after %d checks = %+v, %v", budget, r, err)
		}
	}
	t.Error("the trial never completed")
}

func TestTryComponents(t *testing.T) {
	dir, m := componentFixture(t), componentModel()
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	r, err := TryComponents(t.Context(), dir, m, Trial{From: "a", To: "b", OmitFrom: testModule + "a/x", OmitTo: testModule + "b"})
	if err != nil || r.Cycle == nil || r.Cycle.Before.Sites != 5 || r.Cycle.After.Sites != 4 || !r.Cycle.After.Found {
		t.Errorf("trial = %+v, %v", r, err)
	}
	for _, trial := range []Trial{{From: "a", To: "x"}, {From: "x", To: "a"}} {
		if _, err := TryComponents(t.Context(), "/no/such/dir", m, trial); !errors.Is(err, ErrComponentUnknown) {
			t.Errorf("unknown component = %v", err)
		}
	}
	if _, err := TryComponents(t.Context(), "/no/such/dir", &model.Model{}, Trial{}); !errors.Is(err, ErrComponentsEmpty) {
		t.Errorf("empty model = %v", err)
	}
}

// The first view of a trial must agree with the ordinary checker on the import rules.
func TestTrialFindingsMatchCheck(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.27.0\n\nrequire example.org/dep v0.0.0\n\nreplace example.org/dep => ./dep\n",
		"dep/go.mod":    "module example.org/dep\n\ngo 1.27.0\n",
		"dep/dep.go":    "package dep\n",
		"dep/sub/s.go":  "package sub\n",
		"p/a/a.go":      "package a\nimport (\n_ \"example.com/m/p/b\"\n_ \"example.com/m/p/kit\"\n_ \"example.com/m/q/c\"\n_ \"example.org/dep\"\n_ \"example.org/dep/sub\"\n_ \"unsafe\"\n)\n",
		"p/b/b.go":      "package b\nimport _ \"unsafe\"\n",
		"p/kit/kit.go":  "package kit\nimport _ \"unsafe\"\n",
		"q/c/c.go":      "package c\n",
		"outside/o.go":  "package outside\n",
		"outside/o2.go": "package outside\n",
	})
	m := trialModel("api=a", "store=b", "kit=kit")
	m.Layers = append(m.Layers, model.Layer{ID: "other", Directory: "q"})
	m.Layers[0].External = []model.External{{Path: "example.org/dep/sub", Reason: "Text."}}
	m.Components[1].Packages = append(m.Components[1].Packages, testModule+"q/c", testModule+"outside")
	m.Rules = []model.Rule{{ID: "no-unsafe", Description: "Text.", Fix: "Fix.", Scope: model.Scope{Layers: []string{"core"}}, ForbidImports: []string{"unsafe"}}}
	graph, err := Load(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Check(m, "architecture/model.yaml", graph)
	rules := map[string]bool{}
	for _, f := range want {
		rules[f.Rule] = true
	}
	for _, rule := range []string{finding.Layer, finding.LayerUse, finding.TestSupport, finding.ComponentDependency, finding.External, finding.ComponentModule, "no-unsafe"} {
		if !rules[rule] {
			t.Errorf("the fixture has no finding of rule %q", rule)
		}
	}
	build, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	got, err := directFindings(t.Context(), build, m)
	if err != nil {
		t.Fatal(err)
	}
	wantDiff(t, "findings", want, got)
}
