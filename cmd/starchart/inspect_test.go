package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/code"
)

const wantInspectHelp = "usage: starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector | -path FROM TO | -components [-component ID | -base FILE | [-edge FROM:TO] [-omit PATH:PATH | -model path]] | -suggest [-model path] | -snapshot REVISION [-model path] | -impact -base FILE (-package PATH | -symbol selector | -head FILE -revisions BASE:HEAD -changes FILE) | -report UNIT -revision REV [-bind JSON]...]\nInspect one Go build in the current module.\nWith no query, show packages and direct imports.\n  -tests               Include separate test variants for inventory, -symbol, -path, -suggest or -report.\n  -json                Write JSON. Each report has its own version.\n  -symbol selector     Show a declaration and its uses in this module.\n                       With -impact, propose a change to one exported function, method or type.\n  -type selector       Check the value and pointer against -interface.\n  -interface selector  Select the interface for -type.\n  -path                Show one shortest import path and its source sites.\n  -components          Show incoming and outgoing component dependencies for the production build.\n  -component ID        With -components, show one component and its incoming and outgoing edges.\n  -base FILE           With -components, show the changes since the component report in FILE.\n                       With -impact, read the base snapshot from FILE.\n  -edge FROM:TO        With -components, show one dependency and its shortest return path.\n                       With -omit or -model, show this cycle before and after the trial.\n  -omit PATH:PATH      With -components, try the build without one package import.\n  -suggest             Show candidate layers and component owners.\n  -model path          With -suggest, compare the packages with a local model.\n                       With -snapshot, add the package owners of a local model.\n                       With -components, try this model on the same build.\n  -snapshot REVISION   Write a JSON snapshot with the commit ID of this checkout.\n  -impact              Show the owners, importers, candidate tests and declaration uses of a change.\n  -package PATH        With -impact, propose a change to one package in the base snapshot.\n  -head FILE           With -impact, read the head snapshot from FILE.\n  -revisions BASE:HEAD With -impact, give the commit IDs that the two snapshots must have.\n  -changes FILE        With -impact, read the changed file names from FILE.\n  -report UNIT         Write the import report of this module for starchart system.\n  -revision REV        With -report, give the checkout revision of this module.\n  -bind JSON           With -report, give the revision of one selected module. Repeat for each module.\nUse -components without -tests or another query. It reads architecture/model.yaml.\nUse only one of -component, -base and -edge.\nUse only one of -omit and -model, without -component or -base. A trial changes no file.\nGive the package with the import first in -omit. Use two package paths of this module.\nSet GOOS, GOARCH and CGO_ENABLED for a trial. After an edit, run starchart and the tests.\nFor -components, write FILE with starchart inspect -components -json in the base checkout.\nEach FILE must be a regular file below the current directory. Use forward slashes.\nUse only letters, digits, _, . and - in each part of the name.\nSet GOOS, GOARCH and CGO_ENABLED to the same values for both reports.\nUse -snapshot and -impact without -tests or another query. Snapshots always include tests.\nWrite each snapshot with starchart inspect -snapshot REVISION in its checkout.\nWrite the changed names with git diff --name-only -z --no-renames BASE HEAD.\nUse complete, different commit IDs. An impact report does not permit you to omit tests.\nAn impact report does not compare function bodies or type definitions, and it does not show compatibility.\nUse import/path.Name or, for -symbol only, import/path.Receiver.Method.\nOmit the pointer star. Use -type and -interface together without -tests.\nUse -path alone with two package selectors after all flags.\nUse a package path for production, also with -tests.\nFor a test variant, use -tests and PATH:VARIANT:FORTEST.\nUse internal, external or recompiled for VARIANT.\nUse the package path under test for FORTEST.\nFROM must be in the module.\nTO can also be a direct import of any package in the module, except C.\nThe search stops at packages outside the inventory.\nUse -suggest without selectors. Give the model path relative to the module root.\nUse -report with -revision and without -json or another query. It always writes JSON.\nSet GOOS, GOARCH and CGO_ENABLED for -report.\nREV is a full Git object ID. JSON is a -bind value of starchart system for consumer UNIT.\nWithout a binding, the report gives no provider revision and the system check reports a gap.\nA gap identifies a limit of the evidence.\n"

