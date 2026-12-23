package main

import (
	"errors"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

type reportElement struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type reportContainer struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Technology  string   `json:"technology"`
	Components  []string `json:"components"`
}

type reportLayer struct {
	ID          string        `json:"id"`
	Directory   string        `json:"directory"`
	Description string        `json:"description"`
	Isolated    bool          `json:"isolated"`
	Uses        []string      `json:"uses"`
	External    []reportGrant `json:"external"`
	Components  []string      `json:"components"`
}

type reportGrant struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type reportComponent struct {
	ID          string   `json:"id"`
	Description string   `json:"description"`
	Packages    []string `json:"packages"`
	Containers  []string `json:"containers"`
	Layer       string   `json:"layer"`
	DependsOn   []string `json:"depends_on"`
	Modules     []string `json:"modules"`
}

type reportRelationship struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Description string `json:"description"`
	Technology  string `json:"technology"`
}

type architectureReport struct {
	ReportVersion   int                  `json:"report_version"`
	ModelVersion    int                  `json:"model_version"`
	Scope           string               `json:"scope"`
	Module          string               `json:"module"`
	System          reportElement        `json:"system"`
	People          []reportElement      `json:"people"`
	ExternalSystems []reportElement      `json:"external_systems"`
	Relationships   []reportRelationship `json:"relationships"`
	Containers      []reportContainer    `json:"containers"`
	Layers          []reportLayer        `json:"layers"`
	Components      []reportComponent    `json:"components"`
	// Observations is nil in the declared report, version 1.
	Observations *code.Observations `json:"observations,omitempty"`
}

// buildReport derives references from a fully validated model, preserving declaration order.
func buildReport(m *model.Model) (*architectureReport, error) {
	r := &architectureReport{ReportVersion: 1, ModelVersion: m.Version, Scope: "declared", Module: m.Module,
		System: reportElement(m.System), People: []reportElement{}, ExternalSystems: []reportElement{}, Relationships: []reportRelationship{}, Containers: []reportContainer{}, Layers: []reportLayer{}, Components: []reportComponent{}}
	for _, e := range m.People {
		r.People = append(r.People, reportElement(e))
	}
	for _, e := range m.ExternalSystems {
		r.ExternalSystems = append(r.ExternalSystems, reportElement(e))
	}
	for _, e := range m.Relationships {
		r.Relationships = append(r.Relationships, reportRelationship(e))
	}
	containers := make(map[string]int, len(m.Containers))
	for _, c := range m.Containers {
		containers[c.ID] = len(r.Containers)
		r.Containers = append(r.Containers, reportContainer{ID: c.ID, Name: c.Name, Description: c.Description, Technology: c.Technology, Components: []string{}})
	}
	layers := make(map[string]int, len(m.Layers))
	for _, l := range m.Layers {
		grants := make([]reportGrant, 0, len(l.External))
		for _, e := range l.External {
			grants = append(grants, reportGrant(e))
		}
		layers[l.ID] = len(r.Layers)
		r.Layers = append(r.Layers, reportLayer{ID: l.ID, Directory: l.Directory, Description: l.Description, Isolated: l.Isolated, Uses: nonNil(l.Uses), External: grants, Components: []string{}})
	}
	for _, c := range m.Components {
		l, ok := model.ComponentLayer(m, c)
		if !ok {
			return nil, errors.New("cannot determine the component layer")
		}
		r.Components = append(r.Components, reportComponent{ID: c.ID, Description: c.Description, Packages: nonNil(c.Packages), Containers: nonNil(c.Containers), Layer: l.ID, DependsOn: nonNil(c.DependsOn), Modules: nonNil(c.Modules)})
		i := layers[l.ID]
		r.Layers[i].Components = append(r.Layers[i].Components, c.ID)
		for _, id := range c.Containers {
			i := containers[id]
			r.Containers[i].Components = append(r.Containers[i].Components, c.ID)
		}
	}
	return r, nil
}

func nonNil(values []string) []string { return append([]string{}, values...) }

// addObservations makes the report version 2 for one selected build.
func (r *architectureReport) addObservations(o code.Observations) {
	r.ReportVersion, r.Scope, r.Observations = 2, "observed", &o
}

// groupedRelationships groups by the first occurrence of each source.
func groupedRelationships(rows []reportRelationship) []model.Relationship {
	groups := map[string][]model.Relationship{}
	order := []string{}
	for _, row := range rows {
		if _, ok := groups[row.From]; !ok {
			order = append(order, row.From)
		}
		groups[row.From] = append(groups[row.From], model.Relationship(row))
	}
	result := make([]model.Relationship, 0, len(rows))
	for _, id := range order {
		result = append(result, groups[id]...)
	}
	return result
}

// indexContainerRelationships keeps each relationship in at most two containers.
func indexContainerRelationships(rows []reportRelationship, containers []reportContainer) map[string][]reportRelationship {
	result := make(map[string][]reportRelationship, len(containers))
	for _, c := range containers {
		result[c.ID] = []reportRelationship{}
	}
	for _, r := range rows {
		if _, ok := result[r.From]; ok {
			result[r.From] = append(result[r.From], r)
		}
		if r.To != r.From {
			if _, ok := result[r.To]; ok {
				result[r.To] = append(result[r.To], r)
			}
		}
	}
	return result
}
