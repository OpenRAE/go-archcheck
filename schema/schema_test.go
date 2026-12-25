package schema

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/google/go-cmp/cmp"
)

// validDocument returns a small model that meets the schema.
func validDocument() map[string]any {
	return map[string]any{
		"version":          1,
		"module":           "example.com/shop",
		"system":           map[string]any{"id": "shop", "name": "Shop", "description": "Sells things."},
		"people":           []any{},
		"external_systems": []any{},
		"relationships":    []any{},
		"containers": []any{
			map[string]any{"id": "server", "name": "Server", "technology": "Go", "description": "Serves the shop."},
		},
		"layers": []any{
			map[string]any{"id": "core", "directory": "internal/core", "description": "Rules.", "uses": []any{}, "external": []any{}},
		},
		"components":   []any{},
		"test_modules": []any{},
		"rules": []any{
			map[string]any{
				"id":             "no-panic",
				"description":    "No panics.",
				"scope":          map[string]any{"layers": []any{"core"}, "test_files": false},
				"forbid_symbols": []any{"panic", "os.Exit"},
				"fix":            "Return an error.",
			},
		},
	}
}

func TestValidateValid(t *testing.T) {
	violations, err := Validate(validDocument())
	if err != nil || len(violations) != 0 {
		t.Errorf("Validate() = %v, %v, want no violations", violations, err)
	}
}

func TestValidateViolations(t *testing.T) {
	doc := validDocument()
	doc["version"] = 3
	doc["extra"] = true
	doc["layers"] = []any{
		map[string]any{"id": "Core", "directory": "internal/core", "description": "Rules.", "uses": []any{}, "external": []any{}},
	}
	violations, err := Validate(doc)
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	var got []string
	for _, v := range violations {
		got = append(got, v.Location)
		if v.Message == "" {
			t.Errorf("violation at %q has no message", v.Location)
		}
	}
	if diff := cmp.Diff([]string{"", "/layers/0/id", "/version"}, got); diff != "" {
		t.Errorf("violation locations (-want +got):\n%s", diff)
	}
}

func TestValidateMissingAndUnknown(t *testing.T) {
	violations, err := Validate(map[string]any{"version": 1, "unknown": true})
	if err != nil || len(violations) == 0 {
		t.Fatalf("Validate() = %v, %v, want violations", violations, err)
	}
	var messages []string
	for _, v := range violations {
		messages = append(messages, v.Message)
	}
	joined := strings.Join(messages, "\n")
	for _, want := range []string{"missing properties", "unknown"} {
		if !strings.Contains(joined, want) {
			t.Errorf("violation messages = %q, want one that contains %q", joined, want)
		}
	}
}

// versionTwoDocument returns a version 2 model with each prohibition.
func versionTwoDocument() (doc, rule map[string]any) {
	doc = validDocument()
	doc["version"] = 2
	rule = map[string]any{
		"id":               "no-store",
		"description":      "No store.",
		"scope":            map[string]any{"layers": []any{"core"}, "test_files": false},
		"forbid_reachable": []any{"example.com/shop/internal/store/..."},
		"forbid_methods":   []any{map[string]any{"package": "example.com/api", "receiver": "Client", "method": "Delete"}},
		"fix":              "Use the public operation.",
	}
	doc["rules"] = []any{rule}
	return doc, rule
}

func TestValidateModelVersions(t *testing.T) {
	two, _ := versionTwoDocument()
	for _, doc := range []any{validDocument(), two} {
		if violations, err := Validate(doc); err != nil || len(violations) != 0 {
			t.Errorf("Validate(%v) = %v, %v, want no violations", doc, violations, err)
		}
	}
	for _, version := range []any{nil, 0, 3, "1", "2", 2.5, true, []any{2}} {
		doc := validDocument()
		doc["version"] = version
		violations, err := Validate(doc)
		want := []Violation{{Location: "/version", Message: "value must be the integer 1 or 2"}}
		if diff := cmp.Diff(want, violations); err != nil || diff != "" {
			t.Errorf("Validate() of version %v: error = %v, violations (-want +got):\n%s", version, err, diff)
		}
	}
	for _, doc := range []any{nil, "version: 2", []any{}, map[string]any{}} {
		if violations, err := Validate(doc); err != nil || len(violations) == 0 {
			t.Errorf("Validate(%v) = %v, %v, want violations", doc, violations, err)
		}
	}
}

