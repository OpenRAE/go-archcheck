package code

import (
	"context"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

const (
	unknownImportKind    = "unknown"
	standardImportKind   = "standard"
	cgoImportKind        = "cgo"
	dependencyImportKind = "dependency"
	inspectionMain       = "main"
	noReplacement        = "none"
)

func inspectionOwner(p *packages.Package, mod string, standard map[string]string) (InspectionImport, error) {
	imp := InspectionImport{Path: p.PkgPath, Kind: unknownImportKind}
	if !inspectionPath(p.PkgPath) {
		return imp, ErrInspectionIncomplete
	}
	if p.Module != nil {
		if p.Module.Error != nil || !inspectionPath(p.Module.Path) {
			return imp, ErrInspectionIncomplete
		}
		imp.Module = &p.Module.Path
		imp.Kind = dependencyImportKind
		imp.Replacement = new(inspectionReplacement(p.Module))
		if p.Module.Path == mod {
			imp.Kind = inspectionMain
			imp.Replacement = new(noReplacement)
		}
		return imp, nil
	}
	if dir, ok := standard[p.PkgPath]; ok {
		physical, err := filepath.EvalSymlinks(p.Dir)
		if err == nil && physical == dir {
			imp.Kind = standardImportKind
			imp.Replacement = new(noReplacement)
		}
	}
	return imp, nil
}

func inspectionReplacement(mod *packages.Module) string {
	if mod.Replace == nil {
		return noReplacement
	}
	if mod.Replace.Version != "" {
		return moduleSetting
	}
	return "local"
}

func standardPackages(ctx context.Context, config packages.Config, graph []*packages.Package, query inspectionLoader) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	needed := false
	for _, p := range graph {
		if p.Module == nil {
			needed = true
			break
		}
	}
	if !needed {
		return map[string]string{}, nil
	}
	config.Mode = packages.NeedName | packages.NeedFiles
	config.Tests = false
	roots, queryErr := query(&config, "std")
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if queryErr != nil {
		roots = nil
	}
	standard := make(map[string]string)
	for _, p := range roots {
		if dir, err := filepath.EvalSymlinks(p.Dir); err == nil {
			standard[p.PkgPath] = dir
		}
	}
	return standard, nil
}
