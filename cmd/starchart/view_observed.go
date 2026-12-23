package main

import (
	"fmt"
	"html/template"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/finding"
)

// siteKey identifies one import occurrence of one package variant.
type siteKey struct {
	source       code.InspectionSelector
	file         string
	line, column int
}

type observedSite struct {
	ID, File     string
	Line, Column int
	Source       code.InspectionEndpoint
}

type unassignedFinding struct {
	Source  code.InspectionEndpoint
	SiteID  string // empty for a finding of the package
	Finding finding.Finding
}

type observedStep struct {
	SiteID string
	From   code.InspectionEndpoint
	Step   code.InspectionStep
}

// observedIndex holds the local fragments of one observed report. The numeric
// fragments keep names from the source out of the links.
type observedIndex struct {
	endpoints    map[code.InspectionSelector]string
	sites        map[siteKey]string
	components   map[string][]code.InspectionEndpoint
	dependencies map[[2]string][]observedSite
	targets      []code.InspectionEndpoint
	unassigned   []unassignedFinding
}

func siteID(pkg, imp int) string { return fmt.Sprintf("observed-site-%d-%d", pkg, imp) }

// indexObservations accepts nil, which gives an empty index for the declared report.
func indexObservations(o *code.Observations) *observedIndex {
	x := &observedIndex{
		endpoints: map[code.InspectionSelector]string{}, sites: map[siteKey]string{},
		components: map[string][]code.InspectionEndpoint{}, dependencies: map[[2]string][]observedSite{},
	}
	if o == nil {
		return x
	}
	owners := make(map[code.InspectionSelector]string, len(o.Packages))
	for i, p := range o.Packages {
		x.endpoints[p.Source.Selector()] = fmt.Sprintf("observed-package-%d", i)
		if p.Owner != nil {
			owners[p.Source.Selector()] = *p.Owner
			x.components[*p.Owner] = append(x.components[*p.Owner], p.Source)
		}
	}
	for i, p := range o.Packages {
		if p.Owner == nil {
			x.addUnassigned(p.Source, "", p.Findings)
		}
		for j, imp := range p.Imports {
			x.addImport(p, imp, siteID(i, j), owners)
		}
	}
	return x
}

func (x *observedIndex) addUnassigned(source code.InspectionEndpoint, id string, findings []finding.Finding) {
	for _, f := range findings {
		x.unassigned = append(x.unassigned, unassignedFinding{Source: source, SiteID: id, Finding: f})
	}
}

func (x *observedIndex) addImport(p code.ObservedPackage, imp code.ObservedImport, id string, owners map[code.InspectionSelector]string) {
	x.sites[siteKey{p.Source.Selector(), imp.File, imp.Line, imp.Column}] = id
	if p.Owner == nil {
		x.addUnassigned(p.Source, id, imp.Findings)
	}
	if imp.To == nil {
		return
	}
	target := imp.To.Selector()
	if _, ok := x.endpoints[target]; !ok {
		x.endpoints[target] = fmt.Sprintf("observed-target-%d", len(x.targets))
		x.targets = append(x.targets, *imp.To)
	}
	if owner, ok := owners[target]; ok && p.Owner != nil {
		edge := [2]string{*p.Owner, owner}
		x.dependencies[edge] = append(x.dependencies[edge], observedSite{ID: id, File: imp.File, Line: imp.Line, Column: imp.Column, Source: p.Source})
	}
}

// steps adds the source of each step, which the path report leaves implicit.
func (x *observedIndex) steps(path code.InspectionPath) []observedStep {
	steps := make([]observedStep, 0, len(path.Steps))
	from := path.From
	for _, s := range path.Steps {
		steps = append(steps, observedStep{SiteID: x.sites[siteKey{from.Selector(), s.File, s.Line, s.Column}], From: from, Step: s})
		from = s.To
	}
	return steps
}

func (x *observedIndex) funcs() template.FuncMap {
	return template.FuncMap{
		"endpointID":        func(e code.InspectionEndpoint) string { return x.endpoints[e.Selector()] },
		"siteID":            siteID,
		"componentPackages": func(id string) []code.InspectionEndpoint { return x.components[id] },
		"dependencySites":   func(from, to string) []observedSite { return x.dependencies[[2]string{from, to}] },
		"steps":             x.steps,
		"targets":           func() []code.InspectionEndpoint { return x.targets },
		"unassigned":        func() []unassignedFinding { return x.unassigned },
	}
}
