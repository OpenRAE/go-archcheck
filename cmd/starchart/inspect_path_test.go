package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/code"
)

func TestParseInspectPathSelectors(t *testing.T) {
	for _, flags := range []string{"-path", "--path=true -json -json=false", "-tests -path", "-path=false -path --", "-path -path=false -path=true"} {
		args := append(strings.Fields(flags), "example.com/m", "example.com/m/z")
		a, err := parseInspect(args)
		if err != nil {
			t.Fatalf("parse(%q): %v", args, err)
		}
		args[len(args)-1] = "example.com/m/q"
		b, err := parseInspect(args)
		if err != nil || a.to == b.to {
			t.Fatalf("selectors lost: %+v %+v %v", a, b, err)
		}
	}
	for _, variant := range []string{"internal", "external", "recompiled"} {
		if _, err := parseInspect([]string{"-tests", "-path", "example.com/m:" + variant + ":example.com/m", "gopkg.in/yaml.v3"}); err != nil {
			t.Fatalf("valid %s selector: %v", variant, err)
		}
	}
	for _, args := range [][]string{{"-path=false"}, {"-path", "-path=false", "--"}} {
		if _, err := parseInspect(args); err != nil {
			t.Fatalf("inventory Boolean flags: %v", err)
		}
	}
}

func TestParseInspectPathInvalidSelectors(t *testing.T) {
	for _, selector := range []string{"", "./m", "../m", "m/../n", "/m", "m//n", "m/", "m/.", "m...n", "m/...", "m/n.", "-overlay=x", "m\\n", "m\nsecret", "m\x00", "m\x7f", "m\x01", "m\xff", "m/é", "m*", "m?", "m[x]", "m n", "m@n", "m::n", "m:internal", "m:internal:n:extra", "m:production:n", "m:unknown:n", "m:internal:", ":internal:m", "m:internal:../n"} {
		for _, index := range []int{2, 3} {
			args := []string{"-tests", "-path", "example.com/m", "example.com/m/z"}
			args[index] = selector
			if _, err := parseInspect(args); !errors.Is(err, errInspectArguments) {
				t.Errorf("accepted %q at %d: %v", selector, index, err)
			}
		}
	}
	for _, flags := range [][]string{{"-path"}, {"-tests", "-tests=false", "-path"}} {
		args := append(slices.Clone(flags), "m:internal:m", "m")
		if _, err := parseInspect(args); !errors.Is(err, errInspectArguments) {
			t.Fatalf("test selector without tests: %v", err)
		}
	}
}

func TestParseInspectPathInvalidArity(t *testing.T) {
	for _, input := range []string{"-path", "-path m", "-path m n o", "m n", "-path=false m n", "-path m n -json", "-path m -json", "-path=true -json=secret m n"} {
		if _, err := parseInspect(strings.Fields(input)); !errors.Is(err, errInspectArguments) {
			t.Errorf("parse(%q) = %v", input, err)
		}
	}
}

func FuzzParseInspectSelector(f *testing.F) {
	for _, seed := range []struct {
		value string
		valid bool
	}{
		{"example.com/m", true},
		{"gopkg.in/yaml.v3", true},
		{"example.com/m:internal:example.com/m", true},
		{"example.com/m_test:external:example.com/m", true},
		{"example.com/m/helper:recompiled:example.com/m", true},
		{"", false}, {"../m", false}, {"m/...", false}, {"m//n", false},
		{"-overlay=x", false}, {"m\nsecret", false}, {"m\x00\xff", false},
		{"m:internal", false}, {"m:internal:n:extra", false},
		{"m:production:n", false}, {"m:unknown:n", false},
		{"m:external:", false}, {":internal:m", false}, {"m:internal:../n", false},
	} {
		for _, tests := range []bool{false, true} {
			_, err := parseInspectSelector(seed.value, tests)
			valid := seed.valid && (tests || !strings.Contains(seed.value, ":"))
			if (err == nil) != valid || err != nil && !errors.Is(err, errInspectArguments) {
				f.Fatalf("seed %q tests=%t: valid=%t error=%v", seed.value, tests, valid, err)
			}
			f.Add(seed.value, tests)
		}
	}
	f.Fuzz(fuzzParseInspectSelector)
}

