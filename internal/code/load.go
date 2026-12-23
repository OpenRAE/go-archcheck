// Package code loads the Go packages of a module and checks them against an
// architecture model.
package code

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"golang.org/x/mod/modfile"
	"golang.org/x/tools/go/packages"
)

// maxLoadErrors bounds the package errors that Load reports.
const (
	maxLoadErrors = 10
	goModFile     = "go.mod"
)

// A Graph is the Go code of one module, as the checks see it.
type Graph struct {
	// Module is the path of the module.
	Module string
	// Packages are the packages of the module, each with its test files.
	Packages []Package
	// Unread are the paths that match the pattern ./..., but that the checks
	// cannot read: Go files that build constraints exclude or that use cgo,
	// and directories that cannot be listed.
	Unread []string
}

// A Package is one package of the module.
type Package struct {
	// Path is the import path. The files of an external test package belong
	// to the package that they test.
	Path string
	// Files are the Go files of the package, with its test files.
	Files []File
}

// A File is one Go file of a package.
type File struct {
	// Name is the path of the file, relative to the module root, with
	// forward slashes.
	Name string
	// Test reports whether the file is a test file.
	Test bool
	// Imports are the import declarations of the file.
	Imports []Import
	// Symbols are the uses of symbols from other packages.
	Symbols []Symbol
}

// An Import is one import declaration of a file.
type Import struct {
	// Path is the import path.
	Path string
	// Module is the path of the module of the imported package. It is empty
	// for a package of the standard library.
	Module string
	// Line is the physical line of the declaration in File.Name.
	Line int
}

// A Symbol is one use of a package-level function or variable of another
// package, or of a builtin function.
type Symbol struct {
	// Name is "importpath.Name", or the name of a builtin function.
	Name string
	// Line is the physical line of the use in File.Name.
	Line int
}

// Load loads every package of the Go module in dir, with its test files. A
// module with no package gives a graph with no packages. It first loads the
// packages for the environment of the process. When build constraints
// exclude a Go file, it loads the packages of the unread files again for each
// port that includes one of them. The go command selects the files for a port
// with the effective build settings of the port. Cancellation of ctx stops
// package loading and prevents further target loads.
func Load(ctx context.Context, dir string) (Graph, error) {
	if err := contextError(ctx); err != nil {
		return Graph{}, err
	}
	modPath, err := modulePath(dir)
	if err != nil {
		return Graph{}, err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return Graph{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Graph{}, fmt.Errorf("resolve module directory: %w", err)
	}
	if err = checkBuildFlags(ctx, root, nil); err != nil {
		return Graph{}, err
	}
	b := graphBuilder{root: root, byPath: make(map[string]*Package), read: make(map[string]bool)}
	if err = b.add(ctx, nil, []string{"./..."}); err != nil {
		return Graph{}, err
	}
	missed, err := b.addOtherPorts(ctx)
	if err != nil {
		return Graph{}, err
	}
	return b.graph(modPath, missed), nil
}

// contextError returns nil when cancellation is not configured.
func contextError(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}

// addOtherPorts loads files excluded by the host and returns the unread paths.
func (b *graphBuilder) addOtherPorts(ctx context.Context) ([]string, error) {
	fsys := os.DirFS(b.root)
	missed := unread(fsys, ".", b.read)
	ps := ports()
	included, err := includedFiles(ctx, b.root, ps, missed)
	if err != nil {
		return nil, err
	}
	tried := make(map[string]bool)
	for i, p := range ps {
		if err := contextError(ctx); err != nil {
			return nil, err
		}
		matched := slices.DeleteFunc(slices.Clone(included[i]), func(name string) bool {
			return tried[name] || !slices.Contains(missed, name)
		})
		if len(matched) == 0 {
			continue
		}
		if err := b.add(ctx, p.env(), dirPatterns(matched)); err != nil {
			return nil, fmt.Errorf("for %s/%s: %w", p.goos, p.goarch, err)
		}
		for _, name := range matched {
			tried[name] = true
		}
		missed = unread(fsys, ".", b.read)
	}
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	return missed, nil
}

// A port is a target operating system and architecture of the go command.
type port struct {
	goos, goarch string
}

// ports returns the ports of "go tool dist list" in Go 1.27: the first-class
// ports first, and then the other ports. A Go file that only an unlisted port
// builds stays unread.
func ports() []port {
	const list = "linux/amd64 linux/arm64 darwin/arm64 darwin/amd64 windows/amd64 linux/386 linux/arm windows/386 " +
		"aix/ppc64 android/386 android/amd64 android/arm android/arm64 dragonfly/amd64 freebsd/386 freebsd/amd64 " +
		"freebsd/arm freebsd/arm64 illumos/amd64 ios/amd64 ios/arm64 js/wasm linux/loong64 linux/mips linux/mips64 " +
		"linux/mips64le linux/mipsle linux/ppc64 linux/ppc64le linux/riscv64 linux/s390x netbsd/386 netbsd/amd64 " +
		"netbsd/arm netbsd/arm64 openbsd/386 openbsd/amd64 openbsd/arm openbsd/arm64 openbsd/ppc64 openbsd/riscv64 " +
		"plan9/386 plan9/amd64 plan9/arm solaris/amd64 wasip1/wasm windows/arm64"
	var result []port
	for pair := range strings.FieldsSeq(list) {
		goos, goarch, _ := strings.Cut(pair, "/")
		result = append(result, port{goos: goos, goarch: goarch})
	}
	return result
}

// includedFiles returns, for each port, the Go files of names that the go
// command includes for the port. The names are relative to the root, with
// forward slashes. It asks the go command for the ports concurrently, with a
// maximum of GOMAXPROCS queries at a time. For an error, it returns the error
// of the first port in ps that fails.
func includedFiles(ctx context.Context, root string, ps []port, names []string) ([][]string, error) {
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !strings.HasSuffix(name, ".go") })
	result := make([][]string, len(ps))
	if len(names) == 0 {
		return result, nil
	}
	errs := make([]error, len(ps))
	limit := make(chan struct{}, runtime.GOMAXPROCS(0))
	var wg sync.WaitGroup

	var done <-chan struct{}
	if ctx != nil {
		done = ctx.Done()
	}

