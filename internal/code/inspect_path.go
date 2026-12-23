package code

import (
	"context"
	"errors"
	"slices"

	"golang.org/x/tools/go/packages"
)

// InspectionEndpoint identifies a package and its ownership in the active build.
type InspectionEndpoint struct {
	Path    string  `json:"path"`
	Variant string  `json:"variant"`
	ForTest *string `json:"forTest"`
	Kind    string  `json:"kind"`
}

// InspectionStep is an import from the preceding endpoint at a physical source site.
type InspectionStep struct {
	To     InspectionEndpoint `json:"to"`
	File   string             `json:"file"`
	Line   int                `json:"line"`
	Column int                `json:"column"`
}

// InspectionPath is the version 2 shortest directed import path report.
type InspectionPath struct {
	Version string             `json:"version"`
	Scope   InspectionScope    `json:"scope"`
	Gaps    []string           `json:"gaps"`
	From    InspectionEndpoint `json:"from"`
	To      InspectionEndpoint `json:"to"`
	Found   bool               `json:"found"`
	Steps   []InspectionStep   `json:"steps"`
}

// Endpoint errors distinguish absent or ineligible sources from targets.
var (
	ErrInspectionSource = errors.New("source package not in module inventory")
	ErrInspectionTarget = errors.New("target package not in import graph")
)

// InspectPath selects a shortest source-backed path within one active Go build.
func InspectPath(ctx context.Context, dir string, tests bool, from, to InspectionSelector) (InspectionPath, error) {
	return inspectPathWithLoader(ctx, dir, tests, from, to, load)
}

func inspectPathWithLoader(ctx context.Context, dir string, tests bool, from, to InspectionSelector, query inspectionLoader) (InspectionPath, error) {
	report, _, graph, err := loadInspectionGraph(ctx, dir, tests, query)
	if err != nil {
		return InspectionPath{}, err
	}
	return graph.path(ctx, report, from, to)
}

// loadInspectionGraph loads one build with its inventory, source evidence and import graph.
func loadInspectionGraph(ctx context.Context, dir string, tests bool, query inspectionLoader) (Inspection, *inspectionEvidence, inspectionPathGraph, error) {
	evidence := &inspectionEvidence{sources: make(map[*packages.Package]InspectionSelector)}
	build, err := loadInspection(ctx, dir, tests, true, query, evidence)
	if err != nil {
		return Inspection{}, nil, inspectionPathGraph{}, err
	}
	graph, err := buildInspectionPathGraph(ctx, evidence, tests)
	if err != nil {
		return Inspection{}, nil, inspectionPathGraph{}, err
	}
	return build.report, evidence, graph, nil
}

// path searches the graph of the build that report describes.
func (g *inspectionPathGraph) path(ctx context.Context, report Inspection, from, to InspectionSelector) (InspectionPath, error) {
	if !g.sources[from] {
		return InspectionPath{}, ErrInspectionSource
	}
	target, ok := g.endpoints[to]
	if !ok {
		return InspectionPath{}, ErrInspectionTarget
	}
	steps, found, err := shortestInspectionPath(ctx, g.edges, from, to)
	if err != nil {
		return InspectionPath{}, err
	}
	return InspectionPath{Version: "2", Scope: report.Scope, Gaps: report.Gaps, From: g.endpoints[from], To: target, Found: found, Steps: steps}, nil
}

type inspectionPredecessor struct {
	from InspectionSelector
	step InspectionStep
}

func shortestInspectionPath(ctx context.Context, edges map[InspectionSelector][]InspectionStep, from, to InspectionSelector) ([]InspectionStep, bool, error) {
	found := false
	previous, _, err := searchInspectionPaths(ctx, from, func(p InspectionSelector) []InspectionStep { return edges[p] }, func(p InspectionSelector) bool {
		found = p == to
		return found
	})
	if err != nil {
		return nil, false, err
	}
	if !found {
		return []InspectionStep{}, false, nil
	}
	return reconstructInspectionPath(ctx, previous, from, to)
}

// searchInspectionPaths visits the packages that from can reach in
// breadth-first order, until stop accepts one. It returns the last step of
// one shortest path to each package, and the packages in the order that the
// search reached them, with from first. The order of the steps that next
// gives decides between paths of equal length.
func searchInspectionPaths(ctx context.Context, from InspectionSelector, next func(InspectionSelector) []InspectionStep, stop func(InspectionSelector) bool) (map[InspectionSelector]inspectionPredecessor, []InspectionSelector, error) {
	queue := []InspectionSelector{from}
	previous := map[InspectionSelector]inspectionPredecessor{from: {}}
	for head := 0; head < len(queue); head++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		current := queue[head]
		if stop(current) {
			return previous, queue, nil
		}
		for _, step := range next(current) {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			to := step.To.Selector()
			if _, seen := previous[to]; seen {
				continue
			}
			previous[to] = inspectionPredecessor{from: current, step: step}
			queue = append(queue, to)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return previous, queue, nil
}

func reconstructInspectionPath(ctx context.Context, previous map[InspectionSelector]inspectionPredecessor, from, to InspectionSelector) ([]InspectionStep, bool, error) {
	steps := []InspectionStep{}
	for current := to; current != from; {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		edge := previous[current]
		steps = append(steps, edge.step)
		current = edge.from
	}
	slices.Reverse(steps)
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	return steps, true, nil
}