func fuzzParseInspectSelector(t *testing.T, input string, tests bool) {
	t.Helper()
	a, errA := parseInspectSelector(input, tests)
	b, errB := parseInspectSelector(input, tests)
	if a != b || !errors.Is(errA, errB) {
		t.Fatal("nondeterministic selector parser")
	}
	if errA != nil {
		if !errors.Is(errA, errInspectArguments) || a != (code.InspectionSelector{}) {
			t.Fatalf("invalid selector result: %+v, %v", a, errA)
		}
		return
	}
	if !code.InspectionSelectorPath(a.Path) {
		t.Fatalf("invalid selected path: %+v", a)
	}
	canonical := a.Path
	switch a.Variant {
	case "production":
		if a.ForTest != "" {
			t.Fatalf("production selector has forTest: %+v", a)
		}
	case "internal", "external", "recompiled":
		if !tests || !code.InspectionSelectorPath(a.ForTest) {
			t.Fatalf("invalid test selector: %+v", a)
		}
		canonical += ":" + a.Variant + ":" + a.ForTest
	default:
		t.Fatalf("unexpected variant: %+v", a)
	}
	if canonical != input {
		t.Fatalf("selector changed: %q became %q", input, canonical)
	}
}

func TestInspectionPathFormatDisagreement(t *testing.T) {
	dir := commandPathFixture(t)
	var text, jsonOut, errOut bytes.Buffer
	args := []string{"-path", "example.com/m", "example.com/m/end"}
	if status := runInspect(t.Context(), args, nil, dir, &text, &errOut); status != 0 || errOut.Len() != 0 {
		t.Fatalf("text = %d %q", status, errOut.String())
	}
	if status := runInspect(t.Context(), append([]string{"-json"}, args...), nil, dir, &jsonOut, &errOut); status != 0 || errOut.Len() != 0 {
		t.Fatalf("json = %d %q", status, errOut.String())
	}
	var r code.InspectionPath
	if err := json.Unmarshal(jsonOut.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if r.Version != "2" || !r.Found || len(r.Steps) != 2 {
		t.Fatalf("path result = %s", jsonOut.String())
	}
	want := []code.InspectionStep{
		{To: code.InspectionEndpoint{Path: "example.com/m/a", Variant: "production", Kind: "main"}, File: "p.go", Line: 2, Column: 32},
		{To: code.InspectionEndpoint{Path: "example.com/m/end", Variant: "production", Kind: "main"}, File: "a/a.go", Line: 2, Column: 10},
	}
	if diff := cmp.Diff(want, r.Steps); diff != "" {
		t.Fatal(diff)
	}
	suffix := "from \"example.com/m\" \"production\" null \"main\"\nto \"example.com/m/end\" \"production\" null \"main\" found=true\n  step \"example.com/m/a\" \"production\" null \"main\" at \"p.go\":2:32\n  step \"example.com/m/end\" \"production\" null \"main\" at \"a/a.go\":2:10\n"
	if !strings.HasSuffix(text.String(), suffix) {
		t.Fatalf("text disagrees: %q", text.String())
	}
}

func commandPathFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	t.Setenv("CGO_ENABLED", "0")
	dir := t.TempDir()
	for name, source := range map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n", "p.go": "package m\nimport (_ \"example.com/m/z\"; _ \"example.com/m/a\")\n",
		"z/z.go": "package z\nimport _ \"example.com/m/end\"\n", "a/a.go": "package a\nimport _ \"example.com/m/end\"\n", "end/e.go": "package end\n",
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, file, source)
	}
	return dir
}

