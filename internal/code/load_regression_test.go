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

// TestRegressionLoadKeepsFindingsWithExcludedCgo checks that an excluded cgo
// file does not prevent checks of the other files, even in a separate package.
func TestRegressionLoadKeepsFindingsWithExcludedCgo(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("CGO_ENABLED", "0")
	for _, name := range []string{"internal/core/host/c_windows.go", "internal/core/cgo/c_windows.go"} {
		t.Run(name, func(t *testing.T) {
			checkExcludedCgoFindings(t, name)
		})
	}
}

func checkExcludedCgoFindings(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"go.mod":                             "module example.com/shop\n\ngo 1.27.0\n",
		"internal/core/host/host.go":         "package host\n\nimport \"os\"\n\nvar _ = os.Getenv(\"A\")\n",
		"internal/core/host/host_windows.go": "package host\n\nimport \"os\"\n\nvar _ = os.Getenv(\"B\")\n",
		name:                                 "package " + filepath.Base(filepath.Dir(name)) + "\n\nimport \"C\"\n",
	})
	g, err := Load(t.Context(), dir)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if diff := cmp.Diff([]string{name}, g.Unread); diff != "" {
		t.Errorf("Unread mismatch (-want +got):\n%s", diff)
	}
	m := &model.Model{
		Version: 1,
		Module:  "example.com/shop",
		Layers:  []model.Layer{{ID: "core", Directory: "internal/core"}},
		Rules: []model.Rule{{
			ID: "no-env", Description: "No environment.", Fix: "Pass values.",
			Scope: model.Scope{Layers: []string{"core"}}, ForbidSymbols: []string{"os.Getenv"},
		}},
	}
	want := map[string][]string{
		finding.UnreadPath: {name},
		"no-env":           {"internal/core/host/host.go:5", "internal/core/host/host_windows.go:5"},
	}
	findings := Check(m, "model.yaml", g)
	got := make(map[string][]string)
	for _, f := range findings {
		got[f.Rule] = append(got[f.Rule], f.Location)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("findings mismatch (-want +got):\n%s", diff)
	}
	// Exercise an explicit port load as well: file selection can skip
	// the empty package before Load reaches this step.
	b := graphBuilder{root: dir, byPath: make(map[string]*Package), read: make(map[string]bool)}
	if err := b.add(t.Context(), port{goos: "windows", goarch: "amd64"}.env(), dirPatterns([]string{"internal/core/host/host.go", name})); err != nil {
		t.Fatalf("add() error = %v", err)
	}
	portFindings := Check(m, "model.yaml", b.graph(m.Module, unread(os.DirFS(dir), ".", b.read)))
	if diff := cmp.Diff(findings, portFindings); diff != "" {
		t.Errorf("port findings mismatch (-want +got):\n%s", diff)
	}
}

func TestLoadWithExcludedCgoKeepsErrors(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("CGO_ENABLED", "0")
	for _, target := range []string{"host", "windows"} {
		checkExcludedCgoErrors(t, target)
	}
}

func checkExcludedCgoErrors(t *testing.T, target string) {
	t.Helper()
	for _, tc := range []struct {
		name, source, message string
	}{
		{"syntax", "package broken\n\nfunc f() {\n", "expected"},
		{"type", "package broken\n\nvar x int = \"text\"\n", "cannot use"},
		{"import", "package broken\n\nimport _ \"example.com/broken/missing\"\n", "example.com/broken/missing"},
	} {
		t.Run(target+"/"+tc.name, func(t *testing.T) {
			name := "broken/broken.go"
			if target == "windows" {
				name = "broken/broken_windows.go"
			}
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"go.mod":           "module example.com/broken\n\ngo 1.27.0\n",
				"host/host.go":     "package host\n",
				"cgo/c_windows.go": "package cgo\n\nimport \"C\"\n",
				name:               tc.source,
			})
			_, err := Load(t.Context(), dir)
			if err == nil || !strings.Contains(err.Error(), filepath.Base(name)) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("Load() error = %v, want %s error for %s", err, tc.name, name)
			}
			if target == "windows" && !strings.Contains(err.Error(), "for windows/amd64") {
				t.Errorf("Load() error = %v, want windows/amd64 context", err)
			}
		})
	}
}

func TestLoadImportedExcludedCgo(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("CGO_ENABLED", "0")
	for _, target := range []string{"host", "windows"} {
		t.Run(target, func(t *testing.T) {
			name := "consumer/consumer.go"
			if target == "windows" {
				name = "consumer/consumer_windows.go"
			}
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{
				"go.mod":           "module example.com/shop\n\ngo 1.27.0\n",
				"host/host.go":     "package host\n",
				"cgo/c_windows.go": "package cgo\n\nimport \"C\"\n",
				name:               "package consumer\n\nimport _ \"example.com/shop/cgo\"\n",
			})
			// An excluded dependency makes the consumer invalid. Its import
			// error must remain visible, even for a blank import.
			_, err := Load(t.Context(), dir)
			if err == nil || !strings.Contains(err.Error(), "build constraints exclude all Go files") {
				t.Fatalf("Load() error = %v, want an error for the excluded dependency", err)
			}
			if target == "windows" && !strings.Contains(err.Error(), "for windows/amd64") {
				t.Errorf("Load() error = %v, want windows/amd64 context", err)
			}
		})
	}
}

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
	g, err := Load(t.Context(), dir)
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
