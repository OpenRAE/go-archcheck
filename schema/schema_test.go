package schema

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strings"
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
	doc["version"] = 2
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
