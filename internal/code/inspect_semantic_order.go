package code

import (
	"cmp"
	"slices"
)

func finishSymbolInspection(r *SymbolInspection) {
	slices.Sort(r.Gaps)
	r.Gaps = slices.Compact(r.Gaps)
	for i := range r.Results {
		slices.SortFunc(r.Results[i].References, compareSemanticReference)
	}
	slices.SortFunc(r.Results, func(a, b InspectionSymbolResult) int { return compareSemanticDeclaration(a.Declaration, b.Declaration) })
}

func compareSemanticIdentity(a, b InspectionIdentity) int {
	return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Variant, b.Variant), compareNullable(a.ForTest, b.ForTest))
}

func compareSemanticSite(a, b *InspectionSite) int {
	if a == nil {
		if b == nil {
			return 0
		}
		return -1
	}
	if b == nil {
		return 1
	}
	return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
}

func compareSemanticDeclaration(a, b InspectionDeclaration) int {
	return cmp.Or(compareSemanticIdentity(a.Package, b.Package), cmp.Compare(a.Kind, b.Kind), compareNullable(a.Receiver, b.Receiver), cmp.Compare(a.Name, b.Name), compareSemanticSite(a.Site, b.Site))
}

func compareSemanticReference(a, b InspectionReference) int {
	return cmp.Or(compareSemanticIdentity(a.Package, b.Package), compareSemanticSite(&a.Site, &b.Site), cmp.Compare(a.Use, b.Use), cmp.Compare(a.From.Kind, b.From.Kind), compareNullable(a.From.Receiver, b.From.Receiver), compareNullable(a.From.Name, b.From.Name), compareNullable(a.From.Line, b.From.Line), compareNullable(a.From.Column, b.From.Column))
}
