package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRenderReport(t *testing.T) {
	r, err := buildReport(populatedReportModel())
	if err != nil {
		t.Fatal(err)
	}
	data, err := prepareReport(r, "html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(data)
	for _, want := range []string{"Declared architecture. Observations are unavailable.", "&lt;script&gt;", "\u65e5\u672c\u8a9e", "Source:", "Target:", "HTTP", "example.org/lib/...", "Parse", "internal/core", "Isolated: true", ":focus", "report version 1"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
	assertLocalHTML(t, data)
	again, err := prepareReport(r, "html")
	if err != nil || !bytes.Equal(data, again) {
		t.Fatal("nondeterministic HTML", err)
	}
	data, err = prepareReport(r, "json")
	if err != nil || !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatal("JSON", err)
	}
}

// The fixed template is XML-compatible HTML, so the standard decoder can check its structure.
func assertLocalHTML(t *testing.T, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	ids := map[string]bool{}
	var links []string
	for {
		tok, tokenErr := dec.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			t.Fatal(tokenErr)
		}
		e, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		links = append(links, checkHTMLNode(t, e, ids)...)
	}
	for _, id := range links {
		if !ids[id] {
			t.Errorf("unresolved %q", id)
		}
	}
	for _, id := range []string{"contents", "context", "containers", "layers", "components", "layer-core", "component-core", "container-other", "container-alone", "person-user", "external-ext", "system-m"} {
		if !ids[id] {
			t.Errorf("missing target %s", id)
		}
	}
}

