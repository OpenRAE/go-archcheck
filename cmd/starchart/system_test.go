package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

const systemBinding = `{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}`

func systemArgs() []string {
	return []string{"system", "-model", "system.yaml", "-report", "shop=consumer.json", "-report", "stock=provider.json", "-expect", "shop=" + strings.Repeat("a", 40), "-expect", "stock=" + strings.Repeat("b", 40), "-bind", systemBinding}
}
func systemDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"system.yaml", "consumer.json", "provider.json"} {
		data, err := os.ReadFile("testdata/system/" + name) // #nosec G304 -- The fixed fixture list is local test data.
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, dir+"/"+name, string(data))
	}
	return dir
}
func invokeSystem(t *testing.T, args []string, dir string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	status := run(t.Context(), args, os.DirFS(dir), dir, testEnv("http://unused.invalid"), &out, &errOut)
	return status, out.String(), errOut.String()
}
func TestSystemCommand(t *testing.T) {
	dir := systemDir(t)
	args := systemArgs()
	status, out, stderr := invokeSystem(t, args, dir)
	if status != 0 || stderr != "" {
		t.Fatalf("valid command: %d %s %s", status, out, stderr)
	}
	for _, section := range []string{"Observed imports", "Declared services", "Findings", "Coverage gaps"} {
		if !strings.Contains(out, section) {
			t.Fatal(out)
		}
	}
	args = append(args, "-format", "json")
	status, out, stderr = invokeSystem(t, args, dir)
	var result code.SystemResult
	if status != 0 || stderr != "" || json.Unmarshal([]byte(out), &result) != nil || len(result.Imports) != 1 || len(result.Services) != 1 {
		t.Fatalf("JSON command: %d %s %s", status, out, stderr)
	}
	data, err := os.ReadFile(dir + "/consumer.json") // #nosec G304 -- dir is supplied by t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir+"/consumer.json", strings.ReplaceAll(string(data), "/api", "/private"))
	status, out, stderr = invokeSystem(t, args, dir)
	if status != 1 || stderr != "" || !strings.Contains(out, "private-import") {
		t.Fatalf("denial: %d %s %s", status, out, stderr)
	}
}
func TestSystemUsageAndDataErrors(t *testing.T) {
	dir := systemDir(t)
	for _, args := range [][]string{{"system", "-h"}, {"system", "-help"}, {"system"}, {"system", "-unknown"}, {"system", "-model", "x", "-model", "y"}, {"system", "-model", "x", "-format", "xml"}, {"system", "-model", "x", "extra"}, {"system", "-model"}} {
		status, out, errOut := invokeSystem(t, args, dir)
		if status != 2 || out != "" || !strings.Contains(errOut, "starchart system") {
			t.Fatalf("usage %v: %d %s %s", args, status, out, errOut)
		}
	}
	for _, suffix := range [][]string{{}, {"-report", "shop=consumer.json", "-report", "shop=consumer.json"}, {"-report", "absent=consumer.json"}, {"-expect", "shop=bad"}, {"-bind", "{}"}, {"-report", "shop=../secret"}, {"-report", "shop=provider.json"}} {
		args := append([]string{"system", "-model", "system.yaml", "-format", "json"}, suffix...)
		status, out, _ := invokeSystem(t, args, dir)
		var result code.SystemResult
		if status != 1 || json.Unmarshal([]byte(out), &result) != nil || len(result.Gaps) == 0 {
			t.Fatalf("data error %v: %d %s", args, status, out)
		}
	}
}
func TestSystemCanceledAndFailedOutput(t *testing.T) {
	dir := systemDir(t)
	for _, writer := range []io.Writer{failWriter{}, shortSuccessWriter{}} {
		var stderr bytes.Buffer
		if status := run(t.Context(), systemArgs(), os.DirFS(dir), dir, testEnv("http://unused.invalid"), writer, &stderr); status != 1 {
			t.Fatalf("failed writer returned %d", status)
		}
		if stderr.String() != "starchart: cannot write a complete system result\n" {
			t.Fatalf("output diagnostic: %q", stderr.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if status := run(ctx, systemArgs(), os.DirFS(dir), dir, testEnv("http://unused.invalid"), &out, &errOut); status != 1 {
		t.Fatalf("canceled command returned %d", status)
	}
}

func TestSystemJSONPreservesScope(t *testing.T) {
	status, out, _ := invokeSystem(t, append(systemArgs(), "-format", "json"), systemDir(t))
	if status != 0 || !strings.Contains(out, `"tags":[]`) || !strings.Contains(out, `"cgo":false`) {
		t.Fatalf("scope fields lost: %s", out)
	}
}

func TestSystemDuplicateEvidenceBlocksDecisions(t *testing.T) {
	args := append(systemArgs(), "-format", "json", "-report", "shop=consumer.json")
	status, out, _ := invokeSystem(t, args, systemDir(t))
	var result code.SystemResult
	if json.Unmarshal([]byte(out), &result) != nil || status != 1 || len(result.Imports) != 0 {
		t.Fatalf("duplicate evidence allowed a decision: %s", out)
	}
}

func TestSystemExactInteractions(t *testing.T) {
	dir := systemDir(t)
	for _, tc := range []struct {
		name            string
		args            []string
		rule, unit, fix string
	}{
		{"binding limit", []string{"system", "-model", "system.yaml", "-bind", strings.Repeat(" ", model.BindingLimit+1)}, "resource-limit", "", "Reduce the input size or split the comparison."},
		{"duplicate expectation", append(systemArgs(), "-expect", "shop="+strings.Repeat("a", 40)), "duplicate-input", "shop", "Supply valid, complete inputs."},
		{"duplicate file", []string{"system", "-model", "system.yaml", "-report", "shop=consumer.json", "-report", "stock=consumer.json", "-expect", "shop=" + strings.Repeat("a", 40), "-expect", "stock=" + strings.Repeat("b", 40)}, "duplicate-input", "stock", "Supply valid, complete inputs."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, out, stderr := invokeSystem(t, append(tc.args, "-format", "json"), dir)
			var result code.SystemResult
			if status != 1 || stderr != "" || json.Unmarshal([]byte(out), &result) != nil || len(result.Imports) != 0 {
				t.Fatalf("invalid interaction: %d %s %s", status, out, stderr)
			}
			assertExactGap(t, result, tc.rule, tc.unit, tc.fix)
		})
	}
	status, out, stderr := invokeSystem(t, append(systemArgs(), "-format", "text", "-format", "json"), dir)
	if status != 2 || out != "" || stderr != systemHelp {
		t.Fatalf("repeated format: %d %q %q", status, out, stderr)
	}
}

func TestSystemExactOrderedOutput(t *testing.T) {
	dir := systemDir(t)
	data, err := os.ReadFile(dir + "/consumer.json") // #nosec G304 -- dir is supplied by t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	var report model.ImportReport
	if err = json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	im := report.Imports[0]
	second := im
	im.Site = model.Site{Path: "z.go", Line: 8, Column: 2}
	second.Site = model.Site{Path: "a.go", Line: 1, Column: 1}
	report.Imports = []model.ImportEvidence{im, second}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir+"/consumer.json", string(raw))
	prefix := "shop@" + strings.Repeat("a", 40) + " -> stock@" + strings.Repeat("b", 40) + " "
	want := "Observed imports\n" + prefix + "a.go:1:1 example.org/stock/api allow\n" + prefix + "z.go:8:2 example.org/stock/api allow\nDeclared services\nshop -> stock/http contracts/stock/v1\nFindings\nnone\nCoverage gaps\nnone\n"
	status, out, stderr := invokeSystem(t, systemArgs(), dir)
	if status != 0 || stderr != "" || out != want {
		t.Fatalf("text: %d %q %q", status, out, stderr)
	}
	status, out, stderr = invokeSystem(t, append(systemArgs(), "-format", "json"), dir)
	var result code.SystemResult
	if status != 0 || stderr != "" || json.Unmarshal([]byte(out), &result) != nil || len(result.Imports) != 2 || result.Imports[0].Site.Path != "a.go" || result.Imports[1].Site.Path != "z.go" || result.Reports[0].Unit != "shop" || result.Reports[1].Unit != "stock" {
		t.Fatalf("JSON order: %d %s %s", status, out, stderr)
	}
	expected, err := os.ReadFile("testdata/system/ordered-result.json")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(expected) {
		t.Fatalf("JSON contract: got %s want %s", out, expected)
	}
	// The complete JSON bytes must be stable when input order changes.
	report.Imports = []model.ImportEvidence{second, im}
	raw, err = json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir+"/consumer.json", string(raw))
	againStatus, again, againErr := invokeSystem(t, append(systemArgs(), "-format", "json"), dir)
	if againStatus != status || again != out || againErr != stderr {
		t.Fatal("JSON bytes depend on input order")
	}
}

