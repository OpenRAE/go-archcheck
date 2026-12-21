package code

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// TestRegressionLoadReadsFilesOfOtherPorts checks that Load reads the Go files
// that build constraints exclude for the host, on every host.
func TestRegressionLoadReadsFilesOfOtherPorts(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":               "module example.com/ports\n\ngo 1.27.0\n",
		"p/p.go":               "package p\n",
		"p/p_linux.go":         "package p\n\nimport \"os\"\n\nvar _ = os.Getpid\n",
		"p/p_darwin.go":        "package p\n\nimport \"os\"\n\nvar _ = os.Getppid\n",
		"p/p_windows.go":       "package p\n\nimport \"os\"\n\nvar _ = os.Getuid\n",
		"p/p_windows_test.go":  "package p\n\nimport \"testing\"\n\nfunc TestP(t *testing.T) {}\n",
		"p/ignored.go":         "//go:build ignore\n\npackage p\n",
		"win/win_windows.go":   "package win\n",
		"plan9/plan9_plan9.go": "package plan9\n",
	}
	writeFiles(t, dir, files)
	g, err := Load(dir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	got := make(map[string][]string)
	for _, p := range g.Packages {
		for _, f := range p.Files {
			got[p.Path] = append(got[p.Path], f.Name)
		}
	}
	want := map[string][]string{
		"example.com/ports/p":     {"p/p.go", "p/p_darwin.go", "p/p_linux.go", "p/p_windows.go", "p/p_windows_test.go"},
		"example.com/ports/plan9": {"plan9/plan9_plan9.go"},
		"example.com/ports/win":   {"win/win_windows.go"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("package files mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"p/ignored.go"}, g.Unread); diff != "" {
		t.Errorf("Unread mismatch (-want +got):\n%s", diff)
	}
}

// TestRegressionLoadUsesEffectiveBuildTagsForOtherPorts checks that Load
// reads a file of another port that the tags of GOFLAGS or an architecture
// feature tag include, so that a rule applies to it. A file that the tags
// exclude stays unread.
func TestRegressionLoadUsesEffectiveBuildTagsForOtherPorts(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	t.Setenv("GOFLAGS", "-tags=feature")
	t.Setenv("GOAMD64", "v1")
	dir := t.TempDir()
	getenv := "\n\nimport \"os\"\n\nvar _ = os.Getenv(\"A\")\n"
	writeFiles(t, dir, map[string]string{
		"go.mod":                         "module example.com/shop\n\ngo 1.27.0\n",
		"internal/core/cart/cart.go":     "package cart\n",
		"internal/core/cart/feature.go":  "//go:build windows && feature\n\npackage cart" + getenv,
		"internal/core/cart/v1.go":       "//go:build windows && amd64.v1\n\npackage cart" + getenv,
		"internal/core/pay/pay.go":       "package pay\n",
		"internal/core/pay/nofeature.go": "//go:build windows && !feature\n\npackage pay" + getenv,
		"internal/core/pay/v4.go":        "//go:build windows && amd64.v4\n\npackage pay" + getenv,
	})
	g, err := Load(dir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := map[string][]string{
		"no-env":           {"internal/core/cart/feature.go:7", "internal/core/cart/v1.go:7"},
		finding.UnreadPath: {"internal/core/pay/nofeature.go", "internal/core/pay/v4.go"},
	}
	got := make(map[string][]string)
	m := &model.Model{
		Version: 1,
		Module:  "example.com/shop",
		Layers:  []model.Layer{{ID: "core", Directory: "internal/core"}},
		Rules: []model.Rule{{
			ID: "no-env", Description: "No environment.", Fix: "Pass values.",
			Scope: model.Scope{Layers: []string{"core"}}, ForbidSymbols: []string{"os.Getenv"},
		}},
	}
	for _, f := range Check(m, "model.yaml", g) {
		if _, ok := want[f.Rule]; ok {
			got[f.Rule] = append(got[f.Rule], f.Location)
		}
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings mismatch (-want +got):\n%s", diff)
	}
}

// TestRegressionLoadQualifiesUnsafeBuiltins checks that Load names a builtin
// function of the unsafe package by its qualified name, also through an import
// alias, and names a builtin function of the universe scope by its name.
func TestRegressionLoadQualifiesUnsafeBuiltins(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":   "module example.com/builtins\n\ngo 1.27.0\n",
		"p/p.go":   "package p\n\nimport \"unsafe\"\n\nvar _ = unsafe.Sizeof(1)\n",
		"p/q.go":   "package p\n\nimport u \"unsafe\"\n\nvar _ = u.Alignof(1)\n",
		"p/len.go": "package p\n\nvar _ = len(\"a\")\n",
	})
	g, err := Load(dir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	got := make(map[string][]Symbol)
	for _, p := range g.Packages {
		for _, f := range p.Files {
			got[f.Name] = f.Symbols
		}
	}
	want := map[string][]Symbol{
		"p/len.go": {{Name: "len", Line: 3}},
		"p/p.go":   {{Name: "unsafe.Sizeof", Line: 5}},
		"p/q.go":   {{Name: "unsafe.Alignof", Line: 5}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("symbols mismatch (-want +got):\n%s", diff)
	}
}

// TestRegressionLoadUsesPhysicalPositions checks that import and symbol
// findings name physical source lines, also with a line directive.
func TestRegressionLoadUsesPhysicalPositions(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":                     "module example.com/shop\n\ngo 1.27.0\n",
		"internal/core/directive.go": "package core\n//line generated.go:400\nimport \"os\"\nvar _ = os.Getenv(\"A\")\n",
		"internal/core/plain.go":     "package core\n\nimport \"os\"\nvar _ = os.Getenv(\"A\")\n",
	})
	g, err := Load(dir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want := Graph{
		Module: "example.com/shop",
		Packages: []Package{{Path: "example.com/shop/internal/core", Files: []File{
			{Name: "internal/core/directive.go", Imports: []Import{{Path: "os", Line: 3}}, Symbols: []Symbol{{Name: "os.Getenv", Line: 4}}},
			{Name: "internal/core/plain.go", Imports: []Import{{Path: "os", Line: 3}}, Symbols: []Symbol{{Name: "os.Getenv", Line: 4}}},
		}}},
	}
	if diff := cmp.Diff(want, g); diff != "" {
		t.Errorf("graph mismatch (-want +got):\n%s", diff)
	}
	m := &model.Model{
		Version: 1,
		Module:  "example.com/shop",
		Layers:  []model.Layer{{ID: "core", Directory: "internal/core"}},
		Rules: []model.Rule{
			{ID: "no-os", Description: "No OS imports.", Fix: "Pass values.", Scope: model.Scope{Layers: []string{"core"}}, ForbidImports: []string{"os"}},
			{ID: "no-env", Description: "No environment.", Fix: "Pass values.", Scope: model.Scope{Layers: []string{"core"}}, ForbidSymbols: []string{"os.Getenv"}},
		},
	}
	got := make(map[string][]string)
	for _, f := range Check(m, "model.yaml", g) {
		got[f.Rule] = append(got[f.Rule], f.Location)
	}
	wantLocations := map[string][]string{
		"no-os":  {"internal/core/directive.go:3", "internal/core/plain.go:3"},
		"no-env": {"internal/core/directive.go:4", "internal/core/plain.go:4"},
	}
	if diff := cmp.Diff(wantLocations, got); diff != "" {
		t.Errorf("finding locations mismatch (-want +got):\n%s", diff)
	}
}

// writeFiles writes each file, by its slash-separated name relative to dir.
func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
