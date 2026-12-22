package code

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/model"
)

func TestSystemImportBoundaryBeforeIndexing(t *testing.T) {
	for _, n := range []int{model.ImportLimit, model.ImportLimit + 1} {
		t.Run(stringLimit(n), func(t *testing.T) {
			s, r, e, _ := systemInputs()
			im := r[0].Imports[0]
			im.Target = "fmt"
			im.Resolution = model.Resolution{Kind: "standard"}
			for ri, size := range []int{n / 2, n - n/2} {
				im.Source = s.Units[ri].Root
				r[ri].Imports = slices.Repeat([]model.ImportEvidence{im}, size)
			}
			got := CheckSystem(t.Context(), s, r, e, nil)
			if n == model.ImportLimit {
				assertSystemGap(t, got, "")
				return
			}
			if len(got.Gaps) != 1 || got.Gaps[0].Rule != "resource-limit" || len(got.Reports) != 0 || len(got.Services) != 0 {
				t.Fatalf("expanded oversized input: reports=%d services=%d gaps=%v", len(got.Reports), len(got.Services), got.Gaps)
			}
		})
	}
}
func stringLimit(n int) string {
	if n == model.ImportLimit {
		return "exact"
	}
	return "overflow"
}

func TestSystemInitialGapLimit(t *testing.T) {
	s, r, e, b := systemInputs()
	gaps := make([]Gap, model.ResultLimit+1)
	for i := range gaps {
		gaps[i] = Gap{Rule: "invalid-report"}
	}
	got := CheckSystem(t.Context(), s, r, e, b, gaps...)
	if len(got.Reports) != 0 || len(got.Services) != 0 {
		t.Fatal("expanded inputs after gap overflow")
	}
	assertSystemGap(t, got, "resource-limit")
}

func TestSystemAdditionalDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, rule string
		change     func(*model.System, []model.ImportReport, []model.Binding)
	}{
		{"unused binding", "invalid-binding", func(_ *model.System, r []model.ImportReport, _ []model.Binding) { r[0].Imports = nil }},
		{"stale provider selection", "revision-mismatch", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Resolution.Revision = strings.Repeat("c", 40)
		}},
		{"conflicting replacement binding", "invalid-binding", func(_ *model.System, r []model.ImportReport, b []model.Binding) {
			r[0].Imports[0].Resolution.Replacement = &model.Replacement{Local: "stock"}
			b[0].Resolution.Replacement = &model.Replacement{Local: "other"}
		}},
		{"valid nested module", "", func(s *model.System, r []model.ImportReport, b []model.Binding) {
			s.Units[1].Root = "example.org/shop/nested"
			s.Interfaces[0].Imports = []string{"example.org/shop/nested/api"}
			r[0].Imports[0].Target = s.Interfaces[0].Imports[0]
			r[0].Imports[0].Resolution.Module = s.Units[1].Root
			b[0].Resolution = r[0].Imports[0].Resolution
		}},
		{"unit cycle", "", func(s *model.System, _ []model.ImportReport, _ []model.Binding) {
			s.Interfaces = append(s.Interfaces, model.Interface{Owner: "shop", ID: "read", Imports: []string{"example.org/shop"}})
			s.Permissions = append(s.Permissions, model.Grant{Consumer: "stock", Provider: "shop", Interface: "read"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, e, b := systemInputs()
			tc.change(s, r, b)
			assertSystemGap(t, CheckSystem(t.Context(), s, r, e, b), tc.rule)
		})
	}
}

func TestSystemIndependentEvidence(t *testing.T) {
	s, r, e, b := systemInputs()
	s.Units = append(s.Units, model.Unit{ID: "broken", Repo: "team/broken", Language: "go", Root: "example.org/broken"})
	e["broken"] = e["shop"]
	got := CheckSystem(t.Context(), s, r, e, b)
	assertSystemGap(t, got, "missing-report")
	if len(got.Imports) != 1 || got.Imports[0].Decision != "allow" {
		t.Fatal("independent comparison lost", got)
	}
}