func TestInspectPathSecretMarkerIsolation(t *testing.T) {
	dir := commandPathFixture(t)
	const marker = "private_credential_sentinel_126"
	t.Setenv("GH_TOKEN", marker)
	t.Setenv("GITHUB_TOKEN", marker)
	t.Setenv("INSPECTION_PRIVATE", marker)
	cases := []struct {
		args       []string
		status     int
		diagnostic string
	}{
		{[]string{"-path", marker, "example.com/m"}, 1, "source package not in module inventory"},
		{[]string{"-path", "example.com/m", marker}, 1, "target package not in import graph"},
		{[]string{"-path", "-" + marker, "example.com/m"}, 2, "invalid arguments"},
	}
	for _, tc := range cases {
		var out, errOut bytes.Buffer
		status := runInspect(t.Context(), tc.args, nil, dir, &out, &errOut)
		if status != tc.status || out.Len() != 0 || !strings.Contains(errOut.String(), tc.diagnostic) || strings.Contains(errOut.String(), marker) {
			t.Fatalf("disclosure/status = %d %q %q", status, out.String(), errOut.String())
		}
	}
	writeFile(t, filepath.Join(dir, "p.go"), "package m\nvar _ = "+marker+"\n")
	var out, errOut bytes.Buffer
	if status := runInspect(t.Context(), []string{"-path", "example.com/m", "example.com/m/end"}, nil, dir, &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: check the Go build and its dependencies\n" {
		t.Fatalf("loader diagnostic = %d %q %q", status, out.String(), errOut.String())
	}
	t.Setenv("GOFLAGS", "-overlay="+marker)
	out.Reset()
	errOut.Reset()
	if status := runInspect(t.Context(), []string{"-path", "example.com/m", "example.com/m"}, nil, dir, &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: check the Go build and its dependencies\n" {
		t.Fatalf("environment diagnostic = %d %q %q", status, out.String(), errOut.String())
	}
}

func exampleInspectionPath() code.InspectionPath {
	from := code.InspectionEndpoint{Path: "example.com/m", Variant: "internal", ForTest: new("example.com/m"), Kind: "main"}
	to := code.InspectionEndpoint{Path: "unsafe", Variant: "production", Kind: "standard"}
	return code.InspectionPath{Version: "2", Scope: code.InspectionScope{Module: "example.com/m", Tests: true}, Gaps: []string{"cgo", "goVersion", "goarch", "goos", "tags"}, From: from, To: to, Found: true, Steps: []code.InspectionStep{{To: to, File: "p_test.go", Line: 3, Column: 10}}}
}

func TestRenderInspectionPath(t *testing.T) {
	r := exampleInspectionPath()
	wantText := "scope \"example.com/m\" go=null goos=null goarch=null tags=null cgo=null tests=true\ngaps [\"cgo\",\"goVersion\",\"goarch\",\"goos\",\"tags\"]\nfrom \"example.com/m\" \"internal\" \"example.com/m\" \"main\"\nto \"unsafe\" \"production\" null \"standard\" found=true\n  step \"unsafe\" \"production\" null \"standard\" at \"p_test.go\":3:10\n"
	wantJSON := `{"version":"2","scope":{"module":"example.com/m","goVersion":null,"goos":null,"goarch":null,"tags":null,"cgo":null,"tests":true},"gaps":["cgo","goVersion","goarch","goos","tags"],"from":{"path":"example.com/m","variant":"internal","forTest":"example.com/m","kind":"main"},"to":{"path":"unsafe","variant":"production","forTest":null,"kind":"standard"},"found":true,"steps":[{"to":{"path":"unsafe","variant":"production","forTest":null,"kind":"standard"},"file":"p_test.go","line":3,"column":10}]}` + "\n"
	for _, tc := range []struct {
		json bool
		want string
	}{{false, wantText}, {true, wantJSON}} {
		var out bytes.Buffer
		if err := renderInspectionPath(&out, r, tc.json); err != nil {
			t.Fatal(err)
		}
		if out.String() != tc.want {
			t.Fatalf("json=%t got=%q want=%q", tc.json, out.String(), tc.want)
		}
	}
}

