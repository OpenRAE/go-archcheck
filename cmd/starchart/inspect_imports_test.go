package main

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/model"
)

const (
	shopRevision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	stockBinding = `{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}`
)

func reportArgs(extra ...string) []string {
	return append([]string{"inspect", "-report", "shop", "-revision", shopRevision}, extra...)
}

func reportModule(t *testing.T) string {
	t.Helper()
	for name, value := range map[string]string{
		"GOWORK": "off", "GOPROXY": "off", "GOENV": "off", "GOFLAGS": "", "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": "amd64",
	} {
		t.Setenv(name, value)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.org/shop\n\ngo 1.27.0\n")
	writeFile(t, filepath.Join(dir, "p.go"), "package shop\n\nimport _ \"fmt\"\n")
	return dir
}

func TestInspectReportCommand(t *testing.T) {
	dir := reportModule(t)
	for _, args := range [][]string{
		reportArgs(),
		reportArgs("-tests", "-bind", stockBinding),
		{"inspect", "-bind", stockBinding, "-revision", strings.Repeat("c", 40), "-revision=" + shopRevision, "-report", "other", "--report=shop", "--"},
	} {
		var out, errOut bytes.Buffer
		if status := run(t.Context(), args, nil, dir, testEnv(""), &out, &errOut); status != 0 || errOut.Len() != 0 {
			t.Fatalf("run(%q) = %d, %q", args, status, errOut.String())
		}
		report, err := model.ParseImportReport(out.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if report.Unit != "shop" || report.Revision != shopRevision || report.Producer != (model.Producer{Name: "starchart", Version: "devel"}) || len(report.Imports) != 1 {
			t.Errorf("run(%q) = %+v", args, report)
		}
	}
}

func TestInspectReportUsage(t *testing.T) {
	dir := reportModule(t)
	change := func(old, value string) string { return strings.Replace(stockBinding, old, value, 1) }
	for name, tc := range map[string]struct {
		message string
		args    []string
	}{
		"no revision":        {"invalid arguments", []string{"inspect", "-report", "shop"}},
		"no unit":            {"invalid arguments", []string{"inspect", "-revision", shopRevision}},
		"empty unit":         {"invalid arguments", []string{"inspect", "-report=", "-revision", shopRevision}},
		"bad unit":           {"invalid arguments", []string{"inspect", "-report", "Private-marker", "-revision", shopRevision}},
		"empty revision":     {"invalid arguments", []string{"inspect", "-report", "shop", "-revision="}},
		"short revision":     {"invalid arguments", []string{"inspect", "-report", "shop", "-revision", "aaaaaaa"}},
		"null revision":      {"invalid arguments", []string{"inspect", "-report", "shop", "-revision", strings.Repeat("0", 40)}},
		"binding alone":      {"invalid arguments", []string{"inspect", "-bind", stockBinding}},
		"json":               {"invalid arguments", reportArgs("-json")},
		"second query":       {"invalid arguments", reportArgs("-symbol", "a/b.C")},
		"components":         {"invalid arguments", reportArgs("-components")},
		"snapshot":           {"invalid arguments", reportArgs("-snapshot", shopRevision)},
		"impact":             {"invalid arguments", reportArgs("-impact", "-base", "b.json", "-package", "m/a")},
		"operand":            {"invalid arguments", reportArgs("private-marker")},
		"malformed binding":  {"invalid binding", reportArgs("-bind", "private-marker")},
		"empty binding":      {"invalid binding", reportArgs("-bind=")},
		"different consumer": {"invalid binding", reportArgs("-bind", change(`"shop"`, `"private-marker"`))},
		"repeated key":       {"invalid binding", reportArgs("-bind", change(`"consumer":"shop"`, `"consumer":"shop","consumer":"shop"`))},
		"repeated module":    {"invalid binding", reportArgs("-bind", stockBinding, "-bind", change(`"stock"`, `"private-marker"`))},
		"large binding":      {"invalid binding", reportArgs("-bind", stockBinding+strings.Repeat(" ", model.BindingLimit))},
		"other language":     {"invalid binding", reportArgs("-bind", `{"consumer":"shop","provider":"stock","resolution":{"kind":"python","package":"stock","detail":"exact","revision":"`+shopRevision+`"}}`)},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			status := run(t.Context(), tc.args, nil, dir, testEnv(""), &out, &errOut)
			if want := "starchart inspect: " + tc.message + "\n" + wantInspectHelp; status != 2 || out.Len() != 0 || errOut.String() != want {
				t.Errorf("status = %d, stdout = %q, stderr = %q", status, out.String(), errOut.String())
			}
		})
	}
}

func TestInspectReportOutputErrors(t *testing.T) {
	dir := reportModule(t)
	for _, writer := range []io.Writer{failWriter{}, shortInspectWriter{}} {
		var errOut bytes.Buffer
		if status := run(t.Context(), reportArgs(), nil, dir, testEnv(""), writer, &errOut); status != 1 || errOut.String() != "starchart inspect: cannot write report\n" {
			t.Errorf("write = %d, %q", status, errOut.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if status := run(ctx, reportArgs(), nil, dir, testEnv(""), &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Errorf("cancel = %d, %q, %q", status, out.String(), errOut.String())
	}
}

func TestInspectReportDiagnostics(t *testing.T) {
	dir := reportModule(t)
	check := func(message string) {
		t.Helper()
		var out, errOut bytes.Buffer
		if status := run(t.Context(), reportArgs(), nil, dir, testEnv(""), &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: "+message+"\n" {
			t.Errorf("report = %d, %q, %q", status, out.String(), errOut.String())
		}
	}
	writeFile(t, filepath.Join(dir, "private marker.go"), "package shop\n\nimport _ \"fmt\"\n")
	check("a name or size does not fit import report version 1")
	t.Setenv("GOOS", "")
	check("set GOOS, GOARCH and CGO_ENABLED, clear GOEXPERIMENT, GOFIPS140 and settings such as GOAMD64, and omit -race, -msan, -asan and -compiler from GOFLAGS")
}

func TestProducerVersion(t *testing.T) {
	for version, want := range map[string]string{"": "devel", "(devel)": "devel", "v1.2.0": "v1.2.0"} {
		if got := producerVersion(&debug.BuildInfo{Main: debug.Module{Version: version}}, true); got != want {
			t.Errorf("version(%q) = %q, want %q", version, got, want)
		}
	}
	if got := producerVersion(nil, false); got != "devel" {
		t.Errorf("version without build information = %q", got)
	}
}
