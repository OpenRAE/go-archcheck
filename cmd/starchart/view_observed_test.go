package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/code"
)

const observedFixtureModel = `version: 1
module: example.com/m
system: {id: m, name: M, description: A system.}
people: []
external_systems: []
relationships: []
containers: [{id: app, name: App, technology: Go, description: The application.}]
layers:
  - {id: top, directory: a, description: Top, uses: [low], external: []}
  - {id: low, directory: low, description: Low, uses: [], external: []}
components:
  - {id: a, description: A, packages: [example.com/m/a], containers: [app], depends_on: [b, c]}
  - {id: b, description: B, packages: [example.com/m/low/b], containers: [app]}
  - {id: c, description: C, packages: [example.com/m/low/c], containers: [app]}
  - {id: idle, description: Idle, packages: [example.com/m/low/idle], containers: [app]}
test_modules: []
rules:
  - {id: no-sort, description: "Sort <b>outside</b>.", scope: {layers: [low], test_files: false}, forbid_imports: [sort], fix: "Call \"x\" & <script>y</script>."}
`

// observedFixture has a permitted, a prohibited and an unassigned import.
func observedFixture(t *testing.T) string {
	t.Helper()
	dir := commandPathFixture(t)
	for _, name := range []string{"p.go", "z", "a", "end"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for name, source := range map[string]string{
		"architecture/model.yaml": observedFixtureModel,
		"a/a.go":                  "package a\nimport _ \"example.com/m/low/b\"\n",
		"low/b/b.go":              "package b\nimport (_ \"sort\"; _ \"example.com/m/low/c\")\n",
		"low/c/c.go":              "package c\n",
		"low/free/f.go":           "package free\nimport _ \"sort\"\n",
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, file, source)
	}
	return dir
}

func runObserved(t *testing.T, dir string, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	status := run(t.Context(), append([]string{"view", "-observed"}, args...), os.DirFS(dir), dir, environment{}, &out, &stderr)
	return status, out.String(), stderr.String()
}

// observedReports gives the decoded JSON report and the HTML text and tree of one query.
func observedReports(t *testing.T, dir string, args ...string) (architectureReport, string, reportHTMLNode) {
	t.Helper()
	status, data, stderr := runObserved(t, dir, append([]string{"-format", "json"}, args...)...)
	if status != 0 || stderr != "" {
		t.Fatalf("JSON: %d %q", status, stderr)
	}
	var report architectureReport
	if err := json.Unmarshal([]byte(data), &report); err != nil {
		t.Fatal(err)
	}
	if report.ReportVersion != 2 || report.Scope != "observed" || report.Observations == nil {
		t.Fatalf("report header %+v", report)
	}
	status, html, stderr := runObserved(t, dir, args...)
	if status != 0 || stderr != "" {
		t.Fatalf("HTML: %d %q", status, stderr)
	}
	var value any
	if err := json.Unmarshal([]byte(data), &value); err != nil {
		t.Fatal(err)
	}
	checkVisibleValues(t, value, htmlText(t, html))
	dec := xml.NewDecoder(strings.NewReader(html))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	var root reportHTMLNode
	if err := dec.Decode(&root); err != nil {
		t.Fatal(err)
	}
	assertObservedLinks(t, root)
	assertObservedParity(t, report, root)
	return report, htmlText(t, html), root
}

// assertObservedLinks checks that each local link has one target outside closed controls.
func assertObservedLinks(t *testing.T, root reportHTMLNode) {
	t.Helper()
	ids, links := map[string]bool{}, []string{}
	root.visit(func(n reportHTMLNode) {
		links = append(links, checkHTMLNode(t, xml.StartElement{Name: n.XMLName, Attr: n.Attrs}, ids)...)
		if n.XMLName.Local != "details" {
			return
		}
		n.visit(func(child reportHTMLNode) {
			if child.attr("id") != "" {
				t.Errorf("fragment target inside a closed control: %q", child.attr("id"))
			}
		})
	})
	for _, id := range links {
		if !ids[id] {
			t.Errorf("unresolved link %q", id)
		}
	}
}

// jsonRows gives one row for each import and each path step.
func jsonRows(o *code.Observations) ([]string, []string) {
	var imports, steps []string
	for _, p := range o.Packages {
		for _, imp := range p.Imports {
			label, target := "Observed", "C"
			if len(imp.Findings) > 0 {
				label = "Observed, Prohibited"
			}
			if imp.To != nil {
				target = imp.To.Path
			}
			imports = append(imports, fmt.Sprintf("%s|%s|%s|%s:%d:%d|%d", label, p.Source.Path, target, imp.File, imp.Line, imp.Column, len(imp.Findings)))
		}
	}
	if o.Path != nil {
		for _, s := range o.Path.Steps {
			steps = append(steps, fmt.Sprintf("%s|%s:%d:%d", s.To.Path, s.File, s.Line, s.Column))
		}
	}
	return imports, steps
}