func TestInspectPathHostileOutputFields(t *testing.T) {
	r := exampleInspectionPath()
	r.From.Path = "m\"\nforged\t<record>"
	r.Steps[0].File = "p\"\nforged\r<site>.go"
	for _, format := range []bool{false, true} {
		checkInspectionPathEscaping(t, r, format)
	}
	dir := commandPathFixture(t)
	var out, errOut bytes.Buffer
	if runInspect(t.Context(), []string{"-json", "-path", "example.com/m", "example.com/m/end"}, nil, dir, &out, &errOut) != 0 {
		t.Fatal(errOut.String())
	}
	for _, private := range []string{dir, "package m", "GOPACKAGESDRIVER", "CompiledGoFiles", ".cache"} {
		if strings.Contains(out.String(), private) {
			t.Fatalf("disclosed %q", private)
		}
	}
}

func checkInspectionPathEscaping(t *testing.T, r code.InspectionPath, format bool) {
	t.Helper()
	var out bytes.Buffer
	if err := renderInspectionPath(&out, r, format); err != nil {
		t.Fatal(err)
	}
	wantLines := 5
	if format {
		wantLines = 1
	}
	if strings.Count(out.String(), "\n") != wantLines || strings.Contains(out.String(), "\nforged") || strings.Contains(out.String(), "<site>") {
		t.Fatalf("forged records = %q", out.String())
	}
	if format {
		var decoded code.InspectionPath
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(r, decoded); diff != "" {
			t.Fatal(diff)
		}
	}
}

func TestInspectionPathOutputErrors(t *testing.T) {
	for _, format := range []bool{false, true} {
		checkInspectionPathFailedWrites(t, format)
	}
	for _, args := range [][]string{{"-h"}, {"-path"}, {"-path", "missing", "target"}} {
		for _, w := range []io.Writer{failWriter{}, shortInspectWriter{}} {
			if status := runInspect(t.Context(), args, nil, "/no/such/private-marker", io.Discard, w); status != 1 {
				t.Fatalf("diagnostic/help write = %d", status)
			}
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var out, errOut bytes.Buffer
	if status := writeInspection(ctx, func(w io.Writer) error { return renderInspectionPath(w, exampleInspectionPath(), true) }, &out, &errOut); status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
		t.Fatalf("pre-output cancellation = %d %q %q", status, out.String(), errOut.String())
	}
}

func checkInspectionPathFailedWrites(t *testing.T, format bool) {
	t.Helper()
	for _, large := range []bool{false, true} {
		r := exampleInspectionPath()
		if large {
			r.Scope.Module = strings.Repeat("m", 16000)
		}
		for _, w := range []io.Writer{failWriter{}, shortInspectWriter{}} {
			var errOut bytes.Buffer
			if status := writeInspection(t.Context(), func(w io.Writer) error { return renderInspectionPath(w, r, format) }, w, &errOut); status != 1 || errOut.String() != "starchart inspect: cannot write report\n" {
				t.Fatalf("failed output = %d %q", status, errOut.String())
			}
		}
	}
	r := exampleInspectionPath()
	var full bytes.Buffer
	if err := renderInspectionPath(&full, r, format); err != nil {
		t.Fatal(err)
	}
	for budget := range full.Len() {
		if err := renderInspectionPath(&budgetInspectionWriter{remaining: budget}, r, format); err == nil {
			t.Fatalf("swallowed error json=%t byte=%d", format, budget)
		}
	}
}

func TestInspectionPathCompleteOutput(t *testing.T) {
	for _, found := range []bool{false, true} {
		r := exampleInspectionPath()
		r.Found = found
		r.Steps = []code.InspectionStep{}
		if found {
			r.To = r.From
		}
		for _, format := range []bool{false, true} {
			var out, errOut bytes.Buffer
			if status := writeInspection(t.Context(), func(w io.Writer) error { return renderInspectionPath(w, r, format) }, &out, &errOut); status != 0 || errOut.Len() != 0 || !strings.HasSuffix(out.String(), "\n") {
				t.Fatalf("complete output = %d %q %q", status, out.String(), errOut.String())
			}
			if format && !strings.HasSuffix(out.String(), `"steps":[]}`+"\n") {
				t.Fatalf("empty steps = %s", out.String())
			}
		}
	}
}
