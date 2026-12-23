package code

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

const testModule = "example.com/m/"

// completeReport gives a complete report. Each import has the form "from>to" with
// package names below the test module, and its site is the file of the source package.
func completeReport(owners map[string]string, ids []string, imports ...string) ComponentInspection {
	c := newComponentMeasurement(&model.Model{TestSupport: []string{testModule + "kit/..."}})
	for name, id := range owners {
		c.owners[testModule+name] = id
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for i, imp := range imports {
		from, to, _ := strings.Cut(imp, ">")
		c.addSite(componentPair{testModule + from, testModule + to}, componentPair{owners[from], owners[to]}, InspectionSite{File: from + ".go", Line: i + 1, Column: 8})
	}
	scope := InspectionScope{Module: "example.com/m", GoVersion: new("go1.27.5"), GOOS: new("linux"), GOARCH: new("amd64"), Tags: []string{"a", "b"}, Cgo: new(false)}
	return c.report(scope, []string{}, ids)
}

// sampleReport has a cycle across owners, an import within one owner and an isolated component.
func sampleReport() ComponentInspection {
	return completeReport(map[string]string{"a": "a", "a/x": "a", "b": "b", "c": "c"}, []string{"idle"}, "a>b", "a>b", "a>a/x", "b>a/x", "b>c")
}

func encodeReport(tb testing.TB, r any) []byte {
	tb.Helper()
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(r); err != nil {
		tb.Fatal(err)
	}
	return out.Bytes()
}

func checkBaseError(t *testing.T, name string, data []byte, want error) {
	t.Helper()
	r, err := parseComponentBase(data)
	if !errors.Is(err, want) || !cmp.Equal(r, ComponentInspection{}) {
		t.Errorf("%s = %+v, %v; want %v", name, r, err, want)
	}
}

func TestComponentBaseAccepts(t *testing.T) {
	for name, r := range map[string]ComponentInspection{
		"sample": sampleReport(),
		"empty":  completeReport(nil, []string{"idle"}),
	} {
		got, err := parseComponentBase(encodeReport(t, r))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if diff := cmp.Diff(r, got); diff != "" {
			t.Errorf("%s: %s", name, diff)
		}
	}
}

func TestComponentBaseVersion(t *testing.T) {
	r := sampleReport()
	r.Version = "1"
	checkBaseError(t, "version 1", encodeReport(t, r), ErrBaseVersion)
	r = sampleReport()
	r.Query = "component-comparison"
	checkBaseError(t, "other query", encodeReport(t, r), ErrBaseVersion)
	checkBaseError(t, "path report", encodeReport(t, InspectionPath{Version: "2", Gaps: []string{}, Steps: []InspectionStep{}}), ErrBaseVersion)
	checkBaseError(t, "null", []byte("null\n"), ErrBaseVersion)
}

func TestComponentBaseIncomplete(t *testing.T) {
	for want, change := range map[string]func(*ComponentInspection){
		"component filter":  func(r *ComponentInspection) { r.selectComponent("a") },
		"unknown goVersion": func(r *ComponentInspection) { r.Scope.GoVersion = nil },
		"unknown goos":      func(r *ComponentInspection) { r.Scope.GOOS = nil },
		"unknown goarch":    func(r *ComponentInspection) { r.Scope.GOARCH = nil },
		"unknown tags":      func(r *ComponentInspection) { r.Scope.Tags = nil },
		"unknown cgo":       func(r *ComponentInspection) { r.Scope.Cgo = nil },
		"evidence gap":      func(r *ComponentInspection) { r.Gaps = []string{"private-marker"} },
	} {
		r := sampleReport()
		change(&r)
		checkBaseError(t, want, encodeReport(t, r), ComparisonError("base report is incomplete: "+want))
		if _, err := compareComponentReports(t.Context(), sampleReport(), r); !errors.Is(err, ComparisonError("current report is incomplete: "+want)) {
			t.Errorf("current report with %s = %v", want, err)
		}
	}
}

func TestComponentBaseMalformed(t *testing.T) {
	valid := string(encodeReport(t, sampleReport()))
	texts := map[string]string{
		"empty":          "",
		"truncated":      valid[:len(valid)/2],
		"no line feed":   strings.TrimSuffix(valid, "\n"),
		"second value":   valid + "{}\n",
		"reformatted":    strings.Replace(valid, `","version"`, `", "version"`, 1),
		"unknown field":  strings.Replace(valid, `{"query"`, `{"private-marker":1,"query"`, 1),
		"repeated field": strings.Replace(valid, `{"query"`, `{"query":"components","query"`, 1),
		"missing field":  strings.Replace(valid, `"component":null,`, "", 1),
		"null gaps":      strings.Replace(valid, `"gaps":[]`, `"gaps":null`, 1),
		"wrong type":     strings.Replace(valid, `"line":1`, `"line":"private-marker"`, 1),
		"field case":     strings.Replace(valid, `"testSupport"`, `"testsupport"`, 1),
		"invalid UTF-8":  strings.Replace(valid, `a.go`, "\xff.go", 1),
	}
	for name, text := range texts {
		if text == valid {
			t.Fatalf("%s does not change the report", name)
		}
		checkBaseError(t, name, []byte(text), ErrBaseMalformed)
	}
	for name, change := range map[string]func(*ComponentInspection){
		"false count":        func(r *ComponentInspection) { r.Components[0].Incoming++ },
		"false neighbor":     func(r *ComponentInspection) { r.Components[0].OutgoingTo = []string{"c"} },
		"absent component":   func(r *ComponentInspection) { r.Components = r.Components[1:] },
		"repeated component": func(r *ComponentInspection) { r.Components = append(r.Components, r.Components[3]) },
		"component order":    func(r *ComponentInspection) { slices.Reverse(r.Components) },
		"wrong owner":        func(r *ComponentInspection) { r.Assignments[3].Component = "idle" },
		"repeated package":   func(r *ComponentInspection) { r.Assignments = append(r.Assignments, r.Assignments[3]) },
		"absent package":     func(r *ComponentInspection) { r.Assignments = r.Assignments[:3] },
		"foreign package":    func(r *ComponentInspection) { r.Assignments[3].Package = "example.com/z" },
		"module prefix":      func(r *ComponentInspection) { r.Assignments[3].Package = "example.com/mz" },
		"unclean package":    func(r *ComponentInspection) { r.Assignments[3].Package = testModule + "c/" },
		"invalid character": func(r *ComponentInspection) {
			// No import refers to this package, so only the path check can reject it.
			*r = completeReport(map[string]string{"not!a-package": "idle"}, nil)
		},
		"invalid module": func(r *ComponentInspection) {
			*r = completeReport(nil, []string{"idle"})
			r.Scope.Module = "example.com/not!a-module"
		},
		"test support package": func(r *ComponentInspection) { r.TestSupport = []string{testModule + "c"} },
		"pattern order":        func(r *ComponentInspection) { r.TestSupport = []string{"z", "y"} },
		"null patterns":        func(r *ComponentInspection) { r.TestSupport = nil },
		"edge order":           func(r *ComponentInspection) { slices.Reverse(r.Edges) },
		"internal as edge": func(r *ComponentInspection) {
			r.Edges, r.Internal = append(r.Internal, r.Edges...), []ComponentEdge{}
		},
		"import of itself": func(r *ComponentInspection) { r.Internal[0].Imports[0].To = r.Internal[0].Imports[0].From },
		"no sites":         func(r *ComponentInspection) { r.Edges[0].Imports[0].Sites = nil },
		"repeated site": func(r *ComponentInspection) {
			sites := &r.Edges[0].Imports[0].Sites
			*sites = append(*sites, (*sites)[1])
		},
		"no file":      func(r *ComponentInspection) { r.Edges[0].Imports[0].Sites[0].File = "" },
		"zero line":    func(r *ComponentInspection) { r.Edges[0].Imports[0].Sites[0].Line = 0 },
		"zero column":  func(r *ComponentInspection) { r.Edges[0].Imports[0].Sites[0].Column = 0 },
		"module":       func(r *ComponentInspection) { r.Scope.Module = "/private-marker" },
		"Go version":   func(r *ComponentInspection) { r.Scope.GoVersion = new("private-marker") },
		"target":       func(r *ComponentInspection) { r.Scope.GOOS = new("private-marker") },
		"target pair":  func(r *ComponentInspection) { r.Scope.GOARCH = new("wasm") },
		"tag order":    func(r *ComponentInspection) { r.Scope.Tags = []string{"b", "a"} },
		"repeated tag": func(r *ComponentInspection) { r.Scope.Tags = []string{"a", "a"} },
		"tests":        func(r *ComponentInspection) { r.Scope.Tests = true },
	} {
		r := sampleReport()
		change(&r)
		checkBaseError(t, name, encodeReport(t, r), ErrBaseMalformed)
	}
}

func TestComponentBaseIncompatible(t *testing.T) {
	other := completeReport(nil, []string{"idle"})
	other.Scope.Module = "example.com/other"
	changes := map[string]func(*ComponentInspection){
		"module":      func(r *ComponentInspection) { *r = other },
		"goVersion":   func(r *ComponentInspection) { r.Scope.GoVersion = new("go1.27.4") },
		"goos":        func(r *ComponentInspection) { r.Scope.GOOS = new("darwin") },
		"goarch":      func(r *ComponentInspection) { r.Scope.GOARCH = new("arm64") },
		"tags":        func(r *ComponentInspection) { r.Scope.Tags = []string{} },
		"cgo":         func(r *ComponentInspection) { r.Scope.Cgo = new(true) },
		"testSupport": func(r *ComponentInspection) { r.TestSupport = []string{} },
	}
	for item, change := range changes {
		base := sampleReport()
		change(&base)
		parsed, err := parseComponentBase(encodeReport(t, base))
		if err != nil {
			t.Fatalf("%s is not a valid report: %v", item, err)
		}
		r, err := compareComponentReports(t.Context(), parsed, sampleReport())
		if !errors.Is(err, ComparisonError("base report is incompatible: different "+item)) || !cmp.Equal(r, ComponentComparison{}) {
			t.Errorf("different %s = %+v, %v", item, r, err)
		}
	}
	// The validation rejects a base report with tests, so only a direct call can differ.
	base := sampleReport()
	base.Scope.Tests = true
	if item := incompatibleItem(base, sampleReport()); item != "tests" {
		t.Errorf("different tests = %q", item)
	}
	if got := slices.Sorted(maps.Keys(changes)); len(got) != 7 {
		t.Errorf("items = %q", got)
	}
}

func FuzzParseComponentBase(f *testing.F) {
	valid := encodeReport(f, sampleReport())
	f.Add(valid)
	f.Add(encodeReport(f, completeReport(nil, []string{"idle"})))
	f.Add(valid[:len(valid)/2])
	f.Add([]byte(`{"query":"components","version":"2"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := parseComponentBase(data)
		if err != nil {
			if _, ok := errors.AsType[ComparisonError](err); !ok || !cmp.Equal(r, ComponentInspection{}) {
				t.Fatalf("failure = %+v, %v", r, err)
			}
			return
		}
		if !bytes.Equal(encodeReport(t, r), data) {
			t.Fatal("accepted a report that is not canonical")
		}
	})
}

// TestComponentBaseDataPaths shows that a file name in a report is data and never an input.
func TestComponentBaseDataPaths(t *testing.T) {
	const outside = "../../private-marker\n.go"
	base := sampleReport()
	base.Edges[2].Imports[0].Sites[0].File = outside
	parsed, err := parseComponentBase(encodeReport(t, base))
	if err != nil {
		t.Fatal(err)
	}
	current := completeReport(map[string]string{"a": "a", "a/x": "a", "b": "b", "c": "c"}, []string{"idle"}, "a>b", "a>b", "a>a/x", "b>a/x")
	r, err := compareComponentReports(t.Context(), parsed, current)
	if err != nil || len(r.Imports.Removed) != 1 || r.Imports.Removed[0].Sites[0].File != outside {
		t.Errorf("comparison = %+v, %v", r, err)
	}
}
