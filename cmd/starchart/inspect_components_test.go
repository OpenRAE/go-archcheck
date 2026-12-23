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
)

func TestComponentArguments(t *testing.T) {
	for _, args := range [][]string{
		{"-component", "private-marker"},
		{"-components=false", "-component=private-marker"},
		{"-components", "-component="},
		{"-components", "-component=", "-component=private-marker"},
		{"-components", "-tests"},
		{"-components", "-path"},
		{"-components", "-path", "private-marker", "private-marker"},
		{"-components", "-symbol=example.com/private-marker.F"},
		{"-components", "-type=example.com/private-marker.T", "-interface=example.com/m.I"},
		{"-components", "private-marker"},
		{"-components", "-model=private-marker"},
		{"-components=private-marker"},
		{"-base", "private-marker"},
		{"-edge", "private-marker:b"},
		{"-components", "-base="},
		{"-components", "-edge="},
		{"-components", "-edge=private-marker"},
		{"-components", "-edge=private-marker:"},
		{"-components", "-edge=:private-marker"},
		{"-components", "-base=private-marker", "-component=a"},
		{"-components", "-base=private-marker", "-edge=a:b"},
		{"-components", "-component=private-marker", "-edge=a:b"},
		{"-components", "-tests", "-base=private-marker"},
	} {
		// The nil file system proves that each error precedes the model read.
		status, out, errOut := runCommand(t, append([]string{"inspect"}, args...), nil)
		if status != 2 || out != "" || errOut != "starchart inspect: invalid arguments\n"+wantInspectHelp {
			t.Errorf("run(%q) = %d, %q, %q", args, status, out, errOut)
		}
	}
	opts, err := parseInspect([]string{"-components", "-tests", "-tests=false", "-path=false", "-component=a", "--component", "b", "-json", "--"})
	if err != nil || !opts.components || opts.component != "b" || !opts.json || opts.tests || opts.path {
		t.Errorf("valid arguments = %+v, %v", opts, err)
	}
	opts, err = parseInspect([]string{"--base=old.json", "-json", "-base", "base.json", "-components"})
	if err != nil || opts.base != "base.json" || !opts.json {
		t.Errorf("valid base = %+v, %v", opts, err)
	}
	opts, err = parseInspect([]string{"-edge", "a:b", "-components"})
	if err != nil || opts.edgeFrom != "a" || opts.edgeTo != "b" {
		t.Errorf("valid edge = %+v, %v", opts, err)
	}
}

func componentsModel(components string) string {
	return strings.Replace(fixtureModel, "components: []", components, 1)
}

const coreComponent = "components:\n  - {id: core, containers: [app], description: The core., packages: [example.com/m/internal/core]}"

// countingWriter shows whether output continues after a failed write.
type countingWriter struct {
	w     io.Writer
	calls int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	c.calls++
	return c.w.Write(p)
}

func checkFailedFindings(t *testing.T, name string, fsys fstest.MapFS) {
	t.Helper()
	for _, w := range []io.Writer{failWriter{}, shortInspectWriter{}} {
		counted := &countingWriter{w: w}
		if status := run(t.Context(), []string{"inspect", "-components"}, fsys, ".", testEnv(""), io.Discard, counted); status != 1 || counted.calls != 1 {
			t.Errorf("%s with a failed diagnostic = %d after %d writes", name, status, counted.calls)
		}
	}
}

