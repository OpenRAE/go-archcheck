package code

import (
	"context"
	"errors"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"
)

// Inspection is the versioned inventory of one active Go build.
type Inspection struct {
	Version  string              `json:"version"`
	Scope    InspectionScope     `json:"scope"`
	Gaps     []string            `json:"gaps"`
	Packages []InspectionPackage `json:"packages"`
}

// InspectionScope records settings supported by build evidence. Nil means unknown.
type InspectionScope struct {
	Module    string   `json:"module"`
	GoVersion *string  `json:"goVersion"`
	GOOS      *string  `json:"goos"`
	GOARCH    *string  `json:"goarch"`
	Tags      []string `json:"tags"`
	Cgo       *bool    `json:"cgo"`
	Tests     bool     `json:"tests"`
}

// InspectionPackage retains a single package variant and all its source files.
type InspectionPackage struct {
	Path    string           `json:"path"`
	Name    string           `json:"name"`
	Variant string           `json:"variant"`
	ForTest *string          `json:"forTest"`
	Files   []InspectionFile `json:"files"`
}

// InspectionFile is an original Go source file within the module.
type InspectionFile struct {
	Path    *string            `json:"path"`
	Imports []InspectionImport `json:"imports"`
}

// InspectionImport is one direct import occurrence, anchored at its path literal.
type InspectionImport struct {
	Path        string  `json:"path"`
	Kind        string  `json:"kind"`
	Module      *string `json:"module"`
	Replacement *string `json:"replacement"`
	Line        *int    `json:"line"`
	Column      *int    `json:"column"`
}

// Inspection errors are fixed categories; callers must not disclose raw loader errors.
var (
	ErrInspectionRoot       = errors.New("check go.mod in the current directory")
	ErrInspectionLoad       = errors.New("check the Go build and its dependencies")
	ErrInspectionIncomplete = errors.New("incomplete package inventory")
)

// Inspect loads the current build without reading an architecture model or merging variants.
func Inspect(ctx context.Context, dir string, tests bool) (Inspection, error) {
	return inspectWithLoader(ctx, dir, tests, load)
}

type inspectionLoader func(*packages.Config, ...string) ([]*packages.Package, error)

func inspectWithLoader(ctx context.Context, dir string, tests bool, query inspectionLoader) (Inspection, error) {
	return inspectWithEvidence(ctx, dir, tests, query, nil)
}

func inspectWithEvidence(ctx context.Context, dir string, tests bool, query inspectionLoader, evidence *inspectionEvidence) (Inspection, error) {
	if err := ctx.Err(); err != nil {
		return Inspection{}, err
	}
	mod, err := modulePath(dir)
	if err != nil || !inspectionPath(mod) {
		return Inspection{}, ErrInspectionRoot
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return Inspection{}, ErrInspectionRoot
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Inspection{}, ErrInspectionRoot
	}
	env := append(os.Environ(), "GOPACKAGESDRIVER=off")
	if err = checkBuildFlags(ctx, env); err != nil {
		if ctx.Err() != nil {
			return Inspection{}, ctx.Err()
		}
		return Inspection{}, ErrInspectionLoad
	}
	config := packages.Config{Context: ctx, Dir: root, Env: env, Tests: tests, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}
	roots, err := query(&config, "./...")
	if ctx.Err() != nil {
		return Inspection{}, ctx.Err()
	}
	if err != nil {
		return Inspection{}, ErrInspectionLoad
	}
	if err = inspectionRoots(roots); err != nil {
		return Inspection{}, err
	}
	r := Inspection{Version: "1", Scope: inspectionScope(mod, tests, env), Gaps: []string{}, Packages: []InspectionPackage{}}
	graph, err := inspectionGraph(ctx, roots)
	if err != nil {
		return Inspection{}, err
	}
	standard, err := standardPackages(ctx, config, graph, query)
	if err != nil {
		return Inspection{}, err
	}
	r.Packages, err = inspectionEntries(ctx, graph, root, mod, tests, standard, evidence)
	if err != nil {
		return Inspection{}, err
	}
	if err = finishInspection(&r); err != nil {
		return Inspection{}, err
	}
	return r, nil
}

func inspectionGraph(ctx context.Context, roots []*packages.Package) ([]*packages.Package, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	seen := make(map[*packages.Package]bool)
	pending := slices.Clone(roots)
	var graph []*packages.Package
	for len(pending) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[p] {
			continue
		}
		seen[p] = true
		for _, e := range p.Errors {
			if !emptyPackageError(p, e, false) {
				return nil, ErrInspectionLoad
			}
		}
		graph = append(graph, p)
		for _, target := range p.Imports {
			pending = append(pending, target)
		}
	}
	return graph, nil
}