schedule:
	for i, p := range ps {
		select {
		case <-done:
			break schedule
		case limit <- struct{}{}:
		}
		if contextError(ctx) != nil {
			<-limit
			break
		}
		wg.Go(func() {
			defer func() { <-limit }()
			result[i], errs[i] = p.includes(ctx, root, names)
		})
	}
	wg.Wait()
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	for i, err := range errs {
		if err != nil {
			return nil, fmt.Errorf("for %s/%s: %w", ps[i].goos, ps[i].goarch, err)
		}
	}
	return result, nil
}

// includes returns the Go files of names that the go command includes for the
// port. The names are relative to the root, with forward slashes. The go
// command lists the files with the environment of the load of the port. Thus
// the selection uses the same build settings as that load, such as the tags
// of GOFLAGS and the architecture feature tags of the port. The cgo build tag
// is off, so a file that imports "C" is not included.
func (p port) includes(ctx context.Context, root string, names []string) ([]string, error) {
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	patterns := dirPatterns(names)
	pkgs, err := packages.Load(&packages.Config{Context: ctx, Mode: packages.NeedFiles, Dir: root, Env: p.env(), Tests: true}, patterns...)
	if contextError(ctx) != nil {
		return nil, contextError(ctx)
	}
	if err != nil {
		return nil, fmt.Errorf("list the files of %s: %w", strings.Join(patterns, " "), err)
	}
	listed := make(map[string]bool)
	for _, pkg := range pkgs {
		for _, file := range pkg.GoFiles {
			if name, ok := strings.CutPrefix(file, root+string(filepath.Separator)); ok {
				listed[filepath.ToSlash(name)] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !listed[name] }), nil
}

// dirPatterns returns the package patterns of the directories of the names,
// in the order of the names, with no repeated pattern. The names are relative
// to the module root, with forward slashes.
func dirPatterns(names []string) []string {
	var patterns []string
	for _, name := range names {
		pattern := "."
		if dir := path.Dir(name); dir != "." {
			pattern = "./" + dir
		}
		if !slices.Contains(patterns, pattern) {
			patterns = append(patterns, pattern)
		}
	}
	return patterns
}

// env returns the environment of the go command for a load of the port.
func (p port) env() []string {
	return append(os.Environ(), "GOOS="+p.goos, "GOARCH="+p.goarch, "CGO_ENABLED=0")
}

// modulePath reads the module path from the go.mod file in dir. It reads the
// file through an os.Root, so the read stays inside dir.
func modulePath(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("open the module directory: %w", err)
	}
	content, err := root.ReadFile(goModFile)
	if err = errors.Join(err, root.Close()); err != nil {
		return "", fmt.Errorf("read the go.mod file: %w", err)
	}
	mod, err := modfile.Parse(goModFile, content, nil)
	if err != nil {
		return "", fmt.Errorf("parse the go.mod file: %w", err)
	}
	if mod.Module == nil || mod.Module.Mod.Path == "" {
		return "", fmt.Errorf("the go.mod file in %s states no module path", dir)
	}
	return mod.Module.Mod.Path, nil
}

