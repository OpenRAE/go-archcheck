package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

func componentFS() fstest.MapFS {
	return fstest.MapFS{"architecture/model.yaml": {Data: []byte(componentsModel(coreComponent))}}
}

// checkBase runs a comparison in a directory without a module, so the base checks precede the load.
func checkBase(t *testing.T, dir, name, want string) {
	t.Helper()
	var out, errOut bytes.Buffer
	status := run(t.Context(), []string{"inspect", "-components", "-base", name}, componentFS(), dir, testEnv(""), &out, &errOut)
	if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: "+want+"\n" {
		t.Errorf("base %q = %d, %q, %q; want %q", name, status, out.String(), errOut.String(), want)
	}
}

func TestComponentBaseFile(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "private-marker")
	if err := os.MkdirAll(filepath.Join(dir, "reports"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(parent, "outside.json"), "{}\n")
	writeFile(t, filepath.Join(dir, "reports", "base.json"), "{}\n")
	for link, target := range map[string]string{"link.json": "reports/base.json", "outside.json": "../outside.json", "linked": "reports"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	const unreadable = "cannot read base report"
	for _, name := range []string{
		"../outside.json", "reports/../../outside.json", filepath.Join(parent, "outside.json"), "outside.json", "link.json",
		"linked/base.json", "reports", "absent.json", "./reports/base.json", "private marker.json", `reports\base.json`,
	} {
		checkBase(t, dir, name, unreadable)
	}
	checkBase(t, filepath.Join(parent, "absent"), "base.json", unreadable)
	// The reader accepts a regular file in a subdirectory, and then the validation rejects its content.
	checkBase(t, dir, "reports/base.json", string(code.ErrBaseVersion))
	writeFile(t, filepath.Join(dir, "marker.json"), "private-marker\x1b")
	checkBase(t, dir, "marker.json", string(code.ErrBaseMalformed))
}

func TestComponentBaseLimit(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "limit.json"), strings.Repeat(" ", model.ReportLimit))
	checkBase(t, dir, "limit.json", string(code.ErrBaseMalformed))
	writeFile(t, filepath.Join(dir, "large.json"), strings.Repeat(" ", model.ReportLimit+1))
	checkBase(t, dir, "large.json", "base report exceeds 8 MiB")
}

func TestComponentBaseCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	status := run(ctx, []string{"inspect", "-components", "-base", "absent.json"}, componentFS(), t.TempDir(), testEnv(""), &out, &errOut)
	if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Errorf("canceled = %d, %q, %q", status, out.String(), errOut.String())
	}
}

func TestComponentEdgeUnknown(t *testing.T) {
	status, out, errOut := runCommand(t, []string{"inspect", "-components", "-edge", "core:private-marker"}, componentFS())
	if status != 1 || out != "" || errOut != "starchart inspect: component not in model\n" {
		t.Errorf("unknown component = %d, %q, %q", status, out, errOut)
	}
}

func TestComparisonOutput(t *testing.T) {
	edge := code.ComponentEdge{From: "a", To: "b", Imports: []code.ComponentImport{
		{From: "p", To: "q", Sites: []code.InspectionSite{{File: "a\"\n\x1b.go", Line: 3, Column: 8}}},
	}}
	explained := code.ExplainedEdge{Edge: edge, ReturnPath: []code.ComponentEdge{edge}}
	comparison := code.ComponentComparison{
		Query: "component-comparison", Version: "1",
		Packages: code.PackageChanges{
			Added:      []code.ComponentAssignment{{Package: "p", Component: "a"}},
			Removed:    []code.ComponentAssignment{{Package: "q", Component: "a"}},
			Reassigned: []code.ComponentReassignment{{Package: "r", From: "a", To: "b"}},
		},
		Imports:    code.ImportChanges{Added: edge.Imports, Removed: edge.Imports},
		Edges:      code.EdgeChanges{Added: []code.ExplainedEdge{explained}, Removed: []code.ComponentEdge{edge}},
		Components: []code.ComponentChange{{ID: "a", Base: &code.ComponentCount{Incoming: 1}}},
	}
	explanation := code.ComponentExplanation{Query: "component-edge", Version: "1", Edge: edge, ReturnPath: explained.ReturnPath}
	for name, render := range map[string]func(io.Writer, bool) error{
		"comparison":  func(w io.Writer, format bool) error { return renderComparison(w, comparison, format) },
		"explanation": func(w io.Writer, format bool) error { return renderExplanation(w, explanation, format) },
	} {
		for _, format := range []bool{false, true} {
			checkRenderer(t, name, func(w io.Writer) error { return render(w, format) })
		}
	}
}

// checkRenderer requires escaped names and an error at each byte that the writer refuses.
func checkRenderer(t *testing.T, name string, render func(io.Writer) error) {
	t.Helper()
	var full bytes.Buffer
	if err := render(&full); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(full.String(), `"a\"\n\u001b.go"`) || strings.Contains(full.String(), "\x1b") {
		t.Errorf("escaped %s = %q", name, full.String())
	}
	for budget := range full.Len() {
		if err := render(&budgetInspectionWriter{remaining: budget}); err == nil {
			t.Fatalf("%s swallowed an error at byte %d", name, budget)
		}
	}
}
