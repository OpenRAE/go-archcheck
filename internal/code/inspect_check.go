package code

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// ErrInspectionModule marks a model that describes a different module.
var ErrInspectionModule = errors.New("model module does not match go.mod")

// An ObservationQuery selects the evidence of one active Go build.
type ObservationQuery struct {
	// Tests includes separate test variants.
	Tests bool
	// Path requests one shortest import path. Nil requests no search.
	Path *PathQuery
}

// A PathQuery selects both endpoints of a directed import path.
type PathQuery struct{ From, To InspectionSelector }

// Observations compare the imports of one active Go build with a model.
type Observations struct {
	Build    InspectionScope   `json:"build"`
	Gaps     []string          `json:"gaps"`
	Packages []ObservedPackage `json:"packages"`
	Path     *InspectionPath   `json:"path"`
}

// ObservedPackage is one package variant with its owner and import evidence.
type ObservedPackage struct {
	Source InspectionEndpoint `json:"source"`
	// Owner is the component of the package. Nil means that no component owns it.
	Owner    *string           `json:"owner"`
	Findings []finding.Finding `json:"findings"`
	Imports  []ObservedImport  `json:"imports"`
}

// ObservedImport is one import occurrence with the findings of that occurrence.
type ObservedImport struct {
	// To is nil only for the pseudo-import C.
	To       *InspectionEndpoint `json:"to"`
	Module   *string             `json:"module"`
	File     string              `json:"file"`
	Line     int                 `json:"line"`
	Column   int                 `json:"column"`
	Findings []finding.Finding   `json:"findings"`
}

// Observe loads one build and compares its packages and imports with the
// validated model m from the file location.
func Observe(ctx context.Context, dir string, m *model.Model, location string, query ObservationQuery) (Observations, error) {
	return observeWithLoader(ctx, dir, m, location, query, load)
}

func observeWithLoader(ctx context.Context, dir string, m *model.Model, location string, query ObservationQuery, loader inspectionLoader) (Observations, error) {
	report, evidence, graph, err := loadInspectionGraph(ctx, dir, query.Tests, loader)
	if err != nil {
		return Observations{}, err
	}
	if report.Scope.Module != m.Module {
		return Observations{}, ErrInspectionModule
	}
	o := Observations{Build: report.Scope, Gaps: report.Gaps, Packages: make([]ObservedPackage, 0, len(report.Packages))}
	if query.Path != nil {
		path, pathErr := graph.path(ctx, report, query.Path.From, query.Path.To)
		if pathErr != nil {
			return Observations{}, pathErr
		}
		o.Path = &path
	}
	occurrences := make(map[InspectionSelector][]inspectionOccurrence, len(evidence.sources))
	for _, occurrence := range evidence.occurrences {
		source := evidence.sources[occurrence.source]
		occurrences[source] = append(occurrences[source], occurrence)
	}
	observer := observer{checker: checker{model: m, graph: Graph{Module: m.Module}, location: location}, evidence: evidence, graph: graph}
	for _, p := range report.Packages {
		if err := ctx.Err(); err != nil {
			return Observations{}, err
		}
		selector := InspectionSelector{Path: p.Path, Variant: p.Variant}
		if p.ForTest != nil {
			selector.ForTest = *p.ForTest
		}
		observed, err := observer.observe(p, selector, occurrences[selector])
		if err != nil {
			return Observations{}, err
		}
		o.Packages = append(o.Packages, observed)
	}
	return o, nil
}

// observer applies the package and import checks to the evidence of one build.
type observer struct {
	checker  checker
	evidence *inspectionEvidence
	graph    inspectionPathGraph
}

func (o *observer) observe(p InspectionPackage, selector InspectionSelector, occurrences []inspectionOccurrence) (ObservedPackage, error) {
	// An external test belongs to the package that it tests, as in Package.
	policy := Package{Path: p.Path}
	if p.Variant == "external" {
		policy.Path = selector.ForTest
	}
	observed := ObservedPackage{Source: o.graph.endpoints[selector], Imports: make([]ObservedImport, 0, len(occurrences))}
	if owner, ok := o.checker.owner(policy.Path); ok {
		observed.Owner = &owner.ID
	}
	o.checker.checkOwner(policy.Path)
	// The first file, without its imports, gives only the layer finding.
	policy.Files = []File{{Name: *p.Files[0].Path}}
	o.checker.checkPackage(policy)
	observed.Findings = o.take()
	_, inLayer := model.LayerOf(o.checker.model, policy.Path)
	for _, occurrence := range occurrences {
		imp, path, err := o.target(occurrence)
		if err != nil {
			return ObservedPackage{}, err
		}
		if inLayer {
			checked := Import{Path: path, Line: imp.Line}
			if imp.Module != nil {
				checked.Module = *imp.Module
			}
			// One import at a time keeps each finding with its occurrence.
			policy.Files = []File{{Name: imp.File, Test: occurrence.test, Imports: []Import{checked}}}
			o.checker.checkPackage(policy)
		}
		imp.Findings = o.take()
		observed.Imports = append(observed.Imports, imp)
	}
	slices.SortFunc(observed.Imports, func(a, b ObservedImport) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
	return observed, nil
}

// target gives the import without its findings, and its import path.
func (o *observer) target(occurrence inspectionOccurrence) (ObservedImport, string, error) {
	imp := ObservedImport{Module: occurrence.module, File: occurrence.file, Line: occurrence.line, Column: occurrence.column}
	if occurrence.target == nil {
		return imp, "C", nil
	}
	selector, err := inspectionIdentity(occurrence.target, o.evidence.companions)
	if err != nil {
		return ObservedImport{}, "", err
	}
	endpoint, ok := o.graph.endpoints[selector]
	if !ok {
		return ObservedImport{}, "", ErrInspectionIncomplete
	}
	imp.To = &endpoint
	return imp, selector.Path, nil
}

// take returns the sorted findings since the last call. The list is never nil.
func (o *observer) take() []finding.Finding {
	findings := append([]finding.Finding{}, finding.Sort(o.checker.findings)...)
	o.checker.findings = nil
	return findings
}