// assertObservedParity compares each import row and path step with the JSON report.
func assertObservedParity(t *testing.T, report architectureReport, root reportHTMLNode) {
	t.Helper()
	want, steps := jsonRows(report.Observations)
	var got []string
	var gotSteps []string
	root.visit(func(n reportHTMLNode) {
		switch n.attr("class") {
		case "import":
			got = append(got, strings.Join(append(classTexts(t, n, "label", "from", "to", "site"), strconv.Itoa(len(classTexts(t, n, "rule")))), "|"))
		case "step":
			gotSteps = append(gotSteps, strings.Join(classTexts(t, n, "to", "site"), "|"))
		}
	})
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("imports (-json +html): %s", diff)
	}
	if diff := cmp.Diff(steps, gotSteps); diff != "" {
		t.Errorf("steps (-json +html): %s", diff)
	}
}

func classTexts(t *testing.T, n reportHTMLNode, classes ...string) []string {
	t.Helper()
	var texts []string
	for _, class := range classes {
		n.visit(func(child reportHTMLNode) {
			if child.attr("class") == class {
				texts = append(texts, htmlText(t, child.Inner))
			}
		})
	}
	return texts
}

func requireTexts(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestViewObservedRelationships(t *testing.T) {
	report, text, root := observedReports(t, observedFixture(t))
	if report.Observations.Path != nil || len(report.Observations.Packages) != 4 {
		t.Fatalf("observations %+v", report.Observations)
	}
	requireTexts(t, text, "Go version: Unavailable", "Tags: Unavailable", "Gaps in the evidence", "goVersion", "Tests: false")
	a := htmlSection(t, root, "component-a")
	requireTexts(t, htmlText(t, a.Inner), "Declared: Component b", "a/a.go:2:10", "Declared: Component c", "No observed import in this build.")
	if links := sectionLinks(a, "#observed-site-"); len(links) != 1 {
		t.Errorf("declared dependency sites %v", links)
	}
	requireTexts(t, htmlText(t, htmlSection(t, root, "component-idle").Inner), "No packages observed in this build.")
	if strings.Contains(text, "unknown-package") {
		t.Error("coverage finding in the selected build")
	}
}

func TestViewObservedDisclosure(t *testing.T) {
	_, _, root := observedReports(t, observedFixture(t))
	var findings []string
	htmlSection(t, root, "observed-packages").visit(func(n reportHTMLNode) {
		if n.XMLName.Local == "details" && n.attr("class") == "finding" {
			findings = append(findings, htmlText(t, n.Inner))
			if n.Children[0].XMLName.Local != "summary" || n.attr("open") != "" {
				t.Error("finding has no closed summary")
			}
		}
	})
	i := slices.IndexFunc(findings, func(s string) bool { return strings.Contains(s, "no-sort") && strings.Contains(s, "low/b/b.go:2") })
	if i < 0 {
		t.Fatalf("findings %q", findings)
	}
	requireTexts(t, findings[i], "Sort <b>outside</b>.", `Fix: Call "x" & <script>y</script>.`)
}

func TestViewObservedMissingOwner(t *testing.T) {
	report, text, root := observedReports(t, observedFixture(t))
	i := slices.IndexFunc(report.Observations.Packages, func(p code.ObservedPackage) bool { return p.Owner == nil })
	if i < 0 || report.Observations.Packages[i].Findings[0].Rule != "package-owner" {
		t.Fatalf("packages %+v", report.Observations.Packages)
	}
	requireTexts(t, text, "Owner unavailable")
	list := htmlSection(t, root, "unassigned")
	// The package finding and the finding of its import are both without an owner.
	if rules := classTexts(t, list, "rule"); !slices.Equal(rules, []string{"package-owner", "no-sort"}) {
		t.Errorf("unassigned rules %q", rules)
	}
	if len(sectionLinks(list, "#observed-package-")) != 2 || len(sectionLinks(list, "#observed-site-")) != 1 {
		t.Errorf("unassigned links %v", sectionLinks(list, "#"))
	}
}

func TestViewObservedPaths(t *testing.T) {
	dir := observedFixture(t)
	const a, c = "example.com/m/a", "example.com/m/low/c"
	report, _, root := observedReports(t, dir, "-path", a, c)
	if path := report.Observations.Path; path == nil || !path.Found || len(path.Steps) != 2 {
		t.Fatalf("path %+v", path)
	}
	// Each step leads to the import row with the same site.
	section := htmlSection(t, root, "path")
	links := sectionLinks(section, "#observed-site-")
	if len(links) != 2 {
		t.Fatalf("site links %v", links)
	}
	for i, step := range report.Observations.Path.Steps {
		root.visit(func(n reportHTMLNode) {
			if "#"+n.attr("id") != links[i] {
				return
			}
			want := []string{step.To.Path, fmt.Sprintf("%s:%d:%d", step.File, step.Line, step.Column)}
			if diff := cmp.Diff(want, classTexts(t, n, "to", "site")); diff != "" {
				t.Errorf("step %d (-json +html): %s", i, diff)
			}
		})
	}
	report, _, root = observedReports(t, dir, "-path", c, a)
	if path := report.Observations.Path; path.Found || path.Steps == nil {
		t.Fatalf("path %+v", path)
	}
	requireTexts(t, htmlText(t, htmlSection(t, root, "path").Inner), "Unreachable in this build.")
	_, _, root = observedReports(t, dir, "-path", a, a)
	requireTexts(t, htmlText(t, htmlSection(t, root, "path").Inner), "Same package.")
	_, _, root = observedReports(t, dir, "-path", a, "sort")
	requireTexts(t, htmlText(t, htmlSection(t, root, "observed-targets").Inner), "sort")
}

func TestViewObservedVariants(t *testing.T) {
	dir := observedFixture(t)
	writeFile(t, filepath.Join(dir, "low/c/x_test.go"), "package c_test\nimport _ \"example.com/m/low/b\"\n")
	report, text, _ := observedReports(t, dir, "-tests", "-path", "example.com/m/low/c_test:external:example.com/m/low/c", "example.com/m/low/b")
	if !report.Observations.Build.Tests || !report.Observations.Path.Found {
		t.Fatalf("observations %+v", report.Observations)
	}
	requireTexts(t, text, "Tests: true", "external test of example.com/m/low/c")
}

func TestViewObservedIncomplete(t *testing.T) {
	dir := observedFixture(t)
	const marker = "private_marker_145"
	cases := []struct {
		file, source, diagnostic string
		args                     []string
	}{
		{"low/c/c.go", "package c\nvar _ = " + marker + "\n", "starchart: observations unavailable: check the Go build and its dependencies\n", nil},
		{"low/c/c.go", "package c\n", "starchart: observations unavailable: source package not in module inventory\n", []string{"-path", marker, "example.com/m/a"}},
		{"low/c/c.go", "package c\n", "starchart: observations unavailable: target package not in import graph\n", []string{"-path", "example.com/m/a", marker}},
		{"go.mod", "broken\n", "starchart: observations unavailable: check go.mod in the current directory\n", nil},
	}
	for _, tc := range cases {
		writeFile(t, filepath.Join(dir, tc.file), tc.source)
		for _, format := range []string{"html", "json"} {
			status, out, stderr := runObserved(t, dir, append([]string{"-format", format}, tc.args...)...)
			if status != 1 || out != "" || !strings.HasPrefix(stderr, tc.diagnostic) || strings.Contains(stderr, marker) {
				t.Errorf("%s: %d %q %q", format, status, out, stderr)
			}
		}
	}
}

func TestViewObservedModuleMismatch(t *testing.T) {
	dir := observedFixture(t)
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/other\n\ngo 1.27.0\n")
	for _, name := range []string{"a", "low/b"} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if status, out, stderr := runObserved(t, dir); status != 1 || out != "" || stderr != "starchart: model module does not match go.mod\n" {
		t.Errorf("%d %q %q", status, out, stderr)
	}
}

func TestViewObservedOutputFailure(t *testing.T) {
	dir := observedFixture(t)
	for _, w := range []io.Writer{failWriter{}, shortReportWriter{}} {
		var stderr bytes.Buffer
		if status := run(t.Context(), []string{"view", "-observed"}, os.DirFS(dir), dir, environment{}, w, &stderr); status != 1 || !strings.Contains(stderr.String(), "write report") {
			t.Errorf("%d %q", status, stderr.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	fsys := cancelReadFS{FS: os.DirFS(dir), cancel: cancel}
	var out, stderr bytes.Buffer
	if status := run(ctx, []string{"view", "-observed"}, fsys, dir, environment{}, &out, &stderr); status != 1 || out.Len() != 0 {
		t.Errorf("cancellation %d %q", status, out.String())
	}
	// A new run gives the full report, with the same bytes each time.
	_, first, _ := runObserved(t, dir)
	_, second, _ := runObserved(t, dir)
	if first == "" || first != second {
		t.Error("reports differ")
	}
}
