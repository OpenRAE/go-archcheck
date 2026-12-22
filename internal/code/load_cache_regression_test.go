package code

import (
	"go/parser"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"
)

func TestRegressionLoadExcludesCachedTestMain(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, ".cache")
	command := filepath.Join(root, "cmd")
	for _, dir := range []string{cache, command} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	production := fakeInspectionPackage(t, root, "package m\n")
	generated := fakeInspectionPackage(t, cache, "package main\n")
	generated.Name, generated.PkgPath, generated.Dir = "main", "example.com/m.test", root
	generated.GoFiles[0] = filepath.Join(cache, "generated-d")
	if err := os.WriteFile(generated.GoFiles[0], []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	generated.Syntax[0], err = parser.ParseFile(generated.Fset, generated.GoFiles[0], "package main\n", parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	genuine := fakeInspectionPackage(t, command, "package main\n")
	genuine.Name, genuine.PkgPath = "main", "example.com/m/cmd/real.test"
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
