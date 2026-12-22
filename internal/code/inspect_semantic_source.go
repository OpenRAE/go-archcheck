package code

import (
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

func semanticPackage(p *packages.Package) error {
	if p.IllTyped || p.Types == nil || p.Fset == nil || p.TypesInfo == nil {
		return ErrInspectionIncomplete
	}
	info := p.TypesInfo
	if info.Types == nil || info.Defs == nil || info.Uses == nil || info.Selections == nil || info.Instances == nil {
		return ErrInspectionIncomplete
	}
	return nil
}

func (b inspectionBuild) declarationSite(p *packages.Package, obj types.Object) (*InspectionSite, error) {
	selected, err := inspectionModule(p.Module, b.root, b.report.Scope.Module)
	if err != nil || !selected {
		return nil, err
	}
	pos := p.Fset.PositionFor(obj.Pos(), false)
	if !slices.Contains(p.GoFiles, pos.Filename) {
		return nil, nil //nolint:nilnil // Compiler-only declarations have no original source site.
	}
	site, err := semanticSite(p, b.root, obj.Pos())
	return &site, err
}

func semanticSite(p *packages.Package, root string, pos token.Pos) (InspectionSite, error) {
	position := p.Fset.PositionFor(pos, false)
	if !position.IsValid() || position.Column < 1 || !slices.Contains(p.GoFiles, position.Filename) {
		return InspectionSite{}, ErrInspectionIncomplete
	}
	rel, err := sourcePath(root, position.Filename)
	if err != nil {
		return InspectionSite{}, ErrInspectionIncomplete
	}
	return InspectionSite{File: rel, Line: position.Line, Column: position.Column}, nil
}