func TestSystemPythonRootConsistency(t *testing.T) {
	s, r, e, b := systemInputs()
	for i := range s.Units {
		s.Units[i].Language = model.Python
		s.Units[i].Root = s.Units[i].ID
		r[i].Scope = model.BuildScope{Language: model.Python, Interpreter: "3.14.0", Platform: "linux"}
	}
	s.Interfaces[0].Imports = []string{"stock.api"}
	r[0].Imports[0].Source = "shop"
	r[0].Imports[0].Target = "stock.api"
	r[0].Imports[0].Resolution = model.Resolution{Kind: model.Python, Package: "stock.api", Detail: "exact", Revision: r[1].Revision}
	b[0].Resolution = r[0].Imports[0].Resolution
	assertSystemGap(t, CheckSystem(t.Context(), s, r, e, b), "unresolved-provider")
}

func TestSystemServiceLimitBeforeIndexing(t *testing.T) {
	s, r, e, _ := systemInputs()
	r[0].Imports = nil
	s.Services = nil
	for i := range model.ResultLimit {
		id := "service" + strconv.Itoa(i)
		s.Interfaces = append(s.Interfaces, model.Interface{Owner: "stock", ID: id, Service: "contracts/" + id})
		s.Services = append(s.Services, model.Grant{Consumer: "shop", Provider: "stock", Interface: id})
	}
	got := CheckSystem(t.Context(), s, r, e, nil)
	if len(got.Services) != 0 || len(got.Reports) != 0 || len(got.Gaps) != 1 || got.Gaps[0].Rule != "resource-limit" {
		t.Fatalf("service overflow expanded: services=%d reports=%d gaps=%v", len(got.Services), len(got.Reports), got.Gaps)
	}
}

func TestSystemIndexedOwnerSegments(t *testing.T) {
	s, r, e, b := systemInputs()
	s.Units = append(s.Units, model.Unit{ID: "nested", Repo: "team/nested", Language: "go", Root: "example.org/stock/nested"})
	// A similarly named external module must not belong to stock.
	r[0].Imports[0].Target = "example.org/stockish/api"
	r[0].Imports[0].Resolution = model.Resolution{Kind: "go", Module: "example.org/stockish", Version: "v1.0.0"}
	e["nested"] = e["stock"]
	extra := r[1]
	extra.Unit = "nested"
	r = append(r, extra)
	got := CheckSystem(t.Context(), s, r, e, nil)
	if !got.OK() || len(got.Imports) != 0 {
		t.Fatal(got)
	}
	// A source in the nested module cannot be attributed to its parent.
	r[0].Imports[0].Source = "example.org/stock/nested/source"
	got = CheckSystem(t.Context(), s, r, e, b)
	assertSystemGap(t, got, "invalid-report")
}

func TestSystemObservedUnitCycle(t *testing.T) {
	s, r, e, b := systemInputs()
	s.Interfaces = append(s.Interfaces, model.Interface{Owner: "shop", ID: "read", Imports: []string{"example.org/shop/api"}})
	s.Permissions = append(s.Permissions, model.Grant{Consumer: "stock", Provider: "shop", Interface: "read"})
	reverse := model.Resolution{Kind: "go", Module: "example.org/shop", Version: "v1.0.0", Revision: e["shop"]}
	r[1].Imports = []model.ImportEvidence{{Source: "example.org/stock", Target: "example.org/shop/api", Site: model.Site{Path: "stock.go", Line: 1, Column: 1}, Resolution: reverse}}
	b = append(b, model.Binding{Consumer: "stock", Provider: "shop", Resolution: reverse})
	got := CheckSystem(t.Context(), s, r, e, b)
	if !got.OK() || len(got.Imports) != 2 {
		t.Fatal(got)
	}
}

func TestSystemPythonAncestorResolution(t *testing.T) {
	s, r, e, _ := systemInputs()
	for i := range s.Units {
		s.Units[i].Language = model.Python
		s.Units[i].Root = "team." + s.Units[i].ID
		r[i].Scope = model.BuildScope{Language: model.Python, Interpreter: "3.14.0", Platform: "linux"}
	}
	s.Interfaces[0].Imports = []string{"team.stock.api"}
	r[0].Imports[0].Source = "team.shop"
	r[0].Imports[0].Target = "team.external"
	r[0].Imports[0].Resolution = model.Resolution{Kind: model.Python, Package: "team", Detail: "exact"}
	assertSystemGap(t, CheckSystem(t.Context(), s, r, e, nil), "unresolved-provider")
}
