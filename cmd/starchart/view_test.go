package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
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
		{[]string{"-tests"}, fixtureModel, 2, "-tests and -path require -observed"},
		{[]string{"-path", "example.com/m", "example.com/m"}, fixtureModel, 2, "-tests and -path require -observed"},
		{[]string{"-observed", "extra"}, fixtureModel, 2, "unexpected argument"},
		{[]string{"-observed", "-path", "example.com/m"}, fixtureModel, 2, "-path requires FROM and TO"},
		{[]string{"-observed", "-path", "example.com/m", "example.com/m", "extra"}, fixtureModel, 2, "-path requires FROM and TO"},
		{[]string{"-observed", "-path", "example.com/...", "example.com/m"}, fixtureModel, 2, "invalid package selector"},
		{[]string{"-observed", "-path", "example.com/m", "-tags=x"}, fixtureModel, 2, "invalid package selector"},
		{[]string{"-observed", "-path", "../m", "example.com/m"}, fixtureModel, 2, "invalid package selector"},
		{[]string{"-observed", "-path", "a:internal:a", "example.com/m"}, fixtureModel, 2, "invalid package selector"},
		{[]string{"-observed", "-tests", "-path", "a:other:a", "example.com/m"}, fixtureModel, 2, "invalid package selector"},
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
		f.Add(s, "html", "example.com/m", "example.com/m/a:internal:example.com/m/a")
	}
	f.Add("m", "json", "-tests", "example.com/...")
	f.Fuzz(func(t *testing.T, name, format, from, to string) {
		var stderr bytes.Buffer
		opts, ok := parseView([]string{"-model", name, "-format", format}, &stderr)
		if ok && (!fs.ValidPath(opts.model) || opts.model == "." || (opts.format != "html" && opts.format != "json") || opts.observed) {
			t.Fatal("accepted invalid input")
		}
		opts, ok = parseView([]string{"-observed", "-tests", "-path", "--", from, to}, &stderr)
		if ok && (!code.InspectionSelectorPath(opts.query.Path.From.Path) || !code.InspectionSelectorPath(opts.query.Path.To.Path)) {
			t.Fatal("accepted invalid selector")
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

func validReportModel(t *testing.T) (*model.Model, []byte) {
	t.Helper()
	data := []byte(`version: 1
module: example.com/m
system:
  id: m
  name: 'M <img src="https://invalid.example/label" onerror="alert(1)">'
  description: "<script>alert(1)</script> \u65e5\u672c\u8a9e"
people:
  - {id: user, name: User, description: A user.}
external_systems:
  - {id: ext, name: External, description: Outside.}
containers:
  - {id: app, name: App, description: Container description, technology: Go}
  - {id: other, name: Other, description: Container description, technology: Go}
  - {id: alone, name: Alone, description: Container description, technology: Go}
layers:
  - id: core
    directory: internal/core
    description: Core
    isolated: true
    uses: [api]
    external: [{path: example.org/lib/..., reason: Parse}]
  - {id: api, directory: api, description: API layer, uses: [], external: []}
components:
  - id: core
    description: Worker
    packages: [example.com/m/internal/core/...]
    containers: [app, other]
    depends_on: [api]
    modules: [example.org/lib]
  - {id: api, description: API component, packages: [example.com/m/api], containers: [app]}
relationships:
  - {from: user, to: app, description: first, technology: HTTP}
  - {from: app, to: ext, description: second, technology: HTTP}
  - {from: user, to: app, description: parallel, technology: HTTP}
  - {from: app, to: other, description: self, technology: HTTP}
  - {from: user, to: app, description: first, technology: HTTP}
test_modules: []
rules: []
`)
	parsed, findings, err := model.Parse(data, "model.yaml")
	if err != nil || len(findings) != 0 {
		t.Fatalf("parse: %v %v", err, findings)
	}
	if findings := model.Validate(parsed, "model.yaml"); len(findings) != 0 {
		t.Fatalf("validate: %v", findings)
	}
	return parsed, data
}

// reportHTMLNode permits assertions within a section instead of across the page.
type reportHTMLNode struct {
	XMLName  xml.Name         `xml:""`
	Attrs    []xml.Attr       `xml:",any,attr"`
	Inner    string           `xml:",innerxml"`
	Children []reportHTMLNode `xml:",any"`
}

func (n reportHTMLNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n reportHTMLNode) visit(f func(reportHTMLNode)) {
	f(n)
	for _, child := range n.Children {
		child.visit(f)
	}
}

func htmlSection(t *testing.T, root reportHTMLNode, id string) reportHTMLNode {
	t.Helper()
	var matches []reportHTMLNode
	root.visit(func(n reportHTMLNode) {
		if n.XMLName.Local != "article" && n.XMLName.Local != "section" {
			return
		}
		for _, child := range n.Children {
			if child.attr("id") == id {
				matches = append(matches, n)
			}
		}
	})
	if len(matches) != 1 {
		t.Fatalf("section %s: got %d matches", id, len(matches))
	}
	return matches[0]
}

func sectionLinks(n reportHTMLNode, prefix string) []string {
	links := []string{}
	n.visit(func(child reportHTMLNode) {
		if child.XMLName.Local == "a" && strings.HasPrefix(child.attr("href"), prefix) {
			links = append(links, child.attr("href"))
		}
	})
	return links
}

func assertSectionLinks(t *testing.T, n reportHTMLNode, prefix string, ids []string) {
	t.Helper()
	want := make([]string, 0, len(ids))
	for _, id := range ids {
		want = append(want, prefix+id)
	}
	if diff := cmp.Diff(want, sectionLinks(n, prefix)); diff != "" {
		t.Errorf("%s links (-want +got): %s", prefix, diff)
	}
}

func htmlText(t *testing.T, source string) string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(source))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var text strings.Builder
	for {
		token, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return text.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		if data, ok := token.(xml.CharData); ok {
			text.Write(data)
		}
	}
}

func assertRelationshipRows(t *testing.T, n reportHTMLNode, rows []reportRelationship, targets map[string]string) {
	t.Helper()
	want, got := map[string]int{}, map[string]int{}
	for _, row := range rows {
		from, to := targets[row.From], targets[row.To]
		text := "Source: " + from + " → Target: " + to + " — " + row.Description
		if row.Technology != "" {
			text += " (" + row.Technology + ")"
		}
		want[text+"|#"+from+"|#"+to]++
	}
	n.visit(func(child reportHTMLNode) {
		if child.XMLName.Local != "li" {
			return
		}
		text := htmlText(t, child.Inner)
		if strings.HasPrefix(text, "Source:") {
			got[text+"|"+strings.Join(sectionLinks(child, "#"), "|")]++
		}
	})
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("directed rows and counts (-want +got): %s", diff)
	}
}

