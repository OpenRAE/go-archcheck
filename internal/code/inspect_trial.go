package code

import (
	"context"
	"errors"
	"slices"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// ErrPackageImport reports an omitted import that the build does not have.
var ErrPackageImport = errors.New("package import not found")

// errTrialOwner reports a proposed model that leaves a production package without an owner.
const errTrialOwner ComparisonError = "proposed model is incomplete: package has no component"

// A Trial is one hypothesis about the production build.
// It has either an omitted package import or a second model.
type Trial struct {
	// From and To select the dependency of a cycle by component ID. They are both empty without a cycle.
	From, To string
	// OmitFrom and OmitTo are the package paths of the import that the trial hides.
	OmitFrom, OmitTo string
	// Model is a validated second model. Nil selects the omission.
	Model *model.Model
	// ModelName identifies the second model in the report.
	ModelName string
}

// ComponentTrial is the version 1 report of one trial. The base of the
// comparison is the current build with the current model.
type ComponentTrial struct {
	ComponentComparison

	Assumption   TrialAssumption `json:"assumption"`
	Unevaluated  []string        `json:"unevaluated"`
	Support      []SupportChange `json:"support"`
	Cycle        *TrialCycle     `json:"cycle"`
	Permissions  PolicyChanges   `json:"permissions"`
	Restrictions PolicyChanges   `json:"restrictions"`
	Findings     FindingChanges  `json:"findings"`
}

// TrialAssumption has the omitted import with its sites, or the name of the second model.
type TrialAssumption struct {
	Omitted *ComponentImport `json:"omitted"`
	Model   *string          `json:"model"`
}

// SupportChange lists the package pairs that a dependency in both views gained and lost.
type SupportChange struct {
	From    string            `json:"from"`
	To      string            `json:"to"`
	Added   []ComponentImport `json:"added"`
	Removed []ComponentImport `json:"removed"`
}

// TrialCycle compares the paths between two components in both views.
type TrialCycle struct {
	From   string       `json:"from"`
	To     string       `json:"to"`
	Before CycleWitness `json:"before"`
	After  CycleWitness `json:"after"`
}

// CycleWitness has one shortest path in each direction. Found needs both paths.
type CycleWitness struct {
	Found bool `json:"found"`
	// Sites counts the distinct import sites on the paths.
	Sites       int             `json:"sites"`
	ForwardPath []ComponentEdge `json:"forwardPath"`
	ReturnPath  []ComponentEdge `json:"returnPath"`
}

// PolicyChanges lists the entries that only one model has.
type PolicyChanges struct {
	Added   []PolicyEntry `json:"added"`
	Removed []PolicyEntry `json:"removed"`
}

// FindingChanges lists the direct findings that only one view has.
type FindingChanges struct {
	Added   []finding.Finding `json:"added"`
	Removed []finding.Finding `json:"removed"`
}

// TryComponents compares the production build with one trial of it in memory.
// The model must be valid. One load supplies both views.
func TryComponents(ctx context.Context, dir string, m *model.Model, trial Trial) (ComponentTrial, error) {
	if len(m.Components) == 0 {
		return ComponentTrial{}, ErrComponentsEmpty
	}
	if trial.From != "" {
		if err := checkComponentIDs(m, trial.From, trial.To); err != nil {
			return ComponentTrial{}, err
		}
	}
	if trial.Model != nil {
		if item := incompatibleModel(m, trial.Model); item != "" {
			return ComponentTrial{}, ComparisonError("proposed model is incompatible: different " + item)
		}
	}
	build, err := inspectBuild(ctx, dir, false)
	if err != nil {
		return ComponentTrial{}, err
	}
	return tryComponents(ctx, build, m, trial)
}

// incompatibleModel names the first different scope of two models.
func incompatibleModel(m, proposed *model.Model) string {
	switch {
	case m.Version != proposed.Version:
		return "version"
	case m.Module != proposed.Module:
		return moduleSetting
	case !slices.Equal(slices.Sorted(slices.Values(m.TestSupport)), slices.Sorted(slices.Values(proposed.TestSupport))):
		return "test_support"
	}
	return ""
}

// A trialView is one build with the model that applies to it.
type trialView struct {
	build    Inspection
	model    *model.Model
	report   ComponentInspection
	findings []finding.Finding
}

// tryComponents changes neither the build nor a model.
func tryComponents(ctx context.Context, build Inspection, m *model.Model, trial Trial) (ComponentTrial, error) {
	// An incomplete build cannot prove that a selection is absent.
	if item := incompleteBuild(build.Scope, build.Gaps); item != "" {
		return ComponentTrial{}, ComparisonError("current report is incomplete: " + item)
	}
	before := trialView{build: build, model: m}
	if err := before.measure(ctx); err != nil {
		return ComponentTrial{}, err
	}
	selected := componentPair{trial.From, trial.To}
	if trial.From != "" && !slices.ContainsFunc(before.report.Edges, func(e ComponentEdge) bool { return edgePair(e) == selected }) {
		return ComponentTrial{}, ErrComponentEdge
	}
	after, assumption, err := trial.apply(build, m)
	if err != nil {
		return ComponentTrial{}, err
	}
	err = after.measure(ctx)
	if errors.Is(err, ErrComponentNoOwner) {
		return ComponentTrial{}, errTrialOwner
	}
	if err != nil {
		return ComponentTrial{}, err
	}
	r, err := compareViews(ctx, &before, &after, selected)
	if err != nil {
		return ComponentTrial{}, err
	}
	r.Assumption = assumption
	return r, nil
}

func (v *trialView) measure(ctx context.Context) error {
	var err error
	if v.report, err = measureComponents(ctx, v.build, v.model, ""); err != nil {
		return err
	}
	v.findings, err = directFindings(ctx, v.build, v.model)
	return err
}

// apply gives the second view and the assumption that it tests.
func (t *Trial) apply(build Inspection, m *model.Model) (trialView, TrialAssumption, error) {
	if t.Model != nil {
		return trialView{build: build, model: t.Model}, TrialAssumption{Model: &t.ModelName}, nil
	}
	packages, omitted, err := omitImport(build.Packages, t.OmitFrom, t.OmitTo)
	if err != nil {
		return trialView{}, TrialAssumption{}, err
	}
	build.Packages = packages
	return trialView{build: build, model: m}, TrialAssumption{Omitted: &omitted}, nil
}

// omitImport hides all direct imports of one internal package in another. It
// copies each list that it shortens.
func omitImport(packages []InspectionPackage, from, to string) ([]InspectionPackage, ComponentImport, error) {
	i := slices.IndexFunc(packages, func(p InspectionPackage) bool { return p.Path == from })
	if i < 0 {
		return nil, ComponentImport{}, ErrPackageImport
	}
	packages = slices.Clone(packages)
	packages[i].Files = slices.Clone(packages[i].Files)
	omitted := ComponentImport{From: from, To: to}
	for j := range packages[i].Files {
		sites, err := packages[i].Files[j].omit(to)
		if err != nil {
			return nil, ComponentImport{}, err
		}
		omitted.Sites = append(omitted.Sites, sites...)
	}
	if len(omitted.Sites) == 0 {
		return nil, ComponentImport{}, ErrPackageImport
	}
	omitted.Sites = sortedSites(omitted.Sites)
	return packages, omitted, nil
}

// omit replaces the imports of the file with a copy that excludes one internal
// package, and gives the sites of the excluded imports.
func (f *InspectionFile) omit(to string) ([]InspectionSite, error) {
	kept, sites := []InspectionImport{}, []InspectionSite{}
	for _, imp := range f.Imports {
		if imp.Kind != inspectionMain || imp.Path != to {
			kept = append(kept, imp)
			continue
		}
		if f.Path == nil || imp.Line == nil || imp.Column == nil {
			return nil, ErrInspectionIncomplete
		}
		sites = append(sites, InspectionSite{File: *f.Path, Line: *imp.Line, Column: *imp.Column})
	}
	f.Imports = kept
	return sites, nil
}

// directFindings applies the import checks of the ordinary checker to a production build.
func directFindings(ctx context.Context, build Inspection, m *model.Model) ([]finding.Finding, error) {
	c := checker{model: m, graph: Graph{Module: build.Scope.Module}}
	for _, p := range build.Packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		checked := Package{Path: p.Path}
		for _, f := range p.Files {
			if f.Path == nil {
				return nil, ErrInspectionIncomplete
			}
			file := File{Name: *f.Path}
			for _, imp := range f.Imports {
				if imp.Line == nil {
					return nil, ErrInspectionIncomplete
				}
				file.Imports = append(file.Imports, checkedImport(imp.Path, *imp.Line, imp.Module))
			}
			checked.Files = append(checked.Files, file)
		}
		c.checkPackage(checked)
	}
	return finding.Sort(c.findings), nil
}

