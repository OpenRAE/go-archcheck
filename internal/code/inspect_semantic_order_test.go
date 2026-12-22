package code

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSemanticOrder(t *testing.T) {
	pkg := InspectionIdentity{Path: "example.com/m", Variant: "production", ForTest: new("example.com/m")}
	site := InspectionSite{File: "p.go", Line: 10, Column: 10}
	from := InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Line: new(10), Column: new(10)}
	// Each row lowers one key from the final row. Earlier keys take precedence.
	declarations := []InspectionDeclaration{
		{Package: InspectionIdentity{Path: "example.com/a", Variant: pkg.Variant, ForTest: pkg.ForTest}, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: "internal", ForTest: pkg.ForTest}, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: pkg.Variant}, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: pkg.Variant, ForTest: new("example.com/a")}, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
		{Package: pkg, Kind: "func", Receiver: new("T"), Name: "M", Site: &site},
		{Package: pkg, Kind: "method", Name: "M", Site: &site},
		{Package: pkg, Kind: "method", Receiver: new("A"), Name: "M", Site: &site},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "A", Site: &site},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M"},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M", Site: &InspectionSite{File: "a.go", Line: 10, Column: 10}},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M", Site: &InspectionSite{File: "p.go", Line: 2, Column: 10}},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M", Site: &InspectionSite{File: "p.go", Line: 10, Column: 2}},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
		{Package: pkg, Kind: "method", Receiver: new("T"), Name: "M", Site: &site},
	}
	references := []InspectionReference{
		{Package: InspectionIdentity{Path: "example.com/a", Variant: pkg.Variant, ForTest: pkg.ForTest}, Site: site, Use: "value", From: from},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: "internal", ForTest: pkg.ForTest}, Site: site, Use: "value", From: from},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: pkg.Variant}, Site: site, Use: "value", From: from},
		{Package: InspectionIdentity{Path: pkg.Path, Variant: pkg.Variant, ForTest: new("example.com/a")}, Site: site, Use: "value", From: from},
		{Package: pkg, Site: InspectionSite{File: "a.go", Line: 10, Column: 10}, Use: "value", From: from},
		{Package: pkg, Site: InspectionSite{File: "p.go", Line: 2, Column: 10}, Use: "value", From: from},
		{Package: pkg, Site: InspectionSite{File: "p.go", Line: 10, Column: 2}, Use: "value", From: from},
		{Package: pkg, Site: site, Use: "call", From: from},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "func", Receiver: new("T"), Name: new("M"), Line: new(10), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Name: new("M"), Line: new(10), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("A"), Name: new("M"), Line: new(10), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Line: new(10), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("A"), Line: new(10), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Line: new(2), Column: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Line: new(10)}},
		{Package: pkg, Site: site, Use: "value", From: InspectionFrom{Kind: "method", Receiver: new("T"), Name: new("M"), Line: new(10), Column: new(2)}},
		{Package: pkg, Site: site, Use: "value", From: from},
		{Package: pkg, Site: site, Use: "value", From: from},
	}
	want := SymbolInspection{Gaps: []string{"goVersion", "site", "types"}}
	got := SymbolInspection{Gaps: []string{"types", "site", "site", "goVersion"}}
	for _, d := range declarations {
		want.Results = append(want.Results, InspectionSymbolResult{Declaration: d, References: references})
		refs := slices.Clone(references)
		slices.Reverse(refs)
		got.Results = append(got.Results, InspectionSymbolResult{Declaration: d, References: refs})
	}
	slices.Reverse(got.Results)
	finishSymbolInspection(&got)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatalf("published order (-want +got):\n%s", diff)
	}
}