func renderedReportReferences(t *testing.T) (architectureReport, reportHTMLNode) {
	t.Helper()
	m, _ := validReportModel(t)
	r, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	data, err := prepareReport(r, "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded architectureReport
	if decodeErr := json.Unmarshal(data, &decoded); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	data, err = prepareReport(r, "html")
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var root reportHTMLNode
	if err := dec.Decode(&root); err != nil {
		t.Fatal(err)
	}
	return decoded, root
}

func TestViewHTMLJSONReferences(t *testing.T) {
	decoded, root := renderedReportReferences(t)
	targets := map[string]string{decoded.System.ID: "system-" + decoded.System.ID}
	for _, p := range decoded.People {
		targets[p.ID] = "person-" + p.ID
	}
	for _, e := range decoded.ExternalSystems {
		targets[e.ID] = "external-" + e.ID
	}
	for _, c := range decoded.Containers {
		targets[c.ID] = "container-" + c.ID
	}
	assertRelationshipRows(t, htmlSection(t, root, "context"), decoded.Relationships, targets)
	for _, c := range decoded.Containers {
		section := htmlSection(t, root, "container-"+c.ID)
		assertSectionLinks(t, section, "#component-", c.Components)
		var rows []reportRelationship
		for _, row := range decoded.Relationships {
			if row.From == c.ID || row.To == c.ID {
				rows = append(rows, row)
			}
		}
		assertRelationshipRows(t, section, rows, targets)
	}
	for _, c := range decoded.Components {
		section := htmlSection(t, root, "component-"+c.ID)
		assertSectionLinks(t, section, "#container-", c.Containers)
		assertSectionLinks(t, section, "#layer-", []string{c.Layer})
	}
	for _, l := range decoded.Layers {
		assertSectionLinks(t, htmlSection(t, root, "layer-"+l.ID), "#component-", l.Components)
	}
}

func TestViewStdoutTerminalControls(t *testing.T) {
	m, data := validReportModel(t)
	text := "Readable \u65e5\u672c\u8a9e <tag> & \t\n\r" + terminalControls() + " end"
	m.System.Name, m.System.Description = text, text
	m.People[0].Name, m.People[0].Description = text, text
	m.ExternalSystems[0].Name, m.ExternalSystems[0].Description = text, text
	m.Containers[0].Name, m.Containers[0].Description, m.Containers[0].Technology = text, text, text
	m.Layers[0].Description, m.Layers[0].External[0].Reason = text, text
	m.Components[0].Description = text
	m.Relationships[0].Description, m.Relationships[0].Technology = text, text
	// Escape all control characters for YAML, including C1 controls.
	value := strconv.QuoteToASCII(text)
	data = []byte(strings.NewReplacer(
		`'M <img src="https://invalid.example/label" onerror="alert(1)">'`, value,
		`"<script>alert(1)</script> \u65e5\u672c\u8a9e"`, value,
		"name: User, description: A user.", "name: "+value+", description: "+value,
		"name: External, description: Outside.", "name: "+value+", description: "+value,
		"name: App, description: Container description, technology: Go", "name: "+value+", description: "+value+", technology: "+value,
		"description: Core", "description: "+value,
		"reason: Parse", "reason: "+value,
		"description: Worker", "description: "+value,
	).Replace(string(data)))
	data = []byte(strings.Replace(string(data), "description: first, technology: HTTP", "description: "+value+", technology: "+value, 1))
	for _, format := range []string{"html", "json"} {
		t.Run(format, func(t *testing.T) {
			status, out, stderr := runCommand(t, []string{"view", "-format", format}, fstest.MapFS{"architecture/model.yaml": {Data: data}})
			if status != 0 || stderr != "" {
				t.Fatalf("status %d stderr %q", status, stderr)
			}
			assertNoTerminalControls(t, out)
			assertControlReportValues(t, out, format, m)
		})
	}
}

func assertControlReportValues(t *testing.T, out, format string, m *model.Model) {
	t.Helper()
	if format == "html" {
		if !strings.Contains(out, "Readable \u65e5\u672c\u8a9e &lt;tag&gt; &amp; ") || !strings.Contains(out, "\t\n\r") {
			t.Fatal("HTML lost normal text or whitespace")
		}
		return
	}
	var decoded architectureReport
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatal(err)
	}
	want, err := buildReport(m)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, &decoded); diff != "" {
		t.Fatal(diff)
	}
}

func TestViewUnknownRuleLayer(t *testing.T) {
	data := strings.Replace(fixtureModel, "rules: []", "rules: [{id: rule, description: Rule, scope: {layers: [missing], test_files: false}, forbid_imports: [os], fix: Fix}]", 1)
	_, findings, err := model.Parse([]byte(data), "model.yaml")
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected schema-valid rule: %v %v", err, findings)
	}
	status, out, stderr := runCommand(t, []string{"view"}, fstest.MapFS{"architecture/model.yaml": {Data: []byte(data)}})
	if status != 1 || out != "" || !strings.Contains(stderr, `rule "rule" names unknown layer "missing"`) || strings.Contains(stderr, "breaks the schema") {
		t.Fatalf("status %d out %q stderr %q", status, out, stderr)
	}
}

func TestFindingTerminalControls(t *testing.T) {
	name := "bad" + terminalControls() + ".md"
	// Every finding field uses the same escaping, while layout stays intact.
	f := finding.Finding{Location: name, Rule: name, Message: name, Fix: name}
	assertNoTerminalControls(t, safeFinding(f))
	if !strings.Contains(safeFinding(f), "\n\tfix: ") {
		t.Fatal("lost finding layout")
	}
}