func syntheticTest(p *packages.Package, tests bool, companions map[string]bool) bool {
	base, ok := strings.CutSuffix(p.PkgPath, ".test")
	return tests && ok && p.Name == inspectionMain && p.ForTest == "" && len(p.GoFiles) == 1 && filepath.Ext(p.GoFiles[0]) != ".go" && companions[base+"\x00"+p.Dir]
}

func inspectPackage(p *packages.Package, root, mod string, standard map[string]string, companions map[string]bool, evidence *inspectionEvidence) (InspectionPackage, error) {
	if !token.IsIdentifier(p.Name) || (!inspectionPath(p.PkgPath) || (p.ForTest != "" && !inspectionPath(p.ForTest))) || len(p.GoFiles) == 0 || p.Module.Error != nil {
		return InspectionPackage{}, ErrInspectionIncomplete
	}
	identity, err := inspectionIdentity(p, companions)
	if err != nil {
		return InspectionPackage{}, err
	}
	entry := InspectionPackage{Path: p.PkgPath, Name: p.Name, Variant: identity.Variant, Files: []InspectionFile{}}
	if p.ForTest != "" {
		entry.ForTest = &p.ForTest
	}
	for _, name := range p.GoFiles {
		file, err := inspectFile(p, name, root, mod, standard, evidence)
		if err != nil {
			return InspectionPackage{}, err
		}
		entry.Files = append(entry.Files, file)
	}
	return entry, nil
}

func externalTestFiles(p *packages.Package) bool {
	for _, name := range p.GoFiles {
		if !strings.HasSuffix(name, "_test.go") || filepath.Dir(name) != p.Dir {
			return false
		}
	}
	return len(p.GoFiles) > 0
}

func inspectionPath(value string) bool {
	return value != "" && utf8.ValidString(value) && path.Clean(value) == value && !strings.HasPrefix(value, ".") && !strings.HasPrefix(value, "/") && !strings.ContainsAny(value, "\\:\x00\r\n\t ")
}

func inspectionEntries(ctx context.Context, graph []*packages.Package, root, mod string, tests bool, standard map[string]string, evidence *inspectionEvidence) ([]InspectionPackage, error) {
	companions, err := inspectionCompanions(ctx, graph)
	if err != nil {
		return nil, err
	}
	entries := []InspectionPackage{}
	identities := make(map[[3]string]bool)
	for _, p := range graph {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		selected, err := inspectionModule(p.Module, root, mod)
		if err != nil {
			return nil, err
		}
		if !selected || syntheticTest(p, tests, companions) {
			continue
		}
		if emptyTestPackage(p, root) {
			continue
		}
		entry, err := inspectPackage(p, root, mod, standard, companions, evidence)
		if err != nil {
			return nil, err
		}
		key := [3]string{entry.Path, entry.Variant, p.ForTest}
		if identities[key] {
			return nil, ErrInspectionIncomplete
		}
		identities[key] = true
		evidence.recordPackage(p, entry, companions)
		entries = append(entries, entry)
	}
	return entries, nil
}

func inspectionCompanions(ctx context.Context, graph []*packages.Package) (map[string]bool, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	companions := make(map[string]bool)
	for _, p := range graph {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		companions[p.PkgPath+"\x00"+p.Dir] = true
	}
	return companions, nil
}

func inspectionModule(module *packages.Module, root, mod string) (bool, error) {
	if module == nil {
		return false, nil
	}
	if module.Error != nil || !inspectionPath(module.Path) || module.Replace != nil && module.Replace.Error != nil {
		return false, ErrInspectionIncomplete
	}
	if module.Dir == "" {
		if module.Path == mod {
			return false, ErrInspectionIncomplete
		}
		return false, nil
	}
	dir, err := filepath.EvalSymlinks(module.Dir)
	if err != nil {
		return false, ErrInspectionIncomplete
	}
	if (dir == root) != (module.Path == mod) {
		return false, ErrInspectionIncomplete
	}
	return dir == root, nil
}

func inspectionRoots(roots []*packages.Package) error {
	for _, p := range roots {
		if len(p.GoFiles) == 0 && len(p.CompiledGoFiles) == 0 && len(p.Errors) > 0 {
			continue
		}
		if p.Module == nil {
			return ErrInspectionIncomplete
		}
	}
	return nil
}
