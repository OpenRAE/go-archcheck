package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

func validReportModel(t *testing.T) (*model.Model, []byte) {
	t.Helper()
	m := populatedReportModel()
	for i := range m.Containers {
		m.Containers[i].Description = "Container description"
		m.Containers[i].Technology = "Go"
	}
	m.Layers[1].Description = "API layer"
	m.Components[1].Description = "API component"
	// Include identical parallel declarations as well as a distinct parallel row.
	m.Relationships[3].To = "other"
	m.Relationships = append(m.Relationships, m.Relationships[0])
	for i := range m.Relationships {
		if m.Relationships[i].Technology == "" {
			m.Relationships[i].Technology = "HTTP"
		}
	}
	data, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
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

func TestRegressionHTMLJSONReferences(t *testing.T) {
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

func terminalControls() string {
	var text strings.Builder
	for r := rune(0); r <= 0x9f; r++ {
		if unicode.IsControl(r) {
			text.WriteRune(r)
		}
	}
	return text.String()
}

func assertNoTerminalControls(t *testing.T, s string) {
	t.Helper()
	for _, r := range s {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			t.Errorf("raw terminal control %U", r)
		}
	}
}

func TestRegressionViewStdoutTerminalControls(t *testing.T) {
	m, _ := validReportModel(t)
	text := "Readable \u65e5\u672c\u8a9e <tag> & \t\n\r" + terminalControls() + " end"
	m.System.Name, m.System.Description = text, text
	m.People[0].Name, m.People[0].Description = text, text
	m.ExternalSystems[0].Name, m.ExternalSystems[0].Description = text, text
	m.Containers[0].Name, m.Containers[0].Description, m.Containers[0].Technology = text, text, text
	m.Layers[0].Description, m.Layers[0].External[0].Reason = text, text
	m.Components[0].Description = text
	m.Relationships[0].Description, m.Relationships[0].Technology = text, text
	data, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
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

func TestRegressionCheckStderrTerminalControls(t *testing.T) {
	name := "bad" + terminalControls() + ".md"
	status, out, stderr := runCommand(t, []string{"-code=false"}, fstest.MapFS{
		"architecture/model.yaml":      {Data: []byte(fixtureModel)},
		"architecture/designs/" + name: {Data: []byte(fixtureRecord)},
	})
	if status != 1 || out != "" || !strings.Contains(stderr, "the file name is not NNNN-slug.md") || !strings.Contains(stderr, safeDiagnostic(name)) {
		t.Fatalf("status %d out %q stderr %q", status, out, stderr)
	}
	assertNoTerminalControls(t, stderr)
	// Every finding field uses the same escaping, while layout stays intact.
	f := finding.Finding{Location: name, Rule: name, Message: name, Fix: name}
	assertNoTerminalControls(t, safeFinding(f))
	if !strings.Contains(safeFinding(f), "\n\tfix: ") {
		t.Fatal("lost finding layout")
	}
}

func TestRegressionViewUnknownRuleLayer(t *testing.T) {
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
