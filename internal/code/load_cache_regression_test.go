package code

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestRegressionLoadExcludesCachedTestMain(t *testing.T) {
	root := t.TempDir()
	production := cachedTestPackage(t, filepath.Join(root, "p.go"), "example.com/m", "m")
	generated := cachedTestPackage(t, filepath.Join(root, ".cache", "generated-d"), "example.com/m.test", "main")
	generated.Dir = root
	genuine := cachedTestPackage(t, filepath.Join(root, "cmd", "p.go"), "example.com/m/cmd/real.test", "main")
	b := graphBuilder{root: root, byPath: make(map[string]*Package), read: make(map[string]bool)}
	if err := b.addRoots([]*packages.Package{production, generated, genuine}, nil); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, p := range b.graph("example.com/m", nil).Packages {
		paths = append(paths, p.Path)
	}
	if !slices.Equal(paths, []string{"example.com/m", "example.com/m/cmd/real.test"}) {
		t.Fatalf("cached test main became module source: %v", paths)
	}
}

func cachedTestPackage(t *testing.T, filename, pkgPath, name string) *packages.Package {
	t.Helper()
	dir := filepath.Dir(filename)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	source := "package " + name + "\n"
	if err := os.WriteFile(filename, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	syntax, err := parser.ParseFile(fset, filename, source, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	return &packages.Package{
		Name:      name,
		PkgPath:   pkgPath,
		Dir:       dir,
		GoFiles:   []string{filename},
		Fset:      fset,
		Syntax:    []*ast.File{syntax},
		TypesInfo: &types.Info{},
	}
}