func TestInspectUsage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-h"}, wantInspectHelp}, {[]string{"-help"}, wantInspectHelp},
		{[]string{"--help"}, wantInspectHelp},
		{[]string{"-private-marker"}, "starchart inspect: invalid arguments\n" + wantInspectHelp},
		{[]string{"operand-private-marker"}, "starchart inspect: invalid arguments\n" + wantInspectHelp},
		{[]string{"-json=private-marker"}, "starchart inspect: invalid arguments\n" + wantInspectHelp},
		{[]string{"--", "private-marker"}, "starchart inspect: invalid arguments\n" + wantInspectHelp},
	} {
		status, out, errOut := runCommand(t, append([]string{"inspect"}, tc.args...), nil)
		if status != 2 || out != "" || errOut != tc.want {
			t.Errorf("run(%q) = %d, %q, %q", tc.args, status, out, errOut)
		}
	}
	for _, args := range [][]string{{"inspect", "-h"}, {"inspect", "-invalid"}} {
		if status := run(t.Context(), args, nil, ".", testEnv(""), io.Discard, failWriter{}); status != 1 {
			t.Errorf("failed help = %d", status)
		}
	}
}

func TestGeneralHelpInspection(t *testing.T) {
	_, _, errOut := runCommand(t, []string{"-h"}, nil)
	if !strings.Contains(errOut, inspectUsage+"\n") {
		t.Fatalf("help = %q", errOut)
	}
}

func TestInspectRootDiagnostic(t *testing.T) {
	var out, errOut bytes.Buffer
	status := run(t.Context(), []string{"inspect"}, nil, "/no/such/private-marker", testEnv(""), &out, &errOut)
	if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: check go.mod in the current directory\n" {
		t.Fatalf("root = %d, %q, %q", status, out.String(), errOut.String())
	}
	if status := run(t.Context(), []string{"inspect"}, nil, "/no/such/private-marker", testEnv(""), io.Discard, failWriter{}); status != 1 {
		t.Fatalf("failed diagnostic = %d", status)
	}
}

func equalOptions(a, b inspectOptions) bool {
	return cmp.Equal(a, b, cmp.Exporter(func(reflect.Type) bool { return true }))
}

func TestParseInspect(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		tests, json bool
		want        error
	}{
		{nil, false, false, nil}, {[]string{"-json", "-tests"}, true, true, nil},
		{[]string{"--tests=true", "--json=false"}, true, false, nil},
		{[]string{"-tests", "-tests=false", "-json", "-json=false", "-json=true", "--"}, false, true, nil},
		{[]string{"-tests=false", "-tests"}, true, false, nil},
		{[]string{"-json", "true"}, false, false, errInspectArguments},
		{[]string{"--", "-json"}, false, false, errInspectArguments},
		{[]string{"-json=maybe"}, false, false, errInspectArguments},
		{[]string{"-h"}, false, false, flag.ErrHelp},
	} {
		opts, err := parseInspect(tc.args)
		if !errors.Is(err, tc.want) || (err == nil && (opts.tests != tc.tests || opts.json != tc.json)) {
			t.Errorf("parse(%q) = %+v, %v", tc.args, opts, err)
		}
	}
}

func emptyInspection() code.Inspection {
	return code.Inspection{Version: "1", Scope: code.InspectionScope{Module: "example.com/m"}, Gaps: []string{"cgo", "goVersion", "goarch", "goos", "tags"}, Packages: []code.InspectionPackage{}}
}

