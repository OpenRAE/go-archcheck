package model

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

const reportFixture = `{"version":"1","producer":{"name":"inventory","version":"0.1.0"},"unit":"shop","revision":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","scope":{"language":"go","goos":"linux","goarch":"amd64","tags":[],"cgo":false,"tests":true},"coverage":{"status":"complete","gaps":[]},"imports":[{"source":"example.org/shop","target":"example.org/stock/api","site":{"path":"main.go","line":8,"column":2},"resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}]}`
const bindingFixture = `{"consumer":"shop","provider":"stock","resolution":{"kind":"go","module":"example.org/stock","version":"v1.2.0","revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}`

func TestParseImportReport(t *testing.T) {
	r, err := ParseImportReport([]byte(reportFixture))
	if err != nil || r == nil {
		t.Fatalf("valid report: %v", err)
	}
	for _, data := range []string{
		strings.Replace(reportFixture, `"version":"1"`, `"version":"2"`, 1),
		strings.Replace(reportFixture, `"line":8`, `"line":0`, 1), strings.Replace(reportFixture, `"line":8`, `"line":1.5`, 1),
		strings.Replace(reportFixture, "main.go", "../secret", 1), strings.Replace(reportFixture, "v1.2.0", "v01.2.0", 1),
		strings.Replace(reportFixture, `"status":"complete"`, `"status":"incomplete"`, 1),
		strings.Replace(reportFixture, `"tags":[]`, `"tags":["x","x"]`, 1),
		strings.Replace(reportFixture, `"kind":"go"`, `"kind":"python"`, 1),
		strings.ReplaceAll(reportFixture, strings.Repeat("a", 40), strings.Repeat("0", 40)), reportFixture + "{}",
		strings.Replace(reportFixture, `"module":"example.org/stock"`, `"module":"example.org/stock","replacement":{"local":"../host"}`, 1),
	} {
		if r, err := ParseImportReport([]byte(data)); err == nil || r != nil {
			t.Errorf("invalid report accepted: %.100q", data)
		}
	}
}

func TestParseBinding(t *testing.T) {
	if b, err := ParseBinding([]byte(bindingFixture)); err != nil || b == nil {
		t.Fatalf("valid binding: %v", err)
	}
	for _, data := range []string{bindingFixture + "{}", strings.Replace(bindingFixture, `"provider":"stock"`, `"provider":"shop"`, 1), strings.Replace(bindingFixture, `,"revision":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"`, "", 1), strings.Repeat(" ", BindingLimit+1), `{"consumer":"shop","provider":"stock","resolution":{"kind":"standard"}}`} {
		if b, err := ParseBinding([]byte(data)); err == nil || b != nil {
			t.Errorf("bad binding accepted: %.100q", data)
		}
	}
}

func TestBindingRetainsInputShape(t *testing.T) {
	for _, extra := range []string{`,"package":""`, `,"detail":""`, `,"replacement":null`} {
		data := strings.Replace(bindingFixture, `"kind":"go"`, `"kind":"go"`+extra, 1)
		if b, err := ParseBinding([]byte(data)); err == nil || b != nil {
			t.Errorf("binding hid disallowed input: %s", data)
		}
	}
}

func TestCanonicalGoVersions(t *testing.T) {
	for _, version := range []string{"v1.2", "v1.2.0+metadata"} {
		data := strings.Replace(reportFixture, "v1.2.0", version, 1)
		if r, err := ParseImportReport([]byte(data)); err == nil || r != nil {
			t.Errorf("noncanonical selection accepted: %s", version)
		}
	}
}

func TestPythonReportAndBinding(t *testing.T) {
	data := strings.Replace(reportFixture, `"scope":{"language":"go","goos":"linux","goarch":"amd64","tags":[],"cgo":false,"tests":true}`, `"scope":{"language":"python","interpreter":"3.14.0","platform":"linux","tests":true}`, 1)
	data = strings.ReplaceAll(data, "example.org/shop", "shop")
	data = strings.ReplaceAll(data, "example.org/stock/api", "stock.api")
	data = strings.Replace(data, `"kind":"go","module":"example.org/stock","version":"v1.2.0"`, `"kind":"python","package":"stock","detail":"exact"`, 1)
	if r, err := ParseImportReport([]byte(data)); err != nil || r == nil {
		t.Fatalf("Python report: %v", err)
	}
	binding := strings.Replace(bindingFixture, `"kind":"go","module":"example.org/stock","version":"v1.2.0"`, `"kind":"python","package":"stock","detail":"exact"`, 1)
	if b, err := ParseBinding([]byte(binding)); err != nil || b == nil {
		t.Fatalf("Python binding: %v", err)
	}
	binding = strings.Replace(binding, "exact", "collapsed", 1)
	if _, err := ParseBinding([]byte(binding)); err == nil {
		t.Fatal("collapsed binding accepted")
	}
}

func TestBuildScopeOutput(t *testing.T) {
	for _, scope := range []BuildScope{{Language: "go", GOOS: "linux", GOARCH: "amd64"}, {Language: Python, Interpreter: "3.14.0", Platform: "linux"}} {
		raw, err := json.Marshal(scope)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatal(err)
		}
		if scope.Language == "go" {
			if _, ok := fields["tags"]; !ok {
				t.Fatal("Go tags omitted")
			}
		} else if _, ok := fields["tags"]; ok {
			t.Fatal("Python scope acquired Go fields")
		}
	}
}

func TestStrictReportKeysAndUnknownFields(t *testing.T) {
	for _, data := range []string{
		strings.Replace(reportFixture, `"unit":"shop"`, `"unit":"shop","\u0075nit":"stock"`, 1),
		strings.Replace(reportFixture, `"unit":"shop"`, `"unit":"shop","hidden":1`, 1),
		strings.Replace(reportFixture, "main.go", `C:/host/private`, 1),
		strings.Replace(reportFixture, "main.go", `main\u001b.go`, 1),
		strings.Replace(reportFixture, `"producer":{`, `"producer":{"name":"other",`, 1),
	} {
		if r, err := ParseImportReport([]byte(data)); err == nil || r != nil {
			t.Errorf("unsafe evidence accepted: %.100q", data)
		}
	}
}