func TestComponentModel(t *testing.T) {
	for name, tc := range map[string]struct{ model, want string }{
		"syntax":        {"private-marker: [", "starchart inspect: cannot parse architecture/model.yaml\n"},
		"no components": {fixtureModel, "starchart inspect: model has no components\n"},
	} {
		fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(tc.model)}}
		status, out, errOut := runCommand(t, []string{"inspect", "-components"}, fsys)
		if status != 1 || out != "" || errOut != tc.want {
			t.Errorf("%s = %d, %q, %q, want %q", name, status, out, errOut, tc.want)
		}
	}
	for name, data := range map[string]string{
		"schema":   "version: 1\n",
		"semantic": componentsModel("components:\n  - {id: core, containers: [\"a\\u001bb\"], description: The core., packages: [example.com/m/internal/core]}"),
	} {
		fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(data)}}
		status, out, errOut := runCommand(t, []string{"inspect", "-components"}, fsys)
		if status != 1 || out != "" || !strings.HasPrefix(errOut, "architecture/model.yaml: ") || !strings.Contains(errOut, "\nstarchart: ") || strings.Contains(errOut, "\x1b") {
			t.Errorf("%s = %d, %q, %q", name, status, out, errOut)
		}
		checkFailedFindings(t, name, fsys)
	}
	if status, out, errOut := runCommand(t, []string{"inspect", "-components"}, fstest.MapFS{}); status != 1 || out != "" || errOut != "starchart inspect: cannot read architecture/model.yaml\n" {
		t.Errorf("missing model = %d, %q, %q", status, out, errOut)
	}
}

func TestComponentBuild(t *testing.T) {
	for _, name := range []string{"GOWORK", "GOPROXY"} {
		t.Setenv(name, "off")
	}
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	t.Setenv("CGO_ENABLED", "0")
	dir := t.TempDir()
	for _, name := range []string{"architecture", "internal/core"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\n")
	writeFile(t, filepath.Join(dir, "architecture/model.yaml"), componentsModel(coreComponent))
	writeFile(t, filepath.Join(dir, "internal/core/core.go"), "package core\n")
	args := []string{"inspect", "-components"}
	var out, errOut bytes.Buffer
	if status := run(t.Context(), args, os.DirFS(dir), dir, testEnv(""), &out, &errOut); status != 0 || errOut.Len() != 0 || !strings.HasSuffix(out.String(), "component \"core\" incoming=0 outgoing=0 incomingFrom=[] outgoingTo=[]\n") {
		t.Fatalf("report = %d, %q, %q", status, out.String(), errOut.String())
	}
	for _, w := range []io.Writer{failWriter{}, shortInspectWriter{}} {
		errOut.Reset()
		if status := run(t.Context(), args, os.DirFS(dir), dir, testEnv(""), w, &errOut); status != 1 || errOut.String() != "starchart inspect: cannot write report\n" {
			t.Errorf("failed write = %d, %q", status, errOut.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out.Reset()
	errOut.Reset()
	if status := run(ctx, args, os.DirFS(dir), dir, testEnv(""), &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Errorf("canceled = %d, %q, %q", status, out.String(), errOut.String())
	}
	t.Setenv("GOFLAGS", "-overlay=private-marker")
	errOut.Reset()
	if status := run(t.Context(), args, os.DirFS(dir), dir, testEnv(""), &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: check the Go build and its dependencies\n" {
		t.Errorf("overlay = %d, %q, %q", status, out.String(), errOut.String())
	}
}

func TestComponentOutput(t *testing.T) {
	r := code.ComponentInspection{
		Query: "components", Version: "2", Gaps: []string{}, TestSupport: []string{},
		Assignments: []code.ComponentAssignment{{Package: "p", Component: "a"}},
		Components:  []code.ComponentCoupling{{ID: "a", Outgoing: 1, IncomingFrom: []string{}, OutgoingTo: []string{"b"}}},
		Edges: []code.ComponentEdge{{From: "a", To: "b", Imports: []code.ComponentImport{
			{From: "p", To: "q", Sites: []code.InspectionSite{{File: "a\"\n\x1b.go", Line: 3, Column: 8}}},
		}}},
	}
	for _, format := range []bool{false, true} {
		var full bytes.Buffer
		if err := renderComponents(&full, r, format); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(full.String(), `"a\"\n\u001b.go"`) {
			t.Errorf("escaped output = %q", full.String())
		}
		for budget := range full.Len() {
			if err := renderComponents(&budgetInspectionWriter{remaining: budget}, r, format); err == nil {
				t.Fatalf("swallowed error at byte %d (json=%t)", budget, format)
			}
		}
	}
}