func TestValidateVersionTwoRules(t *testing.T) {
	const reachable, methods = "forbid_reachable", "forbid_methods"
	method := map[string]any{"package": "example.com/api", "receiver": "Client", "method": "Delete"}
	for name, tc := range map[string]struct {
		change   func(rule map[string]any)
		location string
	}{
		"one new prohibition":   {func(r map[string]any) { delete(r, methods) }, ""},
		"other new prohibition": {func(r map[string]any) { delete(r, reachable) }, ""},
		"old prohibitions":      {func(r map[string]any) { r["forbid_symbols"], r["forbid_imports"] = []any{"panic"}, []any{"os"} }, ""},
		"no prohibition":        {func(r map[string]any) { delete(r, reachable); delete(r, methods) }, "/rules/0"},
		"unknown field":         {func(r map[string]any) { r["forbid_calls"] = []any{"x"} }, "/rules/0"},
		"no pattern":            {func(r map[string]any) { r[reachable] = []any{} }, "/rules/0/forbid_reachable"},
		"pattern twice":         {func(r map[string]any) { r[reachable] = []any{"a.b/c", "a.b/c"} }, "/rules/0/forbid_reachable"},
		"pattern type":          {func(r map[string]any) { r[reachable] = []any{1} }, "/rules/0/forbid_reachable/0"},
		"pattern space":         {func(r map[string]any) { r[reachable] = []any{"a b"} }, "/rules/0/forbid_reachable/0"},
		"no method":             {func(r map[string]any) { r[methods] = []any{} }, "/rules/0/forbid_methods"},
		"method twice":          {func(r map[string]any) { r[methods] = []any{method, method} }, "/rules/0/forbid_methods"},
		"method text":           {func(r map[string]any) { r[methods] = []any{"example.com/api.Client.Delete"} }, "/rules/0/forbid_methods/0"},
		"method part missing":   {func(r map[string]any) { r[methods] = []any{map[string]any{"package": "a.b/c", "method": "M"}} }, "/rules/0/forbid_methods/0"},
		"method part empty": {func(r map[string]any) {
			r[methods] = []any{map[string]any{"package": "a.b/c", "receiver": "", "method": "M"}}
		}, "/rules/0/forbid_methods/0/receiver"},
		"method part unknown": {func(r map[string]any) {
			r[methods] = []any{map[string]any{"package": "a.b/c", "receiver": "T", "method": "M", "pointer": true}}
		}, "/rules/0/forbid_methods/0"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, rule := versionTwoDocument()
			tc.change(rule)
			violations, err := Validate(doc)
			if err != nil {
				t.Fatal(err)
			}
			if (len(violations) == 0) != (tc.location == "") {
				t.Fatalf("Validate() = %v, want a violation at %q", violations, tc.location)
			}
			for _, v := range violations {
				if v.Location != tc.location {
					t.Errorf("violation = %+v, want it at %q", v, tc.location)
				}
			}
		})
	}
}

func TestValidateVersionOneRejectsVersionTwoFields(t *testing.T) {
	for _, field := range []string{"forbid_reachable", "forbid_methods"} {
		doc, rule := versionTwoDocument()
		doc["version"] = 1
		one := map[string]any{"id": rule["id"], "description": rule["description"], "scope": rule["scope"], "fix": rule["fix"], "forbid_symbols": []any{"panic"}, field: rule[field]}
		doc["rules"] = []any{one}
		violations, err := Validate(doc)
		if err != nil || len(violations) != 1 || violations[0].Location != "/rules/0" || !strings.Contains(violations[0].Message, field) {
			t.Errorf("Validate() of version 1 with %s = %v, %v, want one violation that names the field", field, violations, err)
		}
	}
}

// TestModelSchemasDifferOnlyInVersionTwoParts keeps the two independent
// schema files the same outside the parts that version 2 adds.
func TestModelSchemasDifferOnlyInVersionTwoParts(t *testing.T) {
	var one, two map[string]any
	for data, target := range map[*[]byte]*map[string]any{&modelSchema: &one, &modelV2Schema: &two} {
		if err := json.Unmarshal(*data, target); err != nil {
			t.Fatal(err)
		}
	}
	rule := schemaObject(t, two, "properties", "rules", "items")
	fields := schemaObject(t, rule, "properties")
	delete(fields, "forbid_reachable")
	delete(fields, "forbid_methods")
	alternatives, ok := rule["anyOf"].([]any)
	if !ok || len(alternatives) != 4 {
		t.Fatalf("anyOf = %v, want four alternatives", rule["anyOf"])
	}
	rule["anyOf"] = alternatives[:2]
	schemaObject(t, two, "properties", "version")["const"] = 1.0
	for _, key := range []string{"$id", "title", "description"} {
		if one[key] == two[key] {
			t.Errorf("%s = %v in both schemas, want different values", key, one[key])
		}
		delete(one, key)
		delete(two, key)
	}
	if diff := cmp.Diff(one, two); diff != "" {
		t.Errorf("the schemas differ outside the version 2 parts (-one +two):\n%s", diff)
	}
}

func schemaObject(t *testing.T, object map[string]any, keys ...string) map[string]any {
	t.Helper()
	for _, key := range keys {
		next, ok := object[key].(map[string]any)
		if !ok {
			t.Fatalf("the schema has no object %q", key)
		}
		object = next
	}
	return object
}

