package code

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

func TestSystemBindingIsolation(t *testing.T) {
	for _, invalid := range []string{"duplicate", "unknown provider"} {
		t.Run(invalid, func(t *testing.T) {
			s, r, e, b := systemInputs()
			s.Units = append(s.Units, model.Unit{ID: "third", Repo: "team/third", Language: "go", Root: "example.org/third"})
			s.Interfaces = append(s.Interfaces, model.Interface{Owner: "shop", ID: "read", Imports: []string{"example.org/shop/api"}})
			s.Permissions = append(s.Permissions, model.Grant{Consumer: "third", Provider: "shop", Interface: "read"})
			e["third"] = strings.Repeat("c", 40)
			forward := model.Resolution{Kind: "go", Module: "example.org/third", Version: "v1.0.0", Revision: e["third"]}
			reverse := model.Resolution{Kind: "go", Module: "example.org/shop", Version: "v1.0.0", Revision: e["shop"]}
			r[0].Imports = append(r[0].Imports, model.ImportEvidence{Source: "example.org/shop", Target: "example.org/third/private", Site: model.Site{Path: "main.go", Line: 9, Column: 1}, Resolution: forward})
			third := r[1]
			third.Unit, third.Revision = "third", e["third"]
			third.Imports = []model.ImportEvidence{{Source: "example.org/third", Target: "example.org/shop/api", Site: model.Site{Path: "third.go", Line: 2, Column: 1}, Resolution: reverse}}
			r = append(r, third)
			bad := b[0]
			if invalid == "unknown provider" {
				bad.Provider = "absent"
			}
			b = append(b, bad, model.Binding{Consumer: "shop", Provider: "third", Resolution: forward}, model.Binding{Consumer: "third", Provider: "shop", Resolution: reverse})
			got := CheckSystem(t.Context(), s, r, e, b)
			assertSystemGap(t, got, "invalid-binding")
			assertIndependentSystemDecisions(t, got)
			if invalid == "duplicate" && slices.ContainsFunc(got.Imports, func(im Observation) bool { return im.Consumer == "shop" && im.Provider == "stock" }) {
				t.Fatal("duplicate binding authorized", got)
			}
		})
	}
}

func assertIndependentSystemDecisions(t *testing.T, got SystemResult) {
	t.Helper()
	if len(got.Findings) != 1 || got.Findings[0].Rule != "private-import" || got.Findings[0].Observation.Provider != "third" {
		t.Fatalf("independent denial lost: %+v", got)
	}
	if !slices.ContainsFunc(got.Imports, func(im Observation) bool {
		return im.Consumer == "third" && im.Provider == "shop" && im.Decision == "allow"
	}) {
		t.Fatal("reverse decision lost", got)
	}
}

func TestSystemLocalReplacementIdentity(t *testing.T) {
	for _, local := range []string{"shop", "unknown"} {
		t.Run(local, func(t *testing.T) {
			s, r, e, b := systemInputs()
			rep := &model.Replacement{Local: local}
			r[0].Imports[0].Resolution.Replacement = rep
			b[0].Resolution.Replacement = rep
			got := CheckSystem(t.Context(), s, r, e, b)
			assertSystemGap(t, got, "unresolved-provider")
			if len(got.Imports) != 0 {
				t.Fatal("wrong build input authorized", got)
			}
		})
	}
}

func TestSystemMissingExpectation(t *testing.T) {
	s, r, e, b := systemInputs()
	delete(e, "stock")
	got := CheckSystem(t.Context(), s, r, e, b)
	assertSystemGap(t, got, "missing-expectation")
	if slices.ContainsFunc(got.Gaps, func(g Gap) bool { return g.Rule == "revision-mismatch" }) {
		t.Fatal("revision advice without expectation", got.Gaps)
	}
}

func TestSystemResultLimitLinearTail(t *testing.T) {
	s, r, e, b := systemInputs()
	im := r[0].Imports[0]
	r[0].Imports = nil
	for i := range 997 {
		im.Site.Line = i + 1
		r[0].Imports = append(r[0].Imports, im)
	}
	standard := im
	standard.Target, standard.Resolution = "fmt", model.Resolution{Kind: "standard"}
	same := im
	same.Target, same.Resolution = "example.org/shop/util", model.Resolution{Kind: "go", Module: "example.org/shop", Version: "local", Revision: e["shop"]}
	r[0].Imports = append(r[0].Imports, slices.Repeat([]model.ImportEvidence{standard, same, im}, 10000)...)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got SystemResult
	allocations := testing.AllocsPerRun(1, func() { got = CheckSystem(ctx, s, r, e, b) })
	if !got.OK() || len(got.Imports) != 997 {
		t.Fatalf("exact limit rejected: imports=%d gaps=%v", len(got.Imports), got.Gaps)
	}
	t.Logf("comparison allocations with 30000 tail imports: %.0f", allocations)
	if allocations > 1000000 {
		t.Fatalf("tail caused %.0f allocations", allocations)
	}
	im.Site.Line = 998
	r[0].Imports = append(r[0].Imports, im)
	got = CheckSystem(t.Context(), s, r, e, b)
	if got.OK() || len(got.Reports)+len(got.Imports)+len(got.Services)+len(got.Findings)+len(got.Gaps) != model.ResultLimit {
		t.Fatal("overflow not bounded", got.Gaps)
	}
	assertSystemGap(t, got, "resource-limit")
}

func TestSystemOverflowGapLast(t *testing.T) {
	s, r, e, _ := systemInputs()
	im := r[0].Imports[0]
	im.Resolution = model.Resolution{Kind: "unknown"}
	r[0].Imports = nil
	for i := range 998 {
		im.Site.Line = i + 1
		r[0].Imports = append(r[0].Imports, im)
	}
	got := CheckSystem(t.Context(), s, r, e, nil)
	for range 2 {
		if len(got.Reports)+len(got.Imports)+len(got.Services)+len(got.Findings)+len(got.Gaps) != model.ResultLimit || got.Gaps[len(got.Gaps)-1].Rule != "resource-limit" {
			t.Fatal("overflow gap is not entry 1000", got.Gaps[len(got.Gaps)-1])
		}
		got.Normalize()
	}
}
