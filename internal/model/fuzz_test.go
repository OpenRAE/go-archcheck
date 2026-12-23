package model

import (
	"strings"
	"testing"
)

// FuzzParse checks that Parse never panics, and that it returns exactly one
// of a model, schema findings or an error. A model then passes Validate and
// Structure without a panic.
func FuzzParse(f *testing.F) {
	for _, seed := range []string{validYAML, versionTwoYAML(), "version: 2\n", "", "version: 1\n", "---\n---\n", "version: .inf\n", "[1, 2]\n"} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		m, findings, err := Parse(data, "model.yaml")
		switch {
		case err != nil:
			if m != nil || findings != nil {
				t.Fatalf("Parse() = %v, %v with error %v, want only the error", m, findings, err)
			}
		case m == nil:
			if len(findings) == 0 {
				t.Fatal("Parse() returned no model, no findings and no error")
			}
		default:
			if len(findings) != 0 {
				t.Fatalf("Parse() returned a model with findings %v", findings)
			}
			_ = Validate(m, "model.yaml")
			_ = m.Structure()
		}
	})
}

func FuzzParseSystem(f *testing.F) {
	for _, n := range []int{ModelLimit, ModelLimit + 1} {
		f.Add([]byte(systemFixture + strings.Repeat(" ", n-len(systemFixture))))
	}
	f.Add([]byte(systemFixture))
	f.Add([]byte("version: &v '1'\nunits: *v\n"))
	f.Add([]byte("{\"version\":\"1\",\"version\":\"1\"}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		m, err := ParseSystem(data)
		if err != nil && m != nil {
			t.Fatal("invalid policy returned a usable model")
		}
	})
}
func FuzzParseImportReport(f *testing.F) {
	for _, n := range []int{ReportLimit, ReportLimit + 1} {
		f.Add([]byte(reportFixture + strings.Repeat(" ", n-len(reportFixture))))
	}
	f.Add([]byte(reportFixture))
	f.Add([]byte("{\"unit\":\"a\",\"\\u0075nit\":\"b\"}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		r, err := ParseImportReport(data)
		if err != nil && r != nil {
			t.Fatal("invalid report returned usable evidence")
		}
	})
}
func FuzzParseBinding(f *testing.F) {
	for _, n := range []int{BindingLimit, BindingLimit + 1} {
		f.Add([]byte(bindingFixture + strings.Repeat(" ", n-len(bindingFixture))))
	}
	f.Add([]byte(bindingFixture))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, data []byte) {
		b, err := ParseBinding(data)
		if err != nil && b != nil {
			t.Fatal("invalid binding returned usable evidence")
		}
	})
}
