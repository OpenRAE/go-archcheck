package code

import (
	"context"
	"slices"
)

// impactStepLimit bounds the output. A long import chain repeats its steps for each importer.
const impactStepLimit = 250_000

const errImpactSteps ComparisonError = "impact report exceeds 250000 path steps"

// importers finds each package that can reach an affected variant, with one
// shortest path. All evidence comes from the snapshot of this side.
func (e *impactEvidence) importers(ctx context.Context) (consumers, tests []ImpactImporter, err error) {
	// The empty selector leads to all affected variants, so one search gives the nearest one.
	root := InspectionSelector{}
	reversed := e.reversedImports()
	for _, p := range e.snapshot.Packages {
		if e.isStart(p) {
			reversed[root] = append(reversed[root], InspectionStep{To: snapshotEndpoint(p)})
		}
	}
	never := func(InspectionSelector) bool { return false }
	previous, _, err := searchInspectionPaths(ctx, root, func(p InspectionSelector) []InspectionStep { return reversed[p] }, never)
	if err != nil {
		return nil, nil, err
	}
	consumers, tests = []ImpactImporter{}, []ImpactImporter{}
	total := 0
	for _, p := range e.snapshot.Packages {
		if _, reached := previous[p.selector()]; !reached || p.Variant == recompiledVariant {
			continue
		}
		steps, err := impactSteps(ctx, previous, p.selector(), impactStepLimit-total)
		if err != nil {
			return nil, nil, err
		}
		total += len(steps)
		row := e.importer(p, steps)
		switch {
		case p.Variant != productionVariant:
			tests = append(tests, row)
		case len(steps) > 0:
			consumers = append(consumers, row)
		}
	}
	return consumers, tests, nil
}

// reversedImports gives the importers of each variant. Each step has the
// import site in the importer that the step leads to.
func (e *impactEvidence) reversedImports() map[InspectionSelector][]InspectionStep {
	variants := make(map[InspectionSelector]bool, len(e.snapshot.Packages))
	for _, p := range e.snapshot.Packages {
		variants[p.selector()] = true
	}
	reversed := map[InspectionSelector][]InspectionStep{}
	for _, p := range e.snapshot.Packages {
		for _, f := range p.Files {
			for _, imp := range f.Imports {
				if target, found := importTarget(variants, imp.Path, p.ForTest); found {
					reversed[target] = append(reversed[target], InspectionStep{To: snapshotEndpoint(p), File: *f.Path, Line: *imp.Line, Column: *imp.Column})
				}
			}
		}
	}
	for _, steps := range reversed {
		slices.SortFunc(steps, compareInspectionSteps)
	}
	return reversed
}

func snapshotEndpoint(p InspectionPackage) InspectionEndpoint {
	return InspectionEndpoint{Path: p.Path, Variant: p.Variant, ForTest: p.ForTest, Kind: inspectionMain}
}

// impactSteps follows the search back from an importer to its affected
// variant. This gives the steps in the direction of the imports.
func impactSteps(ctx context.Context, previous map[InspectionSelector]inspectionPredecessor, importer InspectionSelector, limit int) ([]InspectionStep, error) {
	steps := []InspectionStep{}
	for edge := previous[importer]; edge.from != (InspectionSelector{}); {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(steps) == limit {
			return nil, errImpactSteps
		}
		next := previous[edge.from]
		steps = append(steps, InspectionStep{To: next.step.To, File: edge.step.File, Line: edge.step.Line, Column: edge.step.Column})
		edge = next
	}
	return steps, nil
}

func (e *impactEvidence) importer(p InspectionPackage, steps []InspectionStep) ImpactImporter {
	row := ImpactImporter{
		Path: p.Path, Variant: p.Variant, ForTest: p.ForTest, Owner: e.owner(ownedPackage(p)),
		Evidence: possibleEvidence, Reason: "indirect-import", Steps: steps,
	}
	switch len(steps) {
	case 0:
		row.Evidence, row.Reason = knownEvidence, "affected-package"
	case 1:
		row.Reason = "direct-import"
	}
	return row
}
