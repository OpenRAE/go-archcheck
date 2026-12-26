package code

import (
	"context"
	"go/ast"
	"go/types"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/types/typeutil"
)

type referenceScanner struct {
	build    inspectionBuild
	pkg      *packages.Package
	identity InspectionIdentity
	// lists gives the lists that receive each use of an original object.
	lists func(types.Object) []*[]InspectionReference
	calls map[*ast.Ident]string
	err   error
}

func (b inspectionBuild) references(ctx context.Context, declarations []selectedDeclaration, r *SymbolInspection) error {
	targets := make(map[types.Object]int, len(declarations))
	for i, d := range declarations {
		targets[semanticOrigin(d.object)] = i
	}
	for _, entry := range b.entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		typed, err := b.scanReferences(ctx, entry, targets, r.Results)
		if err != nil {
			return err
		}
		if !typed {
			r.Gaps = append(r.Gaps, "syntax")
		}
	}
	return nil
}

// scanReferences appends the uses of the targets in one package variant to
// their results. It returns false when a file has no typed original syntax,
// and scans the other files.
func (b inspectionBuild) scanReferences(ctx context.Context, entry inspectedPackage, targets map[types.Object]int, results []InspectionSymbolResult) (bool, error) {
	complete := true
	scanner := newReferenceScanner(b, entry, func(obj types.Object) []*[]InspectionReference {
		if index, ok := targets[obj]; ok {
			return []*[]InspectionReference{&results[index].References}
		}
		return nil
	})
	for _, name := range entry.pkg.GoFiles {
		typed, err := scanner.scanFile(ctx, name)
		if err != nil {
			return false, err
		}
		complete = complete && typed
	}
	return complete, nil
}

func newReferenceScanner(b inspectionBuild, entry inspectedPackage, lists func(types.Object) []*[]InspectionReference) *referenceScanner {
	identity := InspectionIdentity{Path: entry.report.Path, Variant: entry.report.Variant, ForTest: entry.report.ForTest}
	return &referenceScanner{build: b, pkg: entry.pkg, identity: identity, lists: lists}
}

// scanFile returns false when the file has no typed original syntax.
func (s *referenceScanner) scanFile(ctx context.Context, name string) (bool, error) {
	syntax, _, typed, err := inspectionSyntax(s.pkg, name)
	if err != nil || !typed {
		return false, err
	}
	s.calls = make(map[*ast.Ident]string)
	s.scan(ctx, syntax, InspectionFrom{Kind: "package"})
	return true, s.err
}

func (s *referenceScanner) scan(ctx context.Context, node ast.Node, from InspectionFrom) {
	ast.Inspect(node, func(n ast.Node) bool {
		if s.err != nil {
			return false
		}
		if s.err = ctx.Err(); s.err != nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncDecl:
			s.scanFunction(ctx, n)
			return false
		case *ast.CallExpr:
			s.call(n)
		case *ast.SelectorExpr:
			s.selection(n)
		case *ast.Ident:
			if file, ok := node.(*ast.File); ok && n == file.Name {
				return true
			}
			s.identifier(n, from)
		}
		return true
	})
}

func (s *referenceScanner) scanFunction(ctx context.Context, fn *ast.FuncDecl) {
	obj, ok := s.pkg.TypesInfo.Defs[fn.Name].(*types.Func)
	if !ok {
		s.err = ErrInspectionIncomplete
		return
	}
	site, err := semanticSite(s.pkg, s.build.root, fn.Name.Pos())
	if err != nil {
		s.err = err
		return
	}
	from := InspectionFrom{Kind: "func", Name: new(fn.Name.Name), Line: new(site.Line), Column: new(site.Column)}
	if receiver, ok := methodReceiver(obj).(*types.Named); ok {
		from.Kind = "method"
		from.Receiver = new(receiver.Obj().Name())
	}
	s.scan(ctx, fn.Type, from)
	if fn.Recv != nil {
		s.scan(ctx, fn.Recv, from)
	}
	if fn.Body != nil {
		s.scan(ctx, fn.Body, from)
	}
}

func (s *referenceScanner) identifier(id *ast.Ident, from InspectionFrom) {
	if id.Name == "_" {
		return
	}
	info := s.pkg.TypesInfo
	obj, used := info.Uses[id]
	_, defined := info.Defs[id]
	if !used && !defined {
		s.err = ErrInspectionIncomplete
		return
	}
	if obj == nil {
		return
	}
	lists := s.lists(semanticOrigin(obj))
	if len(lists) == 0 {
		return
	}
	site, err := semanticSite(s.pkg, s.build.root, id.Pos())
	if err != nil {
		s.err = err
		return
	}
	use := s.calls[id]
	if use == "" {
		use = "reference"
		if _, ok := obj.(*types.Func); ok {
			use = "value"
		}
	}
	for _, list := range lists {
		*list = append(*list, InspectionReference{Package: s.identity, Site: site, Use: use, From: from})
	}
}

func (s *referenceScanner) selection(expr *ast.SelectorExpr) {
	info := s.pkg.TypesInfo
	if ident, ok := expr.X.(*ast.Ident); ok {
		if _, ok := info.Uses[ident].(*types.PkgName); ok {
			return
		}
	}
	sel := info.Selections[expr]
	if sel == nil || semanticOrigin(sel.Obj()) != semanticOrigin(info.Uses[expr.Sel]) {
		s.err = ErrInspectionIncomplete
	}
}

func (s *referenceScanner) call(call *ast.CallExpr) {
	info := s.pkg.TypesInfo
	id := calleeIdentifier(info, call.Fun)
	if id == nil {
		return
	}
	obj := info.Uses[id]
	if obj == nil {
		s.err = ErrInspectionIncomplete
		return
	}
	if fn := typeutil.StaticCallee(info, call); fn != nil {
		if semanticOrigin(fn) != semanticOrigin(obj) {
			s.err = ErrInspectionIncomplete
			return
		}
		s.calls[id] = "call"
		return
	}
	target := typeutil.Callee(info, call)
	if target == nil {
		return
	}
	switch target.(type) {
	case *types.Var, *types.Func:
		if semanticOrigin(target) != semanticOrigin(obj) {
			s.err = ErrInspectionIncomplete
			return
		}
		s.calls[id] = "dynamic-call"
	}
}

func calleeIdentifier(info *types.Info, expr ast.Expr) *ast.Ident {
	switch expr := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return expr
	case *ast.SelectorExpr:
		return expr.Sel
	case *ast.IndexExpr:
		id := calleeIdentifier(info, expr.X)
		if _, ok := info.Instances[id]; ok {
			return id
		}
	case *ast.IndexListExpr:
		id := calleeIdentifier(info, expr.X)
		if _, ok := info.Instances[id]; ok {
			return id
		}
	}
	return nil
}

func semanticOrigin(obj types.Object) types.Object {
	switch obj := obj.(type) {
	case *types.Func:
		return obj.Origin()
	case *types.Var:
		return obj.Origin()
	default:
		return obj
	}
}
