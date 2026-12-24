package code

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"
)

func inspectFile(p *packages.Package, name, root, mod string, standard map[string]string, evidence *inspectionEvidence) (InspectionFile, error) {
	rel, err := sourcePath(root, name)
	if err != nil || !utf8.ValidString(rel) {
		return InspectionFile{}, ErrInspectionIncomplete
	}
	f := InspectionFile{Path: &rel, Imports: []InspectionImport{}}
	syntax, fset, typed, err := inspectionSyntax(p, name)
	if err != nil {
		return InspectionFile{}, err
	}
	for _, spec := range syntax.Imports {
		imp, target, err := inspectImport(p, spec, mod, standard, typed)
		if err != nil {
			return InspectionFile{}, err
		}
		if f.Path != nil {
			pos := fset.PositionFor(spec.Path.Pos(), false)
			if !pos.IsValid() || pos.Filename != name || pos.Column < 1 {
				return InspectionFile{}, ErrInspectionIncomplete
			}
			imp.Line = &pos.Line
			imp.Column = &pos.Column
		}
		f.Imports = append(f.Imports, imp)
		if evidence != nil {
			evidence.occurrences = append(evidence.occurrences, inspectionOccurrence{source: p, target: target, kind: imp.Kind, module: imp.Module, test: strings.HasSuffix(name, "_test.go"), file: rel, line: *imp.Line, column: *imp.Column})
		}
	}
	return f, nil
}

func inspectionSyntax(p *packages.Package, name string) (*ast.File, *token.FileSet, bool, error) {
	if p.Fset == nil || p.TypesInfo == nil {
		return nil, nil, false, ErrInspectionIncomplete
	}
	for _, syntax := range p.Syntax {
		if p.Fset.PositionFor(syntax.FileStart, false).Filename == name {
			return syntax, p.Fset, true, nil
		}
	}
	fset := token.NewFileSet()
	syntax, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
	if err != nil {
		return nil, nil, false, ErrInspectionIncomplete
	}
	for _, spec := range syntax.Imports {
		literal, unquoteErr := strconv.Unquote(spec.Path.Value)
		if unquoteErr != nil {
			return nil, nil, false, ErrInspectionIncomplete
		}
		if literal == "C" {
			return syntax, fset, false, nil
		}
	}
	return nil, nil, false, ErrInspectionIncomplete
}

func inspectImport(p *packages.Package, spec *ast.ImportSpec, mod string, standard map[string]string, typed bool) (InspectionImport, *packages.Package, error) {
	literal, err := strconv.Unquote(spec.Path.Value)
	if err != nil {
		return InspectionImport{}, nil, ErrInspectionIncomplete
	}
	if literal == "C" {
		return InspectionImport{Path: "C", Kind: cgoImportKind, Replacement: new(noReplacement)}, nil, nil
	}
	target := p.Imports[literal]
	if target == nil {
		return InspectionImport{}, nil, ErrInspectionIncomplete
	}
	if typed {
		obj := p.TypesInfo.PkgNameOf(spec)
		if obj == nil || obj.Imported() == nil || obj.Imported().Path() != target.PkgPath {
			return InspectionImport{}, nil, ErrInspectionIncomplete
		}
	}
	imp, err := inspectionOwner(target, mod, standard)
	return imp, target, err
}

// emptyTestPackage recognizes the empty production placeholder of a test-only directory.
// Nonempty compiled or syntax metadata must never be discarded as a placeholder.
func emptyTestPackage(p *packages.Package, root string) bool {
	if p.ForTest != "" || len(p.GoFiles) != 0 || len(p.CompiledGoFiles) != 0 || len(p.Syntax) != 0 {
		return false
	}
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		name := filepath.Join(p.Dir, entry.Name())
		if _, err := sourcePath(root, name); err != nil {
			return false
		}
		syntax, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.PackageClauseOnly)
		if err == nil && (syntax.Name.Name == p.Name || syntax.Name.Name == p.Name+"_test") {
			return true
		}
	}
	return false
}