func TestRenderInspection(t *testing.T) {
	r := emptyInspection()
	for _, tc := range []struct {
		json bool
		want string
	}{
		{false, "scope \"example.com/m\" go=null goos=null goarch=null tags=null cgo=null tests=false\ngaps [\"cgo\",\"goVersion\",\"goarch\",\"goos\",\"tags\"]\n"},
		{true, `{"version":"1","scope":{"module":"example.com/m","goVersion":null,"goos":null,"goarch":null,"tags":null,"cgo":null,"tests":false},"gaps":["cgo","goVersion","goarch","goos","tags"],"packages":[]}` + "\n"},
	} {
		for range 2 {
			var out bytes.Buffer
			if err := renderInspection(&out, r, tc.json); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("render(json=%t)=%q, want %q", tc.json, out.String(), tc.want)
			}
		}
	}
	name := "a\"\n<file>.go"
	line, col := 3, 17
	none := "none"
	r.Packages = []code.InspectionPackage{{Path: "example.com/m", Name: "m", Variant: "production", Files: []code.InspectionFile{{Path: &name, Imports: []code.InspectionImport{{Path: "fmt", Kind: "standard", Replacement: &none, Line: &line, Column: &col}}}, {Imports: []code.InspectionImport{}}}}}
	var out bytes.Buffer
	if err := renderInspection(&out, r, false); err != nil {
		t.Fatal(err)
	}
	want := "package \"example.com/m\" \"m\" \"production\" null\n  file \"a\\\"\\n\\u003cfile\\u003e.go\"\n    import \"fmt\" \"standard\" null \"none\" 3:17\n  file null\n"
	if !strings.HasSuffix(out.String(), want) {
		t.Fatalf("escaped text = %q", out.String())
	}
	if strings.Count(out.String(), "\n") != 6 {
		t.Fatalf("record boundaries = %q", out.String())
	}
}

type shortInspectWriter struct{}