func TestRenderFailures(t *testing.T) {
	r, _ := buildReport(populatedReportModel())
	for _, source := range []string{`{{.Missing}}`, `{{`} {
		data, err := prepareHTML(r, source)
		if err == nil || len(data) != 0 {
			t.Fatal("render failure emitted output", err)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := deliverReport(ctx, io.Discard, []byte("x")); err == nil {
		t.Fatal("cancellation lost")
	}
}

func TestViewCommand(t *testing.T) {
	for _, format := range []string{"html", "json"} {
		var out, stderr bytes.Buffer
		fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
		env := environment{getenv: func(string) string { t.Fatal("environment read"); return "" }}
		status := run(t.Context(), []string{"view", "-format", format}, fsys, "missing", env, &out, &stderr)
		if status != 0 || out.Len() == 0 || stderr.Len() != 0 {
			t.Fatalf("%s: %d %q %q", format, status, out.String(), stderr.String())
		}
		if format == "html" && !strings.Contains(out.String(), "No components declared.") {
			t.Fatal("empty state")
		}
	}
}

func TestViewUsageAndValidation(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		data       string
		status     int
		diagnostic string
	}{
		{[]string{"-h"}, fixtureModel, 2, "No Go packages"},
		{[]string{"-unknown"}, fixtureModel, 2, "flag provided"},
		{[]string{"-model"}, fixtureModel, 2, "flag needs an argument"},
		{[]string{"extra"}, fixtureModel, 2, "unexpected argument"},
		{[]string{"-format", "JSON"}, fixtureModel, 2, "-format must be html or json"},
		{[]string{"-model", "../x"}, fixtureModel, 2, "relative file path"},
		{[]string{"-model", "."}, fixtureModel, 2, "relative file path"},
		{[]string{"-code=false"}, fixtureModel, 2, "flag provided"},
		{nil, "[bad", 1, "decode the model"},
		{nil, strings.Replace(fixtureModel, "relationships: []", "relationships: [{from: missing, to: app, description: Missing}]", 1), 1, "finding"},
		{nil, strings.Replace(fixtureModel, "components: []", "components: [{id: bad, containers: [app], description: Bad, packages: [example.com/m/outside]}]", 1), 1, "exactly one layer"},
		{nil, strings.Replace(fixtureModel, "test_modules: []", "test_modules: [bad module]", 1), 1, "finding"},
		{nil, "version: 9", 1, "breaks the schema"},
		{nil, strings.Replace(fixtureModel, "uses: []", "uses: [missing]", 1), 1, "finding"},
		{nil, strings.Replace(fixtureModel, "rules: []", "rules: [{id: rule, description: Rule, scope: {layers: [missing], test_files: false}, forbid_imports: [os], fix: Fix}]", 1), 1, `rule "rule" names unknown layer "missing"`},
		{[]string{"-model", "missing"}, fixtureModel, 1, "read the model"},
		{[]string{"-model", "bad\nname"}, fixtureModel, 1, `bad\nname`},
	} {
		status, out, stderr := runCommand(t, append([]string{"view"}, tc.args...), fstest.MapFS{"architecture/model.yaml": {Data: []byte(tc.data)}})
		if status != tc.status || out != "" || !strings.Contains(stderr, tc.diagnostic) {
			t.Errorf("%v: %d %q %q; want %d %q", tc.args, status, out, stderr, tc.status, tc.diagnostic)
		}
	}
}

func TestViewOutputFailures(t *testing.T) {
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
	for _, w := range []io.Writer{failWriter{}, shortReportWriter{}} {
		var stderr bytes.Buffer
		if status := run(t.Context(), []string{"view"}, fsys, ".", environment{}, w, &stderr); status != 1 || !strings.Contains(stderr.String(), "write report") {
			t.Fatalf("%d %q", status, stderr.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if status := run(ctx, []string{"view"}, nil, ".", environment{}, io.Discard, failWriter{}); status != 1 {
		t.Fatal(status)
	}
	if status := run(t.Context(), []string{"view", "-h"}, nil, ".", environment{}, io.Discard, failWriter{}); status != 2 {
		t.Fatal(status)
	}
}

func checkHTMLNode(t *testing.T, e xml.StartElement, ids map[string]bool) []string {
	t.Helper()
	switch e.Name.Local {
	case "script", "iframe", "img", "link":
		t.Fatalf("active resource %s", e.Name.Local)
	}
	var links []string
	for _, a := range e.Attr {
		switch {
		case a.Name.Local == "id":
			if ids[a.Value] {
				t.Fatalf("duplicate id %q", a.Value)
			}
			ids[a.Value] = true
		case a.Name.Local == "href":
			if !strings.HasPrefix(a.Value, "#") {
				t.Fatalf("external link %q", a.Value)
			}
			links = append(links, strings.TrimPrefix(a.Value, "#"))
		case strings.HasPrefix(a.Name.Local, "on") || a.Name.Local == "src":
			t.Fatalf("active attribute %s", a.Name.Local)
		}
	}
	return links
}

func FuzzParseView(f *testing.F) {
	for _, s := range []string{"architecture/model.yaml", "../model", "bad\nname", "."} {
		f.Add(s, "html")
	}
	f.Fuzz(func(t *testing.T, name, format string) {
		var stderr bytes.Buffer
		gotName, gotFormat, ok := parseView([]string{"-model", name, "-format", format}, &stderr)
		if ok && (!fs.ValidPath(gotName) || gotName == "." || (gotFormat != "html" && gotFormat != "json")) {
			t.Fatal("accepted invalid input")
		}
	})
}

func TestViewCancellationDuringReadAndWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	fsys := cancelReadFS{FS: fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}, cancel: cancel}
	var out, stderr bytes.Buffer
	if status := run(ctx, []string{"view"}, fsys, ".", environment{}, &out, &stderr); status != 1 || out.Len() != 0 || !strings.Contains(stderr.String(), "context canceled") {
		t.Fatalf("read cancellation: %d %q %q", status, out.String(), stderr.String())
	}
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	if err := deliverReport(ctx, cancelOutput{cancel: cancel}, []byte("complete")); !errors.Is(err, context.Canceled) {
		t.Fatalf("late cancellation: %v", err)
	}
}

type cancelReadFS struct {
	fs.FS

	cancel context.CancelFunc
}

func (f cancelReadFS) ReadFile(name string) ([]byte, error) {
	data, err := fs.ReadFile(f.FS, name)
	f.cancel()
	return data, err
}

type cancelOutput struct{ cancel context.CancelFunc }

func (w cancelOutput) Write(p []byte) (int, error) { w.cancel(); return len(p), nil }

func TestDiagnosticControls(t *testing.T) {
	got := safeDiagnostic("ok\n\r\x1b\t\u202e\u2028\u65e5")
	if got != "ok\\n\\r\\x1b\\t\\u202e\\u2028\u65e5" {
		t.Fatalf("diagnostic %q", got)
	}
}

func TestHTMLJSONValues(t *testing.T) {
	m, _ := validReportModel(t)
	r, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	html, err := prepareReport(r, "html")
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(bytes.NewReader(html))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var visible strings.Builder
	for {
		tok, tokenErr := dec.Token()
		if errors.Is(tokenErr, io.EOF) {
			break
		}
		if tokenErr != nil {
			t.Fatal(tokenErr)
		}
		if text, ok := tok.(xml.CharData); ok {
			visible.Write(text)
		}
	}
	data, err := prepareReport(r, "json")
	if err != nil {
		t.Fatal(err)
	}
	var root any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatal(err)
	}
	checkVisibleValues(t, root, visible.String())
}

func checkVisibleValues(t *testing.T, value any, visible string) {
	t.Helper()
	switch v := value.(type) {
	case string:
		if !strings.Contains(visible, v) {
			t.Errorf("JSON value absent from HTML: %q", v)
		}
	case []any:
		for _, e := range v {
			checkVisibleValues(t, e, visible)
		}
	case map[string]any:
		for _, e := range v {
			checkVisibleValues(t, e, visible)
		}
	}
}

func TestViewFindingLayoutAndUntrustedPath(t *testing.T) {
	name := "bad\nname.yaml"
	data := strings.Replace(fixtureModel, "uses: []", "uses: [missing]", 1)
	status, out, stderr := runCommand(t, []string{"view", "-model", name}, fstest.MapFS{name: {Data: []byte(data)}})
	if status != 1 || out != "" || !strings.Contains(stderr, `bad\nname.yaml: model:`) || !strings.Contains(stderr, "\n\tfix: ") || strings.Contains(stderr, name) {
		t.Fatalf("finding layout: %d %q %q", status, out, stderr)
	}
}
