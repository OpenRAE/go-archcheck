package code

import (
	"errors"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func TestSymbolAliasReceivers(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go": `package m
type T struct{}
type A = T
type AP = *T
func F() {}
func (A) M() { F() }
func (*A) P() { F() }
func (AP) Q() { F() }
func Use() {
 t := T{}
 t.M()
 t.P()
 t.Q()
 T.M(t)
 (*T).P(&t)
 (*T).Q(&t)
}
`,
	})
	roots, err := load(&packages.Config{Context: t.Context(), Dir: dir, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, "./...")
	if err != nil {
		t.Fatal(err)
	}
	identity := InspectionIdentity{Path: "example.com/m", Variant: "production"}
	from := InspectionFrom{Kind: "func", Name: new("Use"), Line: new(9), Column: new(6)}
	for _, tc := range []struct {
		name                               string
		line, column, callLine, callColumn int
	}{
		{"M", 6, 10, 11, 4},
		{"P", 7, 11, 12, 7},
		{"Q", 8, 11, 13, 7},
	} {
		t.Run("T."+tc.name, func(t *testing.T) {
			r := symbolUses(t, dir, roots, "example.com/m.T."+tc.name)
			want := []InspectionSymbolResult{{
				Declaration: InspectionDeclaration{
					Package: identity, Kind: "method", Receiver: new("T"), Name: tc.name,
					Site: &InspectionSite{File: "p.go", Line: tc.line, Column: tc.column},
				},
				References: []InspectionReference{
					{Package: identity, Site: InspectionSite{File: "p.go", Line: tc.callLine, Column: 4}, Use: "call", From: from},
					{Package: identity, Site: InspectionSite{File: "p.go", Line: tc.callLine + 3, Column: tc.callColumn}, Use: "call", From: from},
				},
			}}
			if diff := cmp.Diff(want, r.Results); diff != "" {
				t.Fatal(diff)
			}
		})
	}
	t.Run("from", func(t *testing.T) {
		r := symbolUses(t, dir, roots, "example.com/m.F")
		want := []InspectionReference{
			{Package: identity, Site: InspectionSite{File: "p.go", Line: 6, Column: 16}, Use: "call", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Line: new(6), Column: new(10)}},
			{Package: identity, Site: InspectionSite{File: "p.go", Line: 7, Column: 17}, Use: "call", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("P"), Line: new(7), Column: new(11)}},
			{Package: identity, Site: InspectionSite{File: "p.go", Line: 8, Column: 17}, Use: "call", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("Q"), Line: new(8), Column: new(11)}},
		}
		if diff := cmp.Diff(want, r.Results[0].References); diff != "" {
			t.Fatal(diff)
		}
	})
	for _, name := range []string{"A.M", "A.P", "AP.Q"} {
		t.Run(name, func(t *testing.T) {
			_, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m."+name, true), graphLoader(roots))
			if !errors.Is(err, ErrInspectionNoMatch) {
				t.Fatalf("alias selector %s = %v, want %v", name, err, ErrInspectionNoMatch)
			}
		})
	}
}
