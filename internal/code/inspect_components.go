package code

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/autarchy-ai/starchart/internal/model"
)

// Component report errors are safe public diagnostic categories.
var (
	ErrComponentsEmpty  = errors.New("model has no components")
	ErrComponentUnknown = errors.New("component not in model")
	ErrComponentModule  = errors.New("model module does not match go.mod")
	ErrComponentNoOwner = errors.New("package has no component; run starchart for details")
)

// ComponentInspection is the version 2 report of the observed component dependencies.
type ComponentInspection struct {
	Query       string                `json:"query"`
	Version     string                `json:"version"`
	Scope       InspectionScope       `json:"scope"`
	Gaps        []string              `json:"gaps"`
	TestSupport []string              `json:"testSupport"`
	Component   *string               `json:"component"`
	Assignments []ComponentAssignment `json:"assignments"`
	Components  []ComponentCoupling   `json:"components"`
	Edges       []ComponentEdge       `json:"edges"`
	// Internal has the imports between packages of one component. They add no neighbors.
	Internal []ComponentEdge `json:"internal"`
}

// ComponentAssignment gives the owner of one production package.
type ComponentAssignment struct {
	Package   string `json:"package"`
	Component string `json:"component"`
}

// ComponentCoupling counts the distinct direct neighbors of one component.
type ComponentCoupling struct {
	ID           string   `json:"id"`
	Incoming     int      `json:"incoming"`
	Outgoing     int      `json:"outgoing"`
	IncomingFrom []string `json:"incomingFrom"`
	OutgoingTo   []string `json:"outgoingTo"`
}

// ComponentEdge retains the package imports that support one component dependency.
type ComponentEdge struct {
	From    string            `json:"from"`
	To      string            `json:"to"`
	Imports []ComponentImport `json:"imports"`
}

// ComponentImport is one package pair with all its import sites.
type ComponentImport struct {
	From  string           `json:"from"`
	To    string           `json:"to"`
	Sites []InspectionSite `json:"sites"`
}

// InspectComponents measures the direct component dependencies of one production
// build. The model must be valid. A nonempty id selects one component after the
// measurement.
func InspectComponents(ctx context.Context, dir string, m *model.Model, id string) (ComponentInspection, error) {
	if len(m.Components) == 0 {
		return ComponentInspection{}, ErrComponentsEmpty
	}
	if id != "" {
		if err := checkComponentIDs(m, id); err != nil {
			return ComponentInspection{}, err
		}
	}
	r, err := inspectBuild(ctx, dir, false)
	if err != nil {
		return ComponentInspection{}, err
	}
	return measureComponents(ctx, r, m, id)
}

// checkComponentIDs requires a component of the model for each ID.
func checkComponentIDs(m *model.Model, ids ...string) error {
	for _, id := range ids {
		if !slices.ContainsFunc(m.Components, func(c model.Component) bool { return c.ID == id }) {
			return ErrComponentUnknown
		}
	}
	return nil
}

// componentPair is a directed pair of component IDs or package paths.
type componentPair struct{ from, to string }

func compareComponentPairs(a, b componentPair) int {
	return cmp.Or(cmp.Compare(a.from, b.from), cmp.Compare(a.to, b.to))
}

// componentMeasurement groups the import sites by component pair and package pair.
type componentMeasurement struct {
	model  *model.Model
	owners map[string]string
	sites  map[componentPair]map[componentPair][]InspectionSite
}

func newComponentMeasurement(m *model.Model) componentMeasurement {
	return componentMeasurement{model: m, owners: map[string]string{}, sites: map[componentPair]map[componentPair][]InspectionSite{}}
}

func measureComponents(ctx context.Context, r Inspection, m *model.Model, id string) (ComponentInspection, error) {
	if r.Scope.Module != m.Module {
		return ComponentInspection{}, ErrComponentModule
	}
	c := newComponentMeasurement(m)
	if err := c.assign(r.Packages); err != nil {
		return ComponentInspection{}, err
	}
	for _, p := range r.Packages {
		if err := ctx.Err(); err != nil {
			return ComponentInspection{}, err
		}
		if err := c.addPackage(p); err != nil {
			return ComponentInspection{}, err
		}
	}
	ids := make([]string, 0, len(m.Components))
	for _, component := range m.Components {
		ids = append(ids, component.ID)
	}
	report := c.report(r.Scope, r.Gaps, ids)
	if id != "" {
		report.selectComponent(id)
	}
	return report, nil
}