// load shares the Go load and package-error boundary between checking and inspection.
func load(config *packages.Config, patterns ...string) ([]*packages.Package, error) {
	if err := contextError(config.Context); err != nil {
		return nil, err
	}
	roots, err := packages.Load(config, patterns...)
	if ctxErr := contextError(config.Context); ctxErr != nil {
		return nil, ctxErr
	}
	if err == nil {
		err = packageErrors(roots)
	}
	if err != nil {
		return nil, fmt.Errorf("load the packages in %s: %w", config.Dir, err)
	}
	return roots, nil
}

// packageErrors joins the errors of the packages and of their imports. It
// reports maxLoadErrors of them, and then the number of the others. The go
// command reports a pattern that matches no package or a package whose files
// are all excluded as an error of a package with no files. These are not errors
// here, unless an excluded package is imported: excluded files stay unread,
// but an import of a package with no files is invalid.
func packageErrors(roots []*packages.Package) error {
	imported := make(map[*packages.Package]bool)
	packages.Visit(roots, func(p *packages.Package) bool {
		for _, dep := range p.Imports {
			imported[dep] = true
		}
		return true
	}, nil)
	var errs []error
	packages.Visit(roots, nil, func(p *packages.Package) {
		if p.Module != nil && p.Module.Error != nil {
			errs = append(errs, errors.New(p.Module.Error.Err))
		}
		if p.Module != nil && p.Module.Replace != nil && p.Module.Replace.Error != nil {
			errs = append(errs, errors.New(p.Module.Replace.Error.Err))
		}
		for _, e := range p.Errors {
			if emptyPackageError(p, e, imported[p]) {
				continue
			}
			errs = append(errs, e)
		}
	})
	if len(errs) > maxLoadErrors {
		errs = append(errs[:maxLoadErrors], fmt.Errorf("and %d more errors", len(errs)-maxLoadErrors))
	}
	return errors.Join(errs...)
}

// emptyPackageError identifies errors for empty packages that can stay unread.
func emptyPackageError(p *packages.Package, e packages.Error, imported bool) bool {
	return len(p.GoFiles) == 0 && len(p.CompiledGoFiles) == 0 &&
		(strings.Contains(e.Msg, "matched no packages") ||
			!imported && e.Kind == packages.ListError && strings.HasPrefix(e.Msg, "build constraints exclude all Go files in "))
}

// modulePaths maps the import path of each package in the import graph of the
// roots to the path of its module. A package of the standard library has no
// module, so it has no entry.
func modulePaths(roots []*packages.Package) map[string]string {
	modules := make(map[string]string)
	packages.Visit(roots, nil, func(p *packages.Package) {
		if p.Module != nil {
			modules[p.PkgPath] = p.Module.Path
		}
	})
	return modules
}

// A graphBuilder merges the packages of one or more loads of a module into one
// Package for each import path. The first load that reads a file gives it.
type graphBuilder struct {
	byPath map[string]*Package
	read   map[string]bool
	root   string
}

// add loads the packages of the module that match the patterns with the
// environment env, and adds the files that no earlier load read. A nil env is
// the environment of the process.
func (b *graphBuilder) add(ctx context.Context, env, patterns []string) error {
	deps, err := load(&packages.Config{Context: ctx, Dir: b.root, Env: env, Tests: true, Mode: packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedModule}, patterns...)
	if err != nil {
		return err
	}
	roots, err := load(&packages.Config{Context: ctx, Dir: b.root, Env: env, Tests: true, Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes |
		packages.NeedTypesInfo | packages.NeedModule | packages.NeedForTest}, patterns...)
	if err != nil {
		return err
	}
	return b.addRoots(roots, modulePaths(deps))
}

// addRoots merges the package variants that go/packages returns for tests.
// A test variant belongs to the package that it tests. A file outside the
// module root, such as the generated main file of a test binary, is not part
// of the graph.
func (b *graphBuilder) addRoots(roots []*packages.Package, modules map[string]string) error {
	companions := make(map[string]bool, len(roots))
	for _, p := range roots {
		companions[p.PkgPath+"\x00"+p.Dir] = true
	}
	for _, p := range roots {
		if syntheticTest(p, true, companions) {
			continue
		}
		if err := b.addPackage(p, modules); err != nil {
			return err
		}
	}
	return nil
}

