package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/finding"
)

const (
	trialPair = "example.com/m/a:example.com/m/b"
	badModel  = "starchart inspect: check the proposed model; run starchart with -model for its findings\n"
)

func TestTrialArguments(t *testing.T) {
	omission := code.Trial{OmitFrom: "example.com/m/a", OmitTo: "example.com/m/b"}
	for _, tc := range []struct {
		args []string
		want inspectOptions
	}{
		{[]string{"-components", "-omit", trialPair}, inspectOptions{components: true, trial: omission}},
		{[]string{"-omit=" + trialPair, "-edge", "a:b", "-json", "-components"}, inspectOptions{components: true, json: true, edgeFrom: "a", edgeTo: "b", trial: omission}},
		{[]string{"-components", "-model", "next/m.yaml", "-edge", "a:b"}, inspectOptions{components: true, model: "next/m.yaml", edgeFrom: "a", edgeTo: "b"}},
	} {
		if got, err := parseInspect(tc.args); err != nil || !equalOptions(got, tc.want) {
			t.Errorf("parse(%q) = %+v, %v", tc.args, got, err)
		}
	}
	for _, args := range [][]string{
		{"-omit", trialPair},
		{"-suggest", "-omit", trialPair},
		{"-components", "-tests", "-omit", trialPair},
		{"-components", "-omit", trialPair, "-model", "m.yaml"},
		{"-components", "-omit", trialPair, "-component", "a"},
		{"-components", "-omit", trialPair, "-base", "base.json"},
		{"-components", "-model", "m.yaml", "-component", "a"},
		{"-components", "-model", "m.yaml", "-base", "base.json"},
		{"-components", "-model", "../m.yaml"},
		{"-components", "-model", "/m.yaml"},
		{"-components", "-omit", ""},
		{"-components", "-omit", "example.com/m/a"},
		{"-components", "-omit", "example.com/m/a:"},
		{"-components", "-omit", ":example.com/m/b"},
		{"-components", "-omit", trialPair + ":c"},
		{"-components", "-omit", "-overlay=x:example.com/m/b"},
		{"-components", "-omit", "example.com/m/a:-overlay=x"},
		{"-components", "-omit", "example.com/m/...:example.com/m/b"},
		{"-components", "-omit", "../m:example.com/m/b"},
		{"-components", "-omit", "bad path:example.com/m/b", "-omit", trialPair},
	} {
		if got, err := parseInspect(args); !errors.Is(err, errInspectArguments) || !equalOptions(got, inspectOptions{}) {
			t.Errorf("parse(%q) = %+v, %v", args, got, err)
		}
		// A nil file system proves that the check precedes file access.
		if status, out, _ := runCommand(t, append([]string{"inspect"}, args...), nil); status != 2 || out != "" {
			t.Errorf("run(%q) = %d, %q", args, status, out)
		}
	}
}

// trialFixture writes a module with its current model and a valid second model.
func trialFixture(t *testing.T) string {
	t.Helper()
	dir := suggestFixture(t)
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	for _, sub := range []string{"architecture", "next"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"architecture/model.yaml", "next/model.yaml"} {
		writeFile(t, filepath.Join(dir, name), componentsModel(coreComponent))
	}
	return dir
}