// compareViews compares two measured views. Empty component IDs select no cycle.
func compareViews(ctx context.Context, before, after *trialView, selected componentPair) (ComponentTrial, error) {
	comparison, err := compareComponentReports(ctx, before.report, after.report)
	if err != nil {
		return ComponentTrial{}, err
	}
	comparison.Query = "component-trial"
	r := ComponentTrial{
		ComponentComparison: comparison,
		Unevaluated:         unevaluatedChecks(),
		Support:             supportChanges(before.report.Edges, after.report.Edges),
	}
	if selected != (componentPair{}) {
		r.Cycle = &TrialCycle{From: selected.from, To: selected.to}
		if r.Cycle.Before, err = witnessCycle(ctx, before.report.Edges, selected); err != nil {
			return ComponentTrial{}, err
		}
		if r.Cycle.After, err = witnessCycle(ctx, after.report.Edges, selected); err != nil {
			return ComponentTrial{}, err
		}
	}
	r.Permissions = policyChanges(permissions(before.model, after.model), permissions(after.model, before.model))
	r.Restrictions = policyChanges(restrictions(before.model, after.model), restrictions(after.model, before.model))
	found := func(f finding.Finding) finding.Finding { return f }
	r.Findings = FindingChanges{Added: missing(after.findings, before.findings, found), Removed: missing(before.findings, after.findings, found)}
	return r, nil
}

