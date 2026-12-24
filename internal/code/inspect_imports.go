package code

import (
	"context"
	"encoding/json/v2"
	"errors"

	"golang.org/x/tools/go/packages"

	"github.com/autarchy-ai/starchart/internal/model"
)

const (
	goKind = "go"
	// localVersion selects a main module of the build, which has no version.
	localVersion = "local"
)

// Import report errors are fixed categories without input values.
var (
	ErrImportScope  = errors.New("set GOOS, GOARCH and CGO_ENABLED, clear GOEXPERIMENT, GOFIPS140 and settings such as GOAMD64, and omit -race, -msan, -asan and -compiler from GOFLAGS")
	ErrImportReport = errors.New("a name or size does not fit import report version 1")
)

// InspectImports gives the import report of one Go build as one JSON line that the system check accepts.
// The header supplies the producer, unit and revision. The bindings use the original module path as the key.
func InspectImports(ctx context.Context, dir string, tests bool, header model.ImportReport, bindings map[string]model.Binding) ([]byte, error) {
	evidence := &inspectionEvidence{sources: map[*packages.Package]InspectionSelector{}}
	build, err := loadInspection(ctx, dir, tests, true, load, evidence)
	if err != nil {
		return nil, err
	}
	if err = addBuildSettings(ctx, dir, &build.report, load); err != nil {
		return nil, err
	}
	scope := build.report.Scope
	if scope.GOOS == nil || scope.GOARCH == nil || scope.Tags == nil || scope.Cgo == nil {
		return nil, ErrImportScope
	}
	header.Version = "1"
	header.Scope = model.BuildScope{Language: goKind, GOOS: *scope.GOOS, GOARCH: *scope.GOARCH, Tags: scope.Tags, Cgo: scope.Cgo, Tests: tests}
	header.Coverage = model.Coverage{Status: "complete", Gaps: []string{}}
	header.Imports = evidence.imports(bindings)
	return encodeImportReport(header)
}

// encodeImportReport applies the parser of the system check to the exact output bytes.
func encodeImportReport(report model.ImportReport) ([]byte, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return nil, ErrImportReport
	}
	data = append(data, '\n')
	if _, err := model.ParseImportReport(data); err != nil {
		return nil, ErrImportReport
	}
	return data, nil
}

func (e *inspectionEvidence) imports(bindings map[string]model.Binding) []model.ImportEvidence {
	imports := make([]model.ImportEvidence, 0, len(e.occurrences))
	for _, o := range e.occurrences {
		if o.kind == cgoImportKind {
			continue
		}
		source := e.sources[o.source]
		if source.Variant == externalVariant {
			// The path of an external test can be outside the module root.
			source.Path = source.ForTest
		}
		imports = append(imports, model.ImportEvidence{
			Source:     source.Path,
			Target:     o.target.PkgPath,
			Site:       model.Site{Path: o.file, Line: o.line, Column: o.column},
			Resolution: importResolution(o, bindings),
		})
	}
	return ordered(imports)
}

func importResolution(o inspectionOccurrence, bindings map[string]model.Binding) model.Resolution {
	switch o.kind {
	case standardImportKind, unknownImportKind:
		return model.Resolution{Kind: o.kind}
	case inspectionMain:
		return model.Resolution{Kind: goKind, Module: o.target.Module.Path, Version: localVersion}
	}
	binding := bindings[o.target.Module.Path]
	selection, ok := moduleSelection(o.target.Module, binding.Provider)
	if !ok {
		return model.Resolution{Kind: unknownImportKind}
	}
	bound := binding.Resolution
	bound.Revision = ""
	if sameResolution(selection, bound) {
		return binding.Resolution
	}
	if selection.Replacement != nil && selection.Replacement.Local != "" {
		return model.Resolution{Kind: unknownImportKind}
	}
	return selection
}

// moduleSelection gives the selection of the build. The provider names a local replacement.
func moduleSelection(module *packages.Module, provider string) (model.Resolution, bool) {
	selection := model.Resolution{Kind: goKind, Module: module.Path, Version: module.Version}
	if module.Main {
		selection.Version = localVersion
	}
	if replace := module.Replace; replace != nil {
		selection.Replacement = &model.Replacement{Module: replace.Path, Version: replace.Version}
		if replace.Version == "" {
			if provider == "" || !declaresModule(module) {
				return model.Resolution{}, false
			}
			selection.Replacement = &model.Replacement{Local: provider}
		}
	}
	return selection, selection.Version != ""
}

// declaresModule rejects a local replacement by the source of a different module.
// A vendored build gives no module directory, so its source has no evidence.
func declaresModule(module *packages.Module) bool {
	if module.Dir == "" {
		return false
	}
	declared, err := modulePath(module.Dir)
	return err == nil && declared == module.Path
}
