package code

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSymbolSelection(t *testing.T) {
	dir, roots := semanticFixture(t)
	for _, tc := range []struct {
		name, kind, receiver string
		want                 error
	}{
		{"F", "func", "", nil}, {"private", "func", "", nil}, {"V", "var", "", nil},
		{"C", "const", "", nil}, {"T", "type", "", nil}, {"Alias", "type", "", nil},
		{"T.M", "method", "T", nil}, {"T.P", "method", "T", nil}, {"T.init", "method", "T", nil},
		{"I.M", "interface-method", "I", nil},
		{"E.M", "", "", ErrInspectionNoMatch}, {"Alias.M", "", "", ErrInspectionNoMatch},
		{"J.M", "", "", ErrInspectionNoMatch}, {"K.M", "", "", ErrInspectionNoMatch},
		{"T.Field", "", "", ErrInspectionNoMatch}, {"Missing", "", "", ErrInspectionNoMatch},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m."+tc.name, true), graphLoader(roots))
			if !errors.Is(err, tc.want) {
				t.Fatalf("selection=%+v %v", r, err)
			}
			if err != nil {
				return
			}
			d := r.Results[0].Declaration
			receiver := ""
			if d.Receiver != nil {
				receiver = *d.Receiver
			}
			if len(r.Results) != 1 || d.Kind != tc.kind || receiver != tc.receiver || d.Site == nil || d.Site.File != "p.go" {
				t.Fatalf("declaration=%+v", d)
			}
		})
	}
}

func TestSymbolVariants(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":           "module example.com/m\n\ngo 1.27.0\n",
		"p.go":             "package m\nfunc F(){}\nfunc Use(){ F() }\n",
		"p_test.go":        "package m\nfunc LocalUse(){ F() }\n",
		"external_test.go": "package m_test\nimport (m \"example.com/m\"; \"example.com/m/helper\")\nfunc Other(){ m.F(); helper.Use() }\n",
		"helper/h.go":      "package helper\nimport m \"example.com/m\"\nfunc Use(){ m.F() }\n",
	})
	r, err := InspectSymbol(t.Context(), dir, true, selected(t, "example.com/m.F", true))
	if err != nil || len(r.Results) != 2 {
		t.Fatalf("variants=%+v %v", r, err)
	}
	production := InspectionIdentity{Path: "example.com/m", Variant: "production"}
	internal := InspectionIdentity{Path: "example.com/m", Variant: "internal", ForTest: new("example.com/m")}
	external := InspectionIdentity{Path: "example.com/m_test", Variant: "external", ForTest: new("example.com/m")}
	helper := InspectionIdentity{Path: "example.com/m/helper", Variant: "production"}
	recompiled := InspectionIdentity{Path: "example.com/m/helper", Variant: "recompiled", ForTest: new("example.com/m")}
	ref := func(identity InspectionIdentity, file string, line, column int, from string) InspectionReference {
		return InspectionReference{
			Package: identity, Site: InspectionSite{File: file, Line: line, Column: column}, Use: "call",
			From: InspectionFrom{Kind: "func", Name: new(from), Line: new(line), Column: new(6)},
		}
	}
	for i, tc := range []struct {
		identity InspectionIdentity
		refs     []InspectionReference
	}{
		{internal, []InspectionReference{
			ref(internal, "p.go", 3, 13, "Use"),
			ref(internal, "p_test.go", 2, 18, "LocalUse"),
			ref(recompiled, "helper/h.go", 3, 15, "Use"),
			ref(external, "external_test.go", 3, 17, "Other"),
		}},
		{production, []InspectionReference{
			ref(production, "p.go", 3, 13, "Use"),
			ref(helper, "helper/h.go", 3, 15, "Use"),
		}},
	} {
		want := InspectionSymbolResult{
			Declaration: InspectionDeclaration{Package: tc.identity, Kind: "func", Name: "F", Site: &InspectionSite{File: "p.go", Line: 2, Column: 6}},
			References:  tc.refs,
		}
		if diff := cmp.Diff(want, r.Results[i]); diff != "" {
			t.Errorf("variant %s: %s", tc.identity.Variant, diff)
		}
	}
}

func TestSymbolAmbiguity(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.27.0\nrequire example.com/m.T v0.0.0\nreplace example.com/m.T => ./dotted\n",
		"p.go":          "package m\nimport _ \"example.com/m.T\"\ntype T struct{}\nfunc (T) M(){}\n",
		"dotted/go.mod": "module example.com/m.T\n\ngo 1.27.0\n",
		"dotted/p.go":   "package dotted\nfunc M(){}\nfunc Unique(){}\n",
	})
	for _, tc := range []struct {
		name string
		want error
	}{
		{"example.com/m.T.M", ErrInspectionAmbiguous}, {"example.com/m.T.Unique", nil},
	} {
		r, err := InspectSymbol(t.Context(), dir, false, selected(t, tc.name, true))
		if !errors.Is(err, tc.want) {
			t.Fatalf("dotted selection=%+v %v", r, err)
		}
	}
}
