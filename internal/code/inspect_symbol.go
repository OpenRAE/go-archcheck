package code

import (
	"context"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

const declarationType = "type"

type selectedDeclaration struct {
	object types.Object
	pkg    *packages.Package
	report InspectionDeclaration
}

// InspectSymbol resolves a declaration and its module uses in one typed build.
func InspectSymbol(ctx context.Context, dir string, tests bool, selector Selector) (SymbolInspection, error) {
	return inspectSymbolWithLoader(ctx, dir, tests, selector, load)
}

func inspectSymbolWithLoader(ctx context.Context, dir string, tests bool, selector Selector, query inspectionLoader) (SymbolInspection, error) {
	b, err := loadInspection(ctx, dir, tests, false, query, nil)
	if err != nil {
		return SymbolInspection{}, err
	}
	declarations, err := b.selectDeclarations(ctx, selector, false)
	if err != nil {
		return SymbolInspection{}, err
	}
	r := SymbolInspection{Version: "1", Query: "symbol", Scope: b.report.Scope, Gaps: semanticGaps(b.report.Gaps), Results: []InspectionSymbolResult{}}
	for _, d := range declarations {
		if d.report.Site == nil {
			r.Gaps = append(r.Gaps, "site")
		}
		r.Results = append(r.Results, InspectionSymbolResult{Declaration: d.report, References: []InspectionReference{}})
	}
	if err = b.references(ctx, declarations, &r); err != nil {
		return SymbolInspection{}, err
	}
	finishSymbolInspection(&r)
	return r, nil
}

func semanticGaps(gaps []string) []string {
	return slices.DeleteFunc(slices.Clone(gaps), func(gap string) bool { return gap == moduleSetting || gap == "site" })
}

func (b inspectionBuild) selectDeclarations(ctx context.Context, selector Selector, typesOnly bool) ([]selectedDeclaration, error) {
	companions, err := inspectionCompanions(ctx, b.graph)
	if err != nil {
		return nil, err
	}
	for _, p := range b.entries {
		if err = semanticPackage(p.pkg); err != nil {
			return nil, err
		}
	}
	var matches []selectedDeclaration
	for _, p := range b.graph {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if syntheticTest(p, b.report.Scope.Tests, companions) || len(p.GoFiles) == 0 {
			continue
		}
		found, selectionErr := b.packageDeclarations(p, selector, typesOnly, companions)
		if selectionErr != nil {
			return nil, selectionErr
		}
		matches = append(matches, found...)
	}
	if err = validateDeclarations(matches); err != nil {
		return nil, err
	}
	return matches, nil
}

func validateDeclarations(matches []selectedDeclaration) error {
	identities := make(map[[3]string]*packages.Package)
	for _, d := range matches {
		key := [3]string{d.report.Package.Path, d.report.Package.Variant, d.pkg.ForTest}
		if prior := identities[key]; prior != nil && prior != d.pkg {
			return ErrInspectionIncomplete
		}
		identities[key] = d.pkg
	}

	if len(matches) == 0 {
		return ErrInspectionNoMatch
	}
	first := matches[0].report
	for _, m := range matches[1:] {
		d := m.report
		if d.Package.Path != first.Package.Path || d.Kind != first.Kind || compareNullable(d.Receiver, first.Receiver) != 0 || d.Name != first.Name {
			return ErrInspectionAmbiguous
		}
	}
	return nil
}

func (b inspectionBuild) packageDeclarations(p *packages.Package, selector Selector, typesOnly bool, companions map[string]bool) ([]selectedDeclaration, error) {
	if !slices.ContainsFunc(selector.candidates[:], func(c selectorCandidate) bool { return c.path == p.PkgPath }) {
		return nil, nil
	}
	if !inspectionPath(p.PkgPath) || (p.ForTest != "" && !inspectionPath(p.ForTest)) {
		return nil, ErrInspectionIncomplete
	}
	if err := semanticPackage(p); err != nil {
		return nil, err
	}
	var found []selectedDeclaration
	for _, candidate := range selector.candidates {
		if candidate.path == "" || p.PkgPath != candidate.path {
			continue
		}
		obj, kind := semanticObject(p.Types, candidate)
		if obj == nil || (typesOnly && kind != declarationType) {
			continue
		}
		d, err := b.selectedDeclaration(p, obj, kind, candidate.receiver, companions)
		if err != nil {
			return nil, err
		}
		found = append(found, d)
	}
	return found, nil
}

func semanticObject(pkg *types.Package, c selectorCandidate) (types.Object, string) {
	obj := pkg.Scope().Lookup(c.name)
	if c.receiver != "" {
		return semanticMethod(pkg, c)
	}
	switch obj.(type) {
	case *types.Func:
		return obj, "func"
	case *types.Var:
		return obj, "var"
	case *types.Const:
		return obj, "const"
	case *types.TypeName:
		return obj, declarationType
	default:
		return nil, ""
	}
}

func semanticMethod(pkg *types.Package, c selectorCandidate) (types.Object, string) {
	obj, ok := pkg.Scope().Lookup(c.receiver).(*types.TypeName)
	if !ok || obj.IsAlias() {
		return nil, ""
	}
	named, ok := obj.Type().(*types.Named)
	if !ok {
		return nil, ""
	}
	if iface, ok := named.Underlying().(*types.Interface); ok {
		for m := range iface.ExplicitMethods() {
			if m.Name() == c.name && methodReceiver(m) == named {
				return m, "interface-method"
			}
		}
		return nil, ""
	}
	for m := range named.Methods() {
		if m.Name() == c.name && methodReceiver(m) == named {
			return m, "method"
		}
	}
	return nil, ""
}

func methodReceiver(fn *types.Func) types.Type {
	sig, ok := fn.Origin().Type().(*types.Signature)
	if !ok || sig.Recv() == nil {
		return nil
	}
	typ := types.Unalias(sig.Recv().Type())
	if ptr, ok := typ.(*types.Pointer); ok {
		typ = types.Unalias(ptr.Elem())
	}
	if named, ok := typ.(*types.Named); ok {
		return named.Origin()
	}
	return typ
}

func (b inspectionBuild) selectedDeclaration(p *packages.Package, obj types.Object, kind, receiver string, companions map[string]bool) (selectedDeclaration, error) {
	identity, err := inspectionIdentity(p, companions)
	if err != nil {
		return selectedDeclaration{}, err
	}
	d := InspectionDeclaration{Package: declarationIdentity(identity), Kind: kind, Name: obj.Name()}
	if receiver != "" {
		d.Receiver = new(receiver)
	}
	site, err := b.declarationSite(p, obj)
	if err != nil {
		return selectedDeclaration{}, err
	}
	d.Site = site
	return selectedDeclaration{object: obj, pkg: p, report: d}, nil
}
