package code

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"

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
	g, err := Load(t.Context(), dir)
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
	g, err := Load(t.Context(), dir)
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
	g, err := Load(t.Context(), dir)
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

func TestRegressionModulePathRejectsDuplicateDeclarations(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module example.com/m\nmodule example.com/other\n"})
	if _, err := modulePath(dir); err == nil {
		t.Fatal("accepted conflicting module declarations")
	}
}

func TestRegressionPackageModuleError(t *testing.T) {
	p := &packages.Package{Module: &packages.Module{Error: &packages.ModuleError{Err: "module failed"}}}
	if err := packageErrors([]*packages.Package{p}); err == nil || !strings.Contains(err.Error(), "module failed") {
		t.Fatalf("module error=%v", err)
	}
}

func TestRegressionLoadRejectsOutsideSource(t *testing.T) {
	dir := outsideSourceFixture(t)
	g, err := Load(t.Context(), dir)
	if err == nil || !cmp.Equal(g, Graph{}) {
		t.Fatalf("graph=%+v error=%v", g, err)
	}
	if strings.Contains(err.Error(), "example.com/m/z") {
		t.Fatalf("source data disclosed: %v", err)
	}
}

func TestRegressionLoadOverlay(t *testing.T) {
	overlayRegression(t, func(t *testing.T, dir string) {
		t.Helper()
		g, err := Load(t.Context(), dir)
		if err == nil || !strings.Contains(err.Error(), "source overlays") || !cmp.Equal(g, Graph{}) {
			t.Fatalf("graph=%+v error=%v", g, err)
		}
	})
}
