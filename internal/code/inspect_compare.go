package code

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/autarchy-ai/starchart/internal/model"
)

// ErrComponentEdge reports a selected dependency that the build does not have.
var ErrComponentEdge = errors.New("component dependency not found")

// ComponentComparison is the version 1 report of the changes between two component reports.
type ComponentComparison struct {
	Query       string            `json:"query"`
	Version     string            `json:"version"`
	Scope       InspectionScope   `json:"scope"`
	Gaps        []string          `json:"gaps"`
	TestSupport []string          `json:"testSupport"`
	Packages    PackageChanges    `json:"packages"`
	Imports     ImportChanges     `json:"imports"`
	Edges       EdgeChanges       `json:"edges"`
	Components  []ComponentChange `json:"components"`
}

// PackageChanges separates new and absent packages from changed owners.
type PackageChanges struct {
	Added      []ComponentAssignment   `json:"added"`
	Removed    []ComponentAssignment   `json:"removed"`
	Reassigned []ComponentReassignment `json:"reassigned"`
}

// ComponentReassignment gives both owners of one package.
type ComponentReassignment struct {
	Package string `json:"package"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// ImportChanges lists package pairs without regard to their owners.
type ImportChanges struct {
	Added   []ComponentImport `json:"added"`
	Removed []ComponentImport `json:"removed"`
}

// EdgeChanges lists new edges with their return paths, and absent edges.
type EdgeChanges struct {
	Added   []ExplainedEdge `json:"added"`
	Removed []ComponentEdge `json:"removed"`
}

// ExplainedEdge gives one shortest path from the target of an edge back to its source.
// An empty path means that the edge closes no cycle.
type ExplainedEdge struct {
	Edge       ComponentEdge   `json:"edge"`
	ReturnPath []ComponentEdge `json:"returnPath"`
}

// ComponentChange compares one component. A nil count means an absent component.
// A nil trend means that the counts do not permit a comparison.
type ComponentChange struct {
	ID               string          `json:"id"`
	Base             *ComponentCount `json:"base"`
	Current          *ComponentCount `json:"current"`
	Trend            *ComponentCount `json:"trend"`
	OwnershipChanged bool            `json:"ownershipChanged"`
	Incoming         NeighborChanges `json:"incoming"`
	Outgoing         NeighborChanges `json:"outgoing"`
}

// ComponentCount has the number of neighbors, or its difference, in both directions.
type ComponentCount struct {
	Incoming int `json:"incoming"`
	Outgoing int `json:"outgoing"`
}

// NeighborChanges lists the component IDs that one neighbor list gained and lost.
type NeighborChanges struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// ComponentExplanation is the version 1 report of one component dependency.
type ComponentExplanation struct {
	Query       string          `json:"query"`
	Version     string          `json:"version"`
	Scope       InspectionScope `json:"scope"`
	Gaps        []string        `json:"gaps"`
	TestSupport []string        `json:"testSupport"`
	Edge        ComponentEdge   `json:"edge"`
	ReturnPath  []ComponentEdge `json:"returnPath"`
}

// CompareComponents compares the current production build with a base report.
// The model must be valid. The base has the JSON output of a component report.
func CompareComponents(ctx context.Context, dir string, m *model.Model, base []byte) (ComponentComparison, error) {
	before, err := parseComponentBase(base)
	if err != nil {
		return ComponentComparison{}, err
	}
	after, err := InspectComponents(ctx, dir, m, "")
	if err != nil {
		return ComponentComparison{}, err
	}
	return compareComponentReports(ctx, before, after)
}

// ExplainComponentEdge finds the sites and the return path of one dependency in the current build.
func ExplainComponentEdge(ctx context.Context, dir string, m *model.Model, from, to string) (ComponentExplanation, error) {
	for _, id := range []string{from, to} {
		if !slices.ContainsFunc(m.Components, func(c model.Component) bool { return c.ID == id }) {
			return ComponentExplanation{}, ErrComponentUnknown
		}
	}
	r, err := InspectComponents(ctx, dir, m, "")
	if err != nil {
		return ComponentExplanation{}, err
	}
	i := slices.IndexFunc(r.Edges, func(e ComponentEdge) bool { return e.From == from && e.To == to })
	if i < 0 {
		return ComponentExplanation{}, ErrComponentEdge
	}
	explained, err := explainEdges(ctx, r.Edges, r.Edges[i:i+1])
	if err != nil {
		return ComponentExplanation{}, err
	}
	return ComponentExplanation{
		Query: "component-edge", Version: "1", Scope: r.Scope, Gaps: r.Gaps, TestSupport: r.TestSupport,
		Edge: explained[0].Edge, ReturnPath: explained[0].ReturnPath,
	}, nil
}

// compareComponentReports accepts a validated base report and a measured current report.
func compareComponentReports(ctx context.Context, base, current ComponentInspection) (ComponentComparison, error) {
	if item := incompleteItem(current); item != "" {
		return ComponentComparison{}, ComparisonError("current report is incomplete: " + item)
	}
	if item := incompatibleItem(base, current); item != "" {
		return ComponentComparison{}, ComparisonError("base report is incompatible: different " + item)
	}
	added, err := explainEdges(ctx, current.Edges, missing(current.Edges, base.Edges, edgePair))
	if err != nil {
		return ComponentComparison{}, err
	}
	baseImports, currentImports := componentImports(base), componentImports(current)
	r := ComponentComparison{
		Query: "component-comparison", Version: "1", Scope: current.Scope, Gaps: current.Gaps, TestSupport: current.TestSupport,
		Packages: comparePackages(base.Assignments, current.Assignments),
		Imports: ImportChanges{
			Added:   missing(currentImports, baseImports, importPair),
			Removed: missing(baseImports, currentImports, importPair),
		},
		Edges: EdgeChanges{Added: added, Removed: missing(base.Edges, current.Edges, edgePair)},
	}
	r.Components = compareCouplings(base.Components, current.Components, affectedOwners(r.Packages.Reassigned, base, current))
	return r, nil
}

// incompatibleItem names the first different setting of two complete reports.
func incompatibleItem(base, current ComponentInspection) string {
	if item := incompatibleBuild(base.Scope, current.Scope); item != "" {
		return item
	}
	if !slices.Equal(base.TestSupport, current.TestSupport) {
		return "testSupport"
	}
	return ""
}

// incompatibleBuild names the first different setting of two complete builds.
func incompatibleBuild(a, b InspectionScope) string {
	switch {
	case a.Module != b.Module:
		return moduleSetting
	case *a.GoVersion != *b.GoVersion:
		return "goVersion"
	case *a.GOOS != *b.GOOS:
		return "goos"
	case *a.GOARCH != *b.GOARCH:
		return "goarch"
	case !slices.Equal(a.Tags, b.Tags):
		return tagsSetting
	case *a.Cgo != *b.Cgo:
		return "cgo"
	case a.Tests != b.Tests:
		return "tests"
	}
	return ""
}

func edgePair(e ComponentEdge) componentPair { return componentPair{e.From, e.To} }

// missing gives the items whose key has no match in other, in the order of items.
func missing[T any, K comparable](items, other []T, key func(T) K) []T {
	known := make(map[K]bool, len(other))
	for _, item := range other {
		known[key(item)] = true
	}
	result := []T{}
	for _, item := range items {
		if !known[key(item)] {
			result = append(result, item)
		}
	}
	return result
}

func comparePackages(base, current []ComponentAssignment) PackageChanges {
	name := func(a ComponentAssignment) string { return a.Package }
	changes := PackageChanges{Added: missing(current, base, name), Removed: missing(base, current, name), Reassigned: []ComponentReassignment{}}
	owners := packageOwners(base)
	for _, a := range current {
		if from, ok := owners[a.Package]; ok && from != a.Component {
			changes.Reassigned = append(changes.Reassigned, ComponentReassignment{Package: a.Package, From: from, To: a.Component})
		}
	}
	return changes
}

func packageOwners(assignments []ComponentAssignment) map[string]string {
	owners := make(map[string]string, len(assignments))
	for _, a := range assignments {
		owners[a.Package] = a.Component
	}
	return owners
}

// affectedOwners gives the components whose counts can change without a code change.
func affectedOwners(reassigned []ComponentReassignment, reports ...ComponentInspection) map[string]bool {
	affected, moved := map[string]bool{}, map[string]bool{}
	for _, r := range reassigned {
		moved[r.Package], affected[r.From], affected[r.To] = true, true, true
	}
	for _, r := range reports {
		for _, edge := range r.Edges {
			if slices.ContainsFunc(edge.Imports, func(i ComponentImport) bool { return moved[i.From] || moved[i.To] }) {
				affected[edge.From], affected[edge.To] = true, true
			}
		}
	}
	return affected
}

// compareCouplings gives a row for each component with a change or an affected owner.
func compareCouplings(base, current []ComponentCoupling, affected map[string]bool) []ComponentChange {
	id := func(c ComponentCoupling) string { return c.ID }
	before, after := couplingsByID(base), couplingsByID(current)
	all := slices.Concat(current, missing(base, current, id))
	slices.SortFunc(all, func(a, b ComponentCoupling) int { return cmp.Compare(a.ID, b.ID) })
	rows := []ComponentChange{}
	for _, c := range all {
		row := compareCoupling(before[c.ID], after[c.ID])
		row.ID, row.OwnershipChanged = c.ID, affected[c.ID]
		if row.OwnershipChanged {
			row.Trend = nil
		}
		if row.Trend == nil || row.Incoming.changed() || row.Outgoing.changed() {
			rows = append(rows, row)
		}
	}
	return rows
}

func couplingsByID(rows []ComponentCoupling) map[string]*ComponentCoupling {
	byID := make(map[string]*ComponentCoupling, len(rows))
	for i := range rows {
		byID[rows[i].ID] = &rows[i]
	}
	return byID
}

func compareCoupling(base, current *ComponentCoupling) ComponentChange {
	var before, after ComponentCoupling
	var row ComponentChange
	if base != nil {
		before = *base
		row.Base = &ComponentCount{before.Incoming, before.Outgoing}
	}
	if current != nil {
		after = *current
		row.Current = &ComponentCount{after.Incoming, after.Outgoing}
	}
	if base != nil && current != nil {
		row.Trend = &ComponentCount{after.Incoming - before.Incoming, after.Outgoing - before.Outgoing}
	}
	row.Incoming = compareNeighbors(before.IncomingFrom, after.IncomingFrom)
	row.Outgoing = compareNeighbors(before.OutgoingTo, after.OutgoingTo)
	return row
}

func compareNeighbors(base, current []string) NeighborChanges {
	id := func(s string) string { return s }
	return NeighborChanges{Added: missing(current, base, id), Removed: missing(base, current, id)}
}

func (n NeighborChanges) changed() bool { return len(n.Added)+len(n.Removed) > 0 }

// explainEdges reuses the import path search with component IDs as endpoints.
// The sorted graph makes the first ID sequence win between equal paths.
func explainEdges(ctx context.Context, graph, selected []ComponentEdge) ([]ExplainedEdge, error) {
	byPair := make(map[componentPair]ComponentEdge, len(graph))
	steps := map[InspectionSelector][]InspectionStep{}
	for _, e := range graph {
		byPair[edgePair(e)] = e
		from := InspectionSelector{Path: e.From}
		steps[from] = append(steps[from], InspectionStep{To: InspectionEndpoint{Path: e.To}})
	}
	explained := []ExplainedEdge{}
	for _, e := range selected {
		found, _, err := shortestInspectionPath(ctx, steps, InspectionSelector{Path: e.To}, InspectionSelector{Path: e.From})
		if err != nil {
			return nil, err
		}
		path, at := []ComponentEdge{}, e.To
		for _, step := range found {
			path = append(path, byPair[componentPair{at, step.To.Path}])
			at = step.To.Path
		}
		explained = append(explained, ExplainedEdge{Edge: e, ReturnPath: path})
	}
	return explained, nil
}
