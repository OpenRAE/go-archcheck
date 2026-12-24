package code

import (
	"context"
	"slices"

	"golang.org/x/tools/go/packages"
)

// Package variants that decide which rules apply to a package.
const (
	// productionVariant marks a package that no test recompiles.
	productionVariant = "production"
	// externalVariant marks an external test package.
	externalVariant = "external"
	// internalVariant marks a package that its own test files extend.
	internalVariant = "internal"
	// recompiledVariant marks a copy of a package for the test of another package.
	recompiledVariant = "recompiled"
)

// Associations are captured before inventory sorting can reorder occurrences.
// The target is nil for the pseudo-import C.
type inspectionOccurrence struct {
	source, target *packages.Package
	kind, file     string
	module         *string
	test           bool // from the file name in the package, before links resolve
	line, column   int
}

type inspectionEvidence struct {
	sources     map[*packages.Package]InspectionSelector
	occurrences []inspectionOccurrence
	companions  map[string]bool
}

type inspectionPathGraph struct {
	endpoints map[InspectionSelector]InspectionEndpoint
	objects   map[InspectionSelector]*packages.Package
	sources   map[InspectionSelector]bool
	edges     map[InspectionSelector][]InspectionStep
}

func inspectionIdentity(p *packages.Package, companions map[string]bool) (InspectionSelector, error) {
	identity := InspectionSelector{Path: p.PkgPath, Variant: productionVariant, ForTest: p.ForTest}
	if !inspectionPath(p.PkgPath) || p.ForTest != "" && !inspectionPath(p.ForTest) {
		return InspectionSelector{}, ErrInspectionIncomplete
	}
	if p.ForTest == "" {
		return identity, nil
	}
	identity.Variant = recompiledVariant
	if p.PkgPath == p.ForTest {
		identity.Variant = internalVariant
	}
	if p.PkgPath == p.ForTest+"_test" && externalTestFiles(p) && companions[p.ForTest+"\x00"+p.Dir] {
		identity.Variant = externalVariant
	}
	return identity, nil
}

// Selector gives the exact identity of the endpoint.
func (e InspectionEndpoint) Selector() InspectionSelector {
	selector := InspectionSelector{Path: e.Path, Variant: e.Variant}
	if e.ForTest != nil {
		selector.ForTest = *e.ForTest
	}
	return selector
}

// selector gives the exact identity of the package.
func (p InspectionPackage) selector() InspectionSelector {
	return InspectionEndpoint{Path: p.Path, Variant: p.Variant, ForTest: p.ForTest}.Selector()
}

func (g *inspectionPathGraph) add(p *packages.Package, identity InspectionSelector, kind string) error {
	if other, ok := g.objects[identity]; ok && other != p {
		return ErrInspectionIncomplete
	}
	g.objects[identity] = p
	endpoint := InspectionEndpoint{Path: identity.Path, Variant: identity.Variant, Kind: kind}
	if identity.ForTest != "" {
		endpoint.ForTest = new(identity.ForTest)
	}
	g.endpoints[identity] = endpoint
	return nil
}

func buildInspectionPathGraph(ctx context.Context, evidence *inspectionEvidence, tests bool) (inspectionPathGraph, error) {
	g := inspectionPathGraph{endpoints: make(map[InspectionSelector]InspectionEndpoint), objects: make(map[InspectionSelector]*packages.Package), sources: make(map[InspectionSelector]bool), edges: make(map[InspectionSelector][]InspectionStep)}
	for p, identity := range evidence.sources {
		if err := ctx.Err(); err != nil {
			return inspectionPathGraph{}, err
		}
		if err := g.add(p, identity, inspectionMain); err != nil {
			return inspectionPathGraph{}, err
		}
		g.sources[identity] = true
	}
	for _, occurrence := range evidence.occurrences {
		if err := ctx.Err(); err != nil {
			return inspectionPathGraph{}, err
		}
		if err := g.addOccurrence(evidence, occurrence, tests); err != nil {
			return inspectionPathGraph{}, err
		}
	}
	for _, edges := range g.edges {
		if err := ctx.Err(); err != nil {
			return inspectionPathGraph{}, err
		}
		slices.SortFunc(edges, compareInspectionSteps)
	}
	if err := ctx.Err(); err != nil {
		return inspectionPathGraph{}, err
	}
	return g, nil
}

func (g *inspectionPathGraph) addOccurrence(evidence *inspectionEvidence, occurrence inspectionOccurrence, tests bool) error {
	target := occurrence.target
	if target == nil || syntheticTest(target, tests, evidence.companions) {
		return nil
	}
	identity, err := inspectionIdentity(target, evidence.companions)
	if err != nil {
		return err
	}
	if occurrence.kind == inspectionMain {
		if _, ok := evidence.sources[target]; !ok {
			return ErrInspectionIncomplete
		}
	}
	if err := g.add(target, identity, occurrence.kind); err != nil {
		return err
	}
	source, ok := evidence.sources[occurrence.source]
	if !ok || occurrence.file == "" || occurrence.line < 1 || occurrence.column < 1 {
		return ErrInspectionIncomplete
	}
	step := InspectionStep{To: g.endpoints[identity], File: occurrence.file, Line: occurrence.line, Column: occurrence.column}
	g.edges[source] = append(g.edges[source], step)
	return nil
}

func (e *inspectionEvidence) recordPackage(p *packages.Package, entry InspectionPackage, companions map[string]bool) {
	if e == nil {
		return
	}
	e.companions = companions
	e.sources[p] = InspectionSelector{Path: entry.Path, Variant: entry.Variant, ForTest: p.ForTest}
}