func assertExactGap(t *testing.T, result code.SystemResult, rule, unit, fix string) {
	t.Helper()
	for _, g := range result.Gaps {
		if g.Rule == rule && g.Unit == unit && g.Message == "The comparison lacks valid evidence." && g.Fix == fix {
			return
		}
	}
	t.Fatalf("missing exact gap: %+v", result.Gaps)
}

func TestSystemExactDeniedOutput(t *testing.T) {
	dir := systemDir(t)
	data, err := os.ReadFile(dir + "/system.yaml") // #nosec G304 -- dir is supplied by t.TempDir.
	if err != nil {
		t.Fatal(err)
	}
	policy, err := model.ParseSystem(data)
	if err != nil {
		t.Fatal(err)
	}
	policy.Permissions = nil
	data, err = json.Marshal(policy)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir+"/system.yaml", string(data))
	expected, err := os.ReadFile("testdata/system/denied-result.json")
	if err != nil {
		t.Fatal(err)
	}
	status, out, stderr := invokeSystem(t, append(systemArgs(), "-format", "json"), dir)
	if status != 1 || stderr != "" || out != string(expected) {
		t.Fatalf("denial JSON: %d %s %s", status, out, stderr)
	}
	want := "Observed imports\nshop@" + strings.Repeat("a", 40) + " -> stock@" + strings.Repeat("b", 40) + " main.go:8:2 example.org/stock/api deny\nDeclared services\nshop -> stock/http contracts/stock/v1\nFindings\nmissing-permission main.go:8:2: The consumer has no permission for this interface.\nfix: Add permission for shop to use stock/read.\nCoverage gaps\nnone\n"
	status, out, stderr = invokeSystem(t, systemArgs(), dir)
	if status != 1 || stderr != "" || out != want {
		t.Fatalf("denial text: %d %q %q", status, out, stderr)
	}
}