func (shortInspectWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestInspectionOutputErrors(t *testing.T) {
	for _, format := range []bool{false, true} {
		for _, writer := range []io.Writer{failWriter{}, shortInspectWriter{}} {
			for _, large := range []bool{false, true} {
				checkInspectionOutputError(t, format, writer, large)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if status := writeInspection(ctx, func(w io.Writer) error { return renderInspection(w, emptyInspection(), true) }, &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Fatalf("cancel = %d, %q, %q", status, out.String(), errOut.String())
	}
}

func TestInspectionDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{code.ErrInspectionRoot, "check go.mod in the current directory"},
		{code.ErrInspectionLoad, "check the Go build and its dependencies"},
		{code.ErrInspectionIncomplete, "incomplete package inventory"},
		{context.Canceled, "inspection canceled"}, {context.DeadlineExceeded, "inspection canceled"},
		{errors.New("private marker"), "check the Go build and its dependencies"},
	} {
		if got := inspectionDiagnostic(tc.err); got != tc.want {
			t.Errorf("diagnostic=%q, want %q", got, tc.want)
		}
	}
}

func TestInspectCommand(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\n")
	writeFile(t, filepath.Join(dir, "p.go"), "package m\n")
	for _, args := range [][]string{{"inspect"}, {"inspect", "-tests", "-json"}, {"inspect", "-json", "-tests=false", "--"}} {
		var out, errOut bytes.Buffer
		status := run(t.Context(), args, nil, dir, testEnv(""), &out, &errOut)
		if status != 0 || out.Len() == 0 || errOut.Len() != 0 {
			t.Fatalf("run(%v)=%d %q %q", args, status, out.String(), errOut.String())
		}
	}
	writeFile(t, filepath.Join(dir, "p.go"), "package m\nvar _ = private_marker\n")
	var out, errOut bytes.Buffer
	status := run(t.Context(), []string{"inspect", "-json"}, nil, dir, testEnv(""), &out, &errOut)
	if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: check the Go build and its dependencies\n" {
		t.Fatalf("load error=%d %q %q", status, out.String(), errOut.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out.Reset()
	errOut.Reset()
	if status := run(ctx, []string{"inspect"}, nil, dir, testEnv(""), &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Fatalf("canceled command=%d %q %q", status, out.String(), errOut.String())
	}
}

func FuzzParseInspect(f *testing.F) {
	for _, seed := range []string{"", "-json", "-tests -json", "--tests=false --json=true --", "-h", "-unknown", "-json=private-marker", "-- operand", "-json true", "-symbol=a/b.T.M -tests", "-type=a/b.T -interface=a/b.I -tests=false", "-symbol=", "-symbol=a/b.F -type=a/b.T", "\xff", "-path example.com/m example.com/m/z", "-tests -path example.com/m:internal:example.com/m example.com/m", "-path ../m example.com/m", "-path example.com/... -overlay=x", "-tests -path m:external: m", "-path=false --", "-path m::n m", "-path m m:production:n", "-components", "-components -component=a -json", "-component a", "-components -component=", "-components -tests=false -path=false", "-components=false -component a", "-components -base b.json", "-components -edge a:b -json", "-components -edge a: -base b", "-edge a:b", "-components -omit m/a:m/b -edge a:b", "-components -omit m/a", "-omit m/a:m/b", "-components -model m.yaml -json", "-components -omit m/a:m/b -model m.yaml", "-components -base =", "-suggest -model architecture/model.yaml -tests -json", "-suggest -model ../m.yaml", "-suggest -model=-json", "-model m.yaml", "-suggest -path m m", "-suggest=false -model m.yaml", "-suggest -components", "-snapshot " + baseID + " -model m.yaml", "-snapshot abc", "-impact -base b.json -package m/a", "-impact -base b.json -head h.json -revisions " + baseID + ":" + headID + " -changes c", "-impact -package ...", "-impact -base b.json -symbol m/a.T.M", "-impact -base b.json -symbol m/a.F -package m/a", "-impact -base b.json -head h.json", "-report shop -revision " + shopRevision + " -bind " + stockBinding, "-report shop -bind {} -revision " + shopRevision, "-report shop -json", "-bind {}", "-revision ="} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		args := strings.Fields(input)
		a, errA := parseInspect(args)
		b, errB := parseInspect(args)
		if !equalOptions(a, b) || !errors.Is(errA, errB) {
			t.Fatalf("nondeterministic parser")
		}
		if errA != nil && !errors.Is(errA, flag.ErrHelp) && !errors.Is(errA, errInspectArguments) && !errors.Is(errA, errInspectBinding) {
			t.Fatalf("unexpected category: %v", errA)
		}
	})
}

func checkInspectionOutputError(t *testing.T, format bool, writer io.Writer, large bool) {
	t.Helper()
	r := emptyInspection()
	if large {
		r.Scope.Module = strings.Repeat("m", 16000)
	}
	var errOut bytes.Buffer
	status := writeInspection(t.Context(), func(w io.Writer) error { return renderInspection(w, r, format) }, writer, &errOut)
	if status != 1 || errOut.String() != "starchart inspect: cannot write report\n" {
		t.Fatalf("write = %d, %q", status, errOut.String())
	}
}

type budgetInspectionWriter struct{ remaining int }

func (w *budgetInspectionWriter) Write(p []byte) (int, error) {
	if len(p) <= w.remaining {
		w.remaining -= len(p)
		return len(p), nil
	}
	n := w.remaining
	w.remaining = 0
	return n, io.ErrClosedPipe
}

func TestInspectionRendererFailurePropagation(t *testing.T) {
	r := emptyInspection()
	r.Packages = []code.InspectionPackage{{Path: "example.com/m", Name: "m", Variant: "production", Files: []code.InspectionFile{{Path: new("p.go"), Imports: []code.InspectionImport{{Path: "fmt", Kind: "standard", Replacement: new("none"), Line: new(2), Column: new(8)}}}}}}
	for _, format := range []bool{false, true} {
		var full bytes.Buffer
		if err := renderInspection(&full, r, format); err != nil {
			t.Fatal(err)
		}
		for budget := range full.Len() {
			if err := renderInspection(&budgetInspectionWriter{remaining: budget}, r, format); err == nil {
				t.Fatalf("swallowed error at byte %d (json=%t)", budget, format)
			}
		}
	}
	if err := inspectionLine(io.Discard, "%s\n", make(chan int)); err == nil {
		t.Fatal("swallowed encoding error")
	}
	if status := run(t.Context(), []string{"inspect", "-h"}, nil, ".", testEnv(""), io.Discard, shortInspectWriter{}); status != 1 {
		t.Fatalf("short help = %d", status)
	}
}