func TestValidateNotJSON(t *testing.T) {
	if _, err := Validate(map[string]any{"version": math.Inf(1)}); err == nil {
		t.Errorf("Validate() of an infinite number: error = nil, want an error")
	}
}

func TestCompileErrors(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON":       "{",
		"invalid schema": `{"type": 5}`,
	} {
		if _, err := compile([]byte(data)); err == nil {
			t.Errorf("compile(%s) error = nil, want an error", name)
		}
	}
}

func TestSystemSchemas(t *testing.T) {
	for name, validate := range map[string]func(any) ([]Violation, error){"system": ValidateSystem, "report": ValidateImportReport} {
		t.Run(name, func(t *testing.T) {
			for _, doc := range []any{map[string]any{}, map[string]any{"version": "2"}, map[string]any{"version": "1", "extra": true}} {
				v, err := validate(doc)
				if err != nil || len(v) == 0 {
					t.Fatalf("invalid document accepted: %v %v", v, err)
				}
			}
		})
	}
}

func TestSchemasDoNotLoadRemoteResources(t *testing.T) {
	if _, err := compile([]byte(`{"$ref":"file:///tmp/not-a-schema.json"}`)); err == nil || !strings.Contains(err.Error(), "external schema loading is disabled") {
		t.Fatalf("external loader enabled: %v", err)
	}
}

func TestEmbeddedSystemFixtures(t *testing.T) {
	for _, tc := range []struct {
		name     string
		validate func(any) ([]Violation, error)
	}{{"system.yaml", ValidateSystem}, {"consumer.json", ValidateImportReport}, {"provider.json", ValidateImportReport}, {"python.json", ValidateImportReport}} {
		data, err := os.ReadFile("../cmd/starchart/testdata/system/" + tc.name) // #nosec G304 -- The fixed fixture list is local test data.
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if v, err := tc.validate(doc); err != nil || len(v) > 0 {
			t.Fatalf("fixture %s: %v %v", tc.name, v, err)
		}
	}
	for _, doc := range []any{map[string]any{"kind": "standard"}, map[string]any{"kind": "go", "module": "example.org/a", "version": "local"}} {
		if v, err := ValidateResolution(doc); err != nil || len(v) > 0 {
			t.Fatalf("valid selection: %v %v", v, err)
		}
	}
	if v, err := ValidateResolution(map[string]any{"kind": "standard", "module": "example.org/a"}); err != nil || len(v) == 0 {
		t.Fatalf("closed selection: %v %v", v, err)
	}
}

func TestCachedSchemaCompilationFailure(t *testing.T) {
	if _, err := validateCached(nil, func() (*jsonschema.Schema, error) { return nil, errors.New("compile failed") }); err == nil {
		t.Fatal("compilation error lost")
	}
	if _, err := compileAt([]byte(`true`), "%"); err == nil {
		t.Fatal("invalid resource identifier accepted")
	}
}

// TestValidateConcurrent proves that calls that share the compiled schemas do
// not change the result of each other. The race detector checks the shared data.
func TestValidateConcurrent(t *testing.T) {
	two, _ := versionTwoDocument()
	three := validDocument()
	three["version"] = 3
	want := [][]Violation{nil, nil, {{Location: "/version", Message: "value must be the integer 1 or 2"}}}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for i := range 30 {
				doc := []any{validDocument(), two, three}[i%3]
				violations, err := Validate(doc)
				if diff := cmp.Diff(want[i%3], violations); err != nil || diff != "" {
					t.Errorf("Validate(%v): error = %v, violations (-want +got):\n%s", doc, err, diff)
				}
			}
		})
	}
	group.Wait()
}

// BenchmarkValidate compares the reuse of the compiled schema with a
// compilation for each call.
func BenchmarkValidate(b *testing.B) {
	for name, validate := range map[string]func(any) ([]Violation, error){
		"reuse": Validate,
		"compile": func(document any) ([]Violation, error) {
			return validateCached(document, func() (*jsonschema.Schema, error) { return compile(modelSchema) })
		},
	} {
		b.Run(name, func(b *testing.B) {
			doc := validDocument()
			b.ReportAllocs()
			for b.Loop() {
				if violations, err := validate(doc); err != nil || len(violations) != 0 {
					b.Fatalf("validate() = %v, %v, want no violations", violations, err)
				}
			}
		})
	}
}

func TestValidateModelParts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		validate func(string) ([]Violation, error)
		valid    string
		invalid  string
	}{
		{"layer directory", ValidateLayerDirectory, "internal/my-core", "internal/v2"},
		{"component package", ValidateComponentPackage, "example.com/m/v2/...", "example.com/m/a+b"},
	} {
		if v, err := tc.validate(tc.valid); err != nil || len(v) > 0 {
			t.Errorf("%s %q: %v %v", tc.name, tc.valid, v, err)
		}
		if v, err := tc.validate(tc.invalid); err != nil || len(v) != 1 {
			t.Errorf("%s %q: %v %v", tc.name, tc.invalid, v, err)
		}
	}
}