func (b *graphBuilder) addPackage(p *packages.Package, modules map[string]string) error {
	owner := cmp.Or(p.ForTest, p.PkgPath)
	for _, syntax := range p.Syntax {
		abs := p.Fset.File(syntax.FileStart).Name()
		name, ok := strings.CutPrefix(abs, b.root+string(filepath.Separator))
		if !ok {
			continue
		}
		if _, err := sourcePath(b.root, abs); err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		if b.read[name] {
			continue
		}
		b.read[name] = true
		gp := b.byPath[owner]
		if gp == nil {
			gp = &Package{Path: owner}
			b.byPath[owner] = gp
		}
		gp.Files = append(gp.Files, fileOf(p, syntax, name, modules))
	}
	return nil
}

// graph returns the graph of the added packages, with the unread paths.
func (b *graphBuilder) graph(modPath string, unread []string) Graph {
	g := Graph{Module: modPath, Unread: unread}
	for _, owner := range slices.Sorted(maps.Keys(b.byPath)) {
		gp := b.byPath[owner]
		slices.SortFunc(gp.Files, func(x, y File) int { return cmp.Compare(x.Name, y.Name) })
		g.Packages = append(g.Packages, *gp)
	}
	return g
}

// unread returns the Go files under dir that match the pattern ./..., but
// that are not in read, and each directory that fsys cannot list. Like the
// go command, it skips the directories named vendor or testdata, the files
// and directories whose names begin with "." or "_", and the directories of
// other modules.
func unread(fsys fs.FS, dir string, read map[string]bool) []string {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return []string{dir}
	}
	var paths []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		name := path.Join(dir, e.Name())
		switch {
		case e.IsDir():
			if e.Name() != "vendor" && e.Name() != "testdata" && !isModule(fsys, name) {
				paths = append(paths, unread(fsys, name, read)...)
			}
		case strings.HasSuffix(e.Name(), ".go") && !read[name]:
			paths = append(paths, name)
		}
	}
	return paths
}

// isModule reports whether directory dir of fsys holds a go.mod file.
func isModule(fsys fs.FS, dir string) bool {
	_, err := fs.Stat(fsys, path.Join(dir, goModFile))
	return err == nil
}

func fileOf(p *packages.Package, syntax *ast.File, name string, modules map[string]string) File {
	f := File{Name: name, Test: strings.HasSuffix(name, "_test.go")}
	for _, spec := range syntax.Imports {
		importPath := p.TypesInfo.PkgNameOf(spec).Imported().Path()
		f.Imports = append(f.Imports, Import{
			Path:   importPath,
			Module: modules[importPath],
			Line:   p.Fset.PositionFor(spec.Pos(), false).Line,
		})
	}
	ast.Inspect(syntax, func(n ast.Node) bool {
		if ident, ok := n.(*ast.Ident); ok {
			if symbol := symbolName(p.TypesInfo.Uses[ident], p.Types); symbol != "" {
				f.Symbols = append(f.Symbols, Symbol{Name: symbol, Line: p.Fset.PositionFor(ident.Pos(), false).Line})
			}
		}
		return true
	})
	return f
}

// symbolName returns the name of a builtin function of the universe scope, or
// the "importpath.Name" of a builtin function of the unsafe package or of a
// package-level function or variable of another package. It returns the empty
// string for every other object. A method of a predeclared type, such as
// error.Error, has no package. For a nil package, Scope returns the universe
// scope, which does not hold the method.
func symbolName(obj types.Object, self *types.Package) string {
	switch o := obj.(type) {
	case *types.Builtin:
		if pkg := o.Pkg(); pkg != nil {
			return pkg.Path() + "." + o.Name()
		}
		return o.Name()
	case *types.Func, *types.Var:
		if pkg := o.Pkg(); pkg != self && pkg.Scope().Lookup(o.Name()) == o {
			return pkg.Path() + "." + o.Name()
		}
	}
	return ""
}

// sourcePath accepts only source whose physical path stays within the module.
func sourcePath(root, name string) (string, error) {
	physical, err := filepath.EvalSymlinks(name)
	if err != nil {
		return "", errors.New("cannot resolve module source")
	}
	rel, err := filepath.Rel(root, physical)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("source is outside the module")
	}
	return filepath.ToSlash(rel), nil
}