func runTrial(ctx context.Context, dir string, args ...string) (status int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	status = run(ctx, append([]string{"inspect", "-components"}, args...), os.DirFS(dir), dir, testEnv(""), &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestTrialModelPath(t *testing.T) {
	dir := trialFixture(t)
	outside := filepath.Join(t.TempDir(), "private_marker.yaml")
	writeFile(t, outside, componentsModel(coreComponent))
	for link, target := range map[string]string{"outside.yaml": outside, "inside.yaml": "next/model.yaml", "linked": "next"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"outside.yaml", "inside.yaml", "linked/model.yaml", "private_dir", "private_marker.yaml", "next/model.yaml/x"} {
		if status, out, errOut := runTrial(t.Context(), dir, "-model", name); status != 1 || out != "" || errOut != badModel {
			t.Errorf("model %q = %d, %q, %q", name, status, out, errOut)
		}
	}
	if status, out, errOut := runTrial(t.Context(), dir, "-model", "next/model.yaml"); status != 0 || errOut != "" || !strings.Contains(out, "\nassumption model \"next/model.yaml\"\n") {
		t.Errorf("valid model = %d, %q, %q", status, out, errOut)
	}
}

// Each invalid model holds a marker, which must stay out of the diagnostics.
func TestTrialInvalidModel(t *testing.T) {
	dir := trialFixture(t)
	for _, content := range []string{
		"private_marker: [",
		"private_marker: 1\n",
		strings.Replace(componentsModel(coreComponent), "uses: []", "uses: [private-marker]", 1),
	} {
		writeFile(t, filepath.Join(dir, "next/model.yaml"), content)
		if status, out, errOut := runTrial(t.Context(), dir, "-model", "next/model.yaml"); status != 1 || out != "" || errOut != badModel {
			t.Errorf("model %q = %d, %q, %q", content, status, out, errOut)
		}
	}
}

func TestTrialReadOnly(t *testing.T) {
	dir := trialFixture(t)
	before := readTree(t, dir)
	for want, args := range map[int][]string{
		0: {"-model", "next/model.yaml", "-json"},
		1: {"-omit", "example.com/m/internal/core:example.com/m/absent"},
	} {
		if status, _, errOut := runTrial(t.Context(), dir, args...); status != want {
			t.Errorf("trial %q = %d, %q", args, status, errOut)
		}
	}
	if diff := cmp.Diff(before, readTree(t, dir)); diff != "" {
		t.Errorf("a trial changed the files: %s", diff)
	}
}

func TestTrialCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := trialFixture(t)
	for _, args := range [][]string{{"-model", "next/model.yaml"}, {"-model", "absent.yaml"}, {"-omit", trialPair}} {
		if status, out, errOut := runTrial(ctx, dir, args...); status != 1 || out != "" || errOut != "starchart inspect: inspection canceled\n" {
			t.Errorf("canceled %q = %d, %q, %q", args, status, out, errOut)
		}
	}
}

func TestTrialOutput(t *testing.T) {
	const hostile = "a\"\n\x1b.go"
	omitted := code.ComponentImport{From: "p", To: "q", Sites: []code.InspectionSite{{File: hostile, Line: 3, Column: 8}}}
	edge := code.ComponentEdge{From: "a", To: "b", Imports: []code.ComponentImport{omitted}}
	witness := code.CycleWitness{Found: true, Sites: 1, ForwardPath: []code.ComponentEdge{edge}, ReturnPath: []code.ComponentEdge{edge}}
	entries := []code.PolicyEntry{{Field: "layers.uses", ID: hostile, Value: "b"}}
	findings := []finding.Finding{{Location: hostile, Rule: "layer", Message: hostile, Fix: hostile}}
	r := code.ComponentTrial{
		Query: "component-trial", Version: "1",
		Packages:    code.PackageChanges{Added: []code.ComponentAssignment{{Package: "p", Component: "a"}}},
		Assumption:  code.TrialAssumption{Omitted: &omitted},
		Unevaluated: []string{"tests"},
		Support:     []code.SupportChange{{From: "a", To: "b", Added: edge.Imports, Removed: edge.Imports}},
		Cycle:       &code.TrialCycle{From: "a", To: "b", Before: witness, After: witness},
		Permissions: code.PolicyChanges{Added: entries, Removed: entries}, Restrictions: code.PolicyChanges{Added: entries, Removed: entries},
		Findings: code.FindingChanges{Added: findings, Removed: findings},
	}
	second := r
	second.Assumption = code.TrialAssumption{Model: new("next.yaml")}
	for name, trial := range map[string]code.ComponentTrial{"omission": r, "second model": second} {
		for _, format := range []bool{false, true} {
			checkRenderer(t, name, func(w io.Writer) error { return renderTrial(w, trial, format) })
		}
	}
}