// report gives the canonical report of the recorded owners and sites.
func (c *componentMeasurement) report(scope InspectionScope, gaps, ids []string) ComponentInspection {
	r := ComponentInspection{
		Query: "components", Version: "2", Scope: scope, Gaps: gaps,
		TestSupport: append([]string{}, c.model.TestSupport...),
		Assignments: c.assignments(),
	}
	slices.Sort(r.TestSupport)
	r.Edges, r.Internal = c.edges()
	r.Components = componentCouplings(ids, r.Edges)
	return r
}

// assign finds the owner of each package except the test support packages.
func (c *componentMeasurement) assign(packages []InspectionPackage) error {
	for _, p := range packages {
		if isTestSupport(c.model, p.Path) {
			continue
		}
		owner, ok := componentOwner(c.model, p.Path)
		if !ok {
			return ErrComponentNoOwner
		}
		c.owners[p.Path] = owner.ID
	}
	return nil
}

func (c *componentMeasurement) addPackage(p InspectionPackage) error {
	if _, ok := c.owners[p.Path]; !ok {
		return nil
	}
	for _, f := range p.Files {
		for _, imp := range f.Imports {
			if err := c.addImport(p.Path, f.Path, imp); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *componentMeasurement) addImport(from string, file *string, imp InspectionImport) error {
	switch imp.Kind {
	case standardImportKind, dependencyImportKind, cgoImportKind:
		return nil
	case inspectionMain:
	default:
		return ErrInspectionIncomplete
	}
	if isTestSupport(c.model, imp.Path) {
		return nil
	}
	target, ok := c.owners[imp.Path]
	if !ok || file == nil || imp.Line == nil || imp.Column == nil {
		return ErrInspectionIncomplete
	}
	c.addSite(componentPair{from, imp.Path}, componentPair{c.owners[from], target}, InspectionSite{File: *file, Line: *imp.Line, Column: *imp.Column})
	return nil
}

func (c *componentMeasurement) addSite(packages, components componentPair, site InspectionSite) {
	if c.sites[components] == nil {
		c.sites[components] = map[componentPair][]InspectionSite{}
	}
	c.sites[components][packages] = append(c.sites[components][packages], site)
}

func (c *componentMeasurement) assignments() []ComponentAssignment {
	assignments := []ComponentAssignment{}
	for _, p := range slices.Sorted(maps.Keys(c.owners)) {
		assignments = append(assignments, ComponentAssignment{Package: p, Component: c.owners[p]})
	}
	return assignments
}

// edges separates the dependencies between components from the imports within one.
func (c *componentMeasurement) edges() (between, within []ComponentEdge) {
	between, within = []ComponentEdge{}, []ComponentEdge{}
	for _, pair := range slices.SortedFunc(maps.Keys(c.sites), compareComponentPairs) {
		edge := ComponentEdge{From: pair.from, To: pair.to}
		for _, packages := range slices.SortedFunc(maps.Keys(c.sites[pair]), compareComponentPairs) {
			edge.Imports = append(edge.Imports, ComponentImport{From: packages.from, To: packages.to, Sites: sortedSites(c.sites[pair][packages])})
		}
		if edge.From == edge.To {
			within = append(within, edge)
		} else {
			between = append(between, edge)
		}
	}
	return between, within
}

// sortedSites sorts the sites in place and removes repeated sites.
func sortedSites(sites []InspectionSite) []InspectionSite {
	slices.SortFunc(sites, func(a, b InspectionSite) int { return compareSemanticSite(&a, &b) })
	return slices.Compact(sites)
}

// componentCouplings counts the neighbors of every listed component.
// The order of the edges gives sorted neighbor lists.
func componentCouplings(ids []string, edges []ComponentEdge) []ComponentCoupling {
	rows := make([]ComponentCoupling, 0, len(ids))
	index := make(map[string]int, len(ids))
	for i, id := range slices.Sorted(slices.Values(ids)) {
		rows = append(rows, ComponentCoupling{ID: id, IncomingFrom: []string{}, OutgoingTo: []string{}})
		index[id] = i
	}
	for _, e := range edges {
		from, to := &rows[index[e.From]], &rows[index[e.To]]
		from.OutgoingTo = append(from.OutgoingTo, e.To)
		from.Outgoing++
		to.IncomingFrom = append(to.IncomingFrom, e.From)
		to.Incoming++
	}
	return rows
}

// selectComponent keeps one row and its edges in both directions.
func (r *ComponentInspection) selectComponent(id string) {
	r.Component = &id
	r.Components = slices.DeleteFunc(r.Components, func(c ComponentCoupling) bool { return c.ID != id })
	unrelated := func(e ComponentEdge) bool { return e.From != id && e.To != id }
	r.Edges = slices.DeleteFunc(r.Edges, unrelated)
	r.Internal = slices.DeleteFunc(r.Internal, unrelated)
}
