package code

import (
	"bytes"
	"encoding/json"
	"go/version"
	"slices"

	"github.com/autarchy-ai/starchart/internal/model"
)

// ComparisonError is a safe public diagnostic that contains no report data.
type ComparisonError string

func (e ComparisonError) Error() string { return string(e) }

// Base report errors are fixed diagnostic categories.
const (
	ErrBaseMalformed ComparisonError = "base report is malformed; write it again with starchart inspect -components -json"
	ErrBaseVersion   ComparisonError = "base report is incompatible: not component report version 2"
)

// parseComponentBase accepts only the unchanged JSON output of a complete component report.
// It builds the report again from its evidence, so false counts, owners and order fail.
func parseComponentBase(data []byte) (ComponentInspection, error) {
	var r ComponentInspection
	if err := json.Unmarshal(data, &r); err != nil {
		return ComponentInspection{}, ErrBaseMalformed
	}
	if r.Query != "components" || r.Version != "2" {
		return ComponentInspection{}, ErrBaseVersion
	}
	if item := incompleteItem(r); item != "" {
		return ComponentInspection{}, ComparisonError("base report is incomplete: " + item)
	}
	rebuilt, ok := rebuildComponents(r)
	if !ok {
		return ComponentInspection{}, ErrBaseMalformed
	}
	var canonical bytes.Buffer
	if err := json.NewEncoder(&canonical).Encode(rebuilt); err != nil || !bytes.Equal(canonical.Bytes(), data) {
		return ComponentInspection{}, ErrBaseMalformed
	}
	return rebuilt, nil
}

// incompleteItem names the first missing evidence of a report.
func incompleteItem(r ComponentInspection) string {
	if r.Component != nil {
		return "component filter"
	}
	return incompleteBuild(r.Scope, r.Gaps)
}

// incompleteBuild names the first unknown setting of a build, or its evidence gap.
func incompleteBuild(s InspectionScope, gaps []string) string {
	switch {
	case s.GoVersion == nil:
		return "unknown goVersion"
	case s.GOOS == nil:
		return "unknown goos"
	case s.GOARCH == nil:
		return "unknown goarch"
	case s.Tags == nil:
		return "unknown tags"
	case s.Cgo == nil:
		return "unknown cgo"
	case len(gaps) > 0:
		return "evidence gap"
	}
	return ""
}

// rebuildComponents measures the packages and imports of a complete report again.
func rebuildComponents(r ComponentInspection) (ComponentInspection, bool) {
	if !validBaseScope(r.Scope) {
		return ComponentInspection{}, false
	}
	ids := make([]string, 0, len(r.Components))
	known := map[string]bool{}
	for _, component := range r.Components {
		if known[component.ID] {
			return ComponentInspection{}, false
		}
		known[component.ID] = true
		ids = append(ids, component.ID)
	}
	c := newComponentMeasurement(&model.Model{Module: r.Scope.Module, TestSupport: r.TestSupport})
	for _, a := range r.Assignments {
		if !known[a.Component] || !validImportPath(a.Package) || !model.Within(a.Package, r.Scope.Module) || isTestSupport(c.model, a.Package) {
			return ComponentInspection{}, false
		}
		c.owners[a.Package] = a.Component
	}
	for _, imp := range componentImports(r) {
		if !c.addBaseImport(imp) {
			return ComponentInspection{}, false
		}
	}
	scope := r.Scope
	scope.Tags = canonicalTags(scope.Tags)
	return c.report(scope, []string{}, ids), true
}

func validBaseScope(s InspectionScope) bool {
	return validImportPath(s.Module) && validBuild(s) && !s.Tests
}

// validBuild checks the toolchain and the target of a report. Null values are valid.
func validBuild(s InspectionScope) bool {
	target := func(p port) bool {
		return (s.GOOS == nil || p.goos == *s.GOOS) && (s.GOARCH == nil || p.goarch == *s.GOARCH)
	}
	return (s.GoVersion == nil || version.IsValid(*s.GoVersion)) && slices.ContainsFunc(ports(), target)
}

func validImportPath(path string) bool { return model.NativeName("go", path) }

func (c *componentMeasurement) addBaseImport(imp ComponentImport) bool {
	from, to := c.owners[imp.From], c.owners[imp.To]
	if from == "" || to == "" || imp.From == imp.To {
		return false
	}
	for _, s := range imp.Sites {
		if s.File == "" || s.Line < 1 || s.Column < 1 {
			return false
		}
		c.addSite(componentPair{imp.From, imp.To}, componentPair{from, to}, s)
	}
	return true
}

// componentImports gives every package pair of a report, sorted without regard to owners.
func componentImports(r ComponentInspection) []ComponentImport {
	imports := []ComponentImport{}
	for _, edge := range slices.Concat(r.Edges, r.Internal) {
		imports = append(imports, edge.Imports...)
	}
	slices.SortFunc(imports, func(a, b ComponentImport) int {
		return compareComponentPairs(importPair(a), importPair(b))
	})
	return imports
}

func importPair(i ComponentImport) componentPair { return componentPair{i.From, i.To} }