// unevaluatedChecks lists what a trial cannot show.
func unevaluatedChecks() []string {
	return []string{
		"compilation", "tests", "runtime behavior", "symbol rules", "import path rules", "method rules", "test files",
		"files outside this build", "component patterns without a package", "owners of test support packages", "design records",
	}
}

// supportChanges compares the package pairs of each dependency that both views have.
func supportChanges(before, after []ComponentEdge) []SupportChange {
	changes := []SupportChange{}
	for _, edge := range after {
		i := slices.IndexFunc(before, func(e ComponentEdge) bool { return edgePair(e) == edgePair(edge) })
		if i < 0 {
			continue
		}
		change := SupportChange{
			From: edge.From, To: edge.To,
			Added: missing(edge.Imports, before[i].Imports, importPair), Removed: missing(before[i].Imports, edge.Imports, importPair),
		}
		if len(change.Added)+len(change.Removed) > 0 {
			changes = append(changes, change)
		}
	}
	return changes
}

// witnessCycle searches in both directions between the selected components.
// The return path of the reversed pair is the forward path.
func witnessCycle(ctx context.Context, edges []ComponentEdge, selected componentPair) (CycleWitness, error) {
	explained, err := explainEdges(ctx, edges, []ComponentEdge{{From: selected.from, To: selected.to}, {From: selected.to, To: selected.from}})
	if err != nil {
		return CycleWitness{}, err
	}
	w := CycleWitness{ReturnPath: explained[0].ReturnPath, ForwardPath: explained[1].ReturnPath}
	w.Found = len(w.ForwardPath) > 0 && len(w.ReturnPath) > 0
	counted := map[componentPair]bool{}
	for _, edge := range slices.Concat(w.ForwardPath, w.ReturnPath) {
		if counted[edgePair(edge)] {
			continue
		}
		counted[edgePair(edge)] = true
		for _, imp := range edge.Imports {
			w.Sites += len(imp.Sites)
		}
	}
	return w, nil
}
