package code

import (
	"context"
	"encoding/json/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/model"
)

func systemInputs() (*model.System, []model.ImportReport, map[string]string, []model.Binding) {
	a, b := strings.Repeat("a", 40), strings.Repeat("b", 40)
	s := &model.System{Version: "1", Units: []model.Unit{{ID: "shop", Repo: "team/shop", Language: "go", Root: "example.org/shop"}, {ID: "stock", Repo: "team/stock", Language: "go", Root: "example.org/stock"}}, Interfaces: []model.Interface{{Owner: "stock", ID: "read", Imports: []string{"example.org/stock/api"}}, {Owner: "stock", ID: "http", Service: "contracts/stock/v1"}}, Permissions: []model.Grant{{Consumer: "shop", Provider: "stock", Interface: "read"}}, Services: []model.Grant{{Consumer: "shop", Provider: "stock", Interface: "http"}}}
	resolution := model.Resolution{Kind: "go", Module: "example.org/stock", Version: "v1.2.0", Revision: b}
	scope := model.BuildScope{Language: "go", GOOS: "linux", GOARCH: "amd64", Tags: []string{}, Tests: true}
	reports := []model.ImportReport{{Version: "1", Unit: "shop", Revision: a, Scope: scope, Coverage: model.Coverage{Status: "complete", Gaps: []string{}}, Imports: []model.ImportEvidence{{Source: "example.org/shop", Target: "example.org/stock/api", Site: model.Site{Path: "main.go", Line: 8, Column: 2}, Resolution: resolution}}}, {Version: "1", Unit: "stock", Revision: b, Scope: scope, Coverage: model.Coverage{Status: "complete", Gaps: []string{}}, Imports: []model.ImportEvidence{}}}
	return s, reports, map[string]string{"shop": a, "stock": b}, []model.Binding{{Consumer: "shop", Provider: "stock", Resolution: resolution}}
}

func TestSystemPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, rule string
		change     func(*model.System, []model.ImportReport)
	}{
		{"allow", "", func(*model.System, []model.ImportReport) {}},
		{"private", "private-import", func(_ *model.System, r []model.ImportReport) { r[0].Imports[0].Target = "example.org/stock/private" }},
		{"missing grant", "missing-permission", func(s *model.System, _ []model.ImportReport) { s.Permissions = nil }},
		{"service grants no imports", "missing-permission", func(s *model.System, _ []model.ImportReport) { s.Permissions = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, e, b := systemInputs()
			tc.change(s, r)
			got := CheckSystem(t.Context(), s, r, e, b)
			if len(got.Gaps) != 0 || len(got.Imports) != 1 || len(got.Services) != 1 {
				t.Fatalf("unexpected result: %+v", got)
			}
			if tc.rule == "" {
				if !got.OK() || got.Imports[0].Decision != "allow" {
					t.Fatal(got)
				}
			} else if got.OK() || len(got.Findings) != 1 || got.Findings[0].Rule != tc.rule || got.Findings[0].Observation.Site.Line != 8 || got.Findings[0].Observation.ProviderRevision != e["stock"] {
				t.Fatalf("denial lost evidence: %+v", got)
			}
		})
	}
}

func TestSystemEvidenceGaps(t *testing.T) {
	for _, tc := range []struct {
		name, rule string
		change     func(*model.System, *[]model.ImportReport, map[string]string, *[]model.Binding)
	}{
		{"missing report", "missing-report", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) { *r = (*r)[:1] }},
		{"missing expectation", "missing-expectation", func(_ *model.System, _ *[]model.ImportReport, e map[string]string, _ *[]model.Binding) {
			delete(e, "stock")
		}},
		{"revision", "revision-mismatch", func(_ *model.System, _ *[]model.ImportReport, e map[string]string, _ *[]model.Binding) {
			e["stock"] = strings.Repeat("c", 40)
		}},
		{"duplicate", "duplicate-input", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			*r = append(*r, (*r)[0])
		}},
		{"unknown", "unknown-unit", func(_ *model.System, _ *[]model.ImportReport, e map[string]string, _ *[]model.Binding) {
			e["absent"] = e["shop"]
		}},
		{"incomplete", "incomplete-coverage", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Coverage.Status = "incomplete"
		}},
		{"missing binding", "missing-binding", func(_ *model.System, _ *[]model.ImportReport, _ map[string]string, b *[]model.Binding) { *b = nil }},
		{"stale binding", "invalid-binding", func(_ *model.System, _ *[]model.ImportReport, _ map[string]string, b *[]model.Binding) {
			(*b)[0].Resolution.Version = "v1.3.0"
		}},
		{"duplicate binding", "invalid-binding", func(_ *model.System, _ *[]model.ImportReport, _ map[string]string, b *[]model.Binding) {
			*b = append(*b, (*b)[0])
		}},
		{"missing provider revision", "unresolved-provider", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Imports[0].Resolution.Revision = ""
		}},
		{"unknown resolution", "unresolved-provider", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Imports[0].Resolution = model.Resolution{Kind: "unknown"}
		}},
		{"wrong source", "invalid-report", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Imports[0].Source = "example.org/stock"
		}},
		{"wrong module", "unresolved-provider", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Imports[0].Resolution.Module = "example.org"
		}},
		{"replacement other unit", "unresolved-provider", func(_ *model.System, r *[]model.ImportReport, _ map[string]string, _ *[]model.Binding) {
			(*r)[0].Imports[0].Resolution.Replacement = &model.Replacement{Module: "example.org/shop", Version: "v1.0.0"}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, e, b := systemInputs()
			tc.change(s, &r, e, &b)
			got := CheckSystem(t.Context(), s, r, e, b)
			if got.OK() {
				t.Fatal("gap produced success")
			}
			for _, g := range got.Gaps {
				if g.Rule == tc.rule {
					return
				}
			}
			t.Fatalf("missing %s: %+v", tc.rule, got.Gaps)
		})
	}
}

func TestSystemEmptyCancellationAndLimit(t *testing.T) {
	s, r, e, _ := systemInputs()
	r[0].Imports = nil
	if got := CheckSystem(t.Context(), s, r, e, nil); !got.OK() {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := CheckSystem(ctx, s, r, e, nil); got.OK() {
		t.Fatal("canceled success")
	}
	s, r, e, b := systemInputs()
	im := r[0].Imports[0]
	for i := 1; i < 1100; i++ {
		im.Site.Line = i + 8
		r[0].Imports = append(r[0].Imports, im)
	}
	got := CheckSystem(t.Context(), s, r, e, b)
	if got.OK() || len(got.Reports)+len(got.Imports)+len(got.Services)+len(got.Findings)+len(got.Gaps) > 1000 {
		t.Fatal("overflow not bounded")
	}
	if got.Gaps[len(got.Gaps)-1].Rule != "resource-limit" {
		t.Fatal(got.Gaps)
	}
	a, _ := json.Marshal(got)
	again, _ := json.Marshal(CheckSystem(t.Context(), s, r, e, b))
	if string(a) != string(again) {
		t.Fatal("unstable output")
	}
}

func TestSystemNativeResolution(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*model.System, []model.ImportReport, []model.Binding)
		rule   string
	}{
		{"same unit", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Target = "example.org/shop/util"
			r[0].Imports[0].Resolution = model.Resolution{Kind: "go", Module: "example.org/shop", Version: "local", Revision: r[0].Revision}
		}, ""},
		{"same unit stale", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Target = "example.org/shop/util"
			r[0].Imports[0].Resolution = model.Resolution{Kind: "go", Module: "example.org/shop", Version: "local", Revision: r[1].Revision}
		}, "revision-mismatch"},
		{"external", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Target = "example.org/external/api"
			r[0].Imports[0].Resolution = model.Resolution{Kind: "go", Module: "example.org/external", Version: "v1.0.0"}
		}, ""},
		{"external local replacement", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Target = "example.org/external/api"
			r[0].Imports[0].Resolution = model.Resolution{Kind: "go", Module: "example.org/external", Version: "v1.0.0", Replacement: &model.Replacement{Local: "external"}}
		}, "unresolved-provider"},
		{"standard", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Target = "fmt"
			r[0].Imports[0].Resolution = model.Resolution{Kind: "standard"}
		}, ""},
		{"false standard", func(_ *model.System, r []model.ImportReport, _ []model.Binding) {
			r[0].Imports[0].Resolution = model.Resolution{Kind: "standard"}
		}, "unresolved-provider"},
		{"nested wrong selection", func(s *model.System, r []model.ImportReport, _ []model.Binding) {
			s.Units[1].Root = "example.org/shop/nested"
			s.Interfaces[0].Imports = []string{"example.org/shop/nested/api"}
			r[0].Imports[0].Target = "example.org/shop/nested/api"
			r[0].Imports[0].Resolution.Module = "example.org/shop"
		}, "unresolved-provider"},
		{"local replacement", func(_ *model.System, r []model.ImportReport, b []model.Binding) {
			rep := &model.Replacement{Local: "stock"}
			r[0].Imports[0].Resolution.Replacement = rep
			b[0].Resolution.Replacement = rep
		}, ""},
		{"remote replacement", func(_ *model.System, r []model.ImportReport, b []model.Binding) {
			rep := &model.Replacement{Module: "mirror.org/stock", Version: "v1.0.0"}
			r[0].Imports[0].Resolution.Replacement = rep
			b[0].Resolution.Replacement = rep
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, e, b := systemInputs()
			tc.change(s, r, b)
			if tc.name != "local replacement" && tc.name != "remote replacement" {
				b = nil
			}
			got := CheckSystem(t.Context(), s, r, e, b)
			assertSystemGap(t, got, tc.rule)
		})
	}
}

func TestSystemPython(t *testing.T) {
	s, r, e, b := systemInputs()
	for i := range s.Units {
		s.Units[i].Language = model.Python
		s.Units[i].Root = s.Units[i].ID
		r[i].Scope = model.BuildScope{Language: model.Python, Interpreter: "3.14.0", Platform: "linux"}
	}
	s.Interfaces[0].Imports = []string{"stock.api"}
	r[0].Imports[0].Source = "shop"
	r[0].Imports[0].Target = "stock.api"
	r[0].Imports[0].Resolution = model.Resolution{Kind: model.Python, Package: "stock", Detail: "exact", Revision: r[1].Revision}
	b[0].Resolution = r[0].Imports[0].Resolution
	if got := CheckSystem(t.Context(), s, r, e, b); !got.OK() || len(got.Imports) != 1 {
		t.Fatal(got)
	}
	r[0].Imports[0].Resolution.Detail = "collapsed"
	got := CheckSystem(t.Context(), s, r, e, b)
	for _, g := range got.Gaps {
		if g.Rule == "insufficient-detail" {
			return
		}
	}
	t.Fatal(got)
}

func TestSystemCollapsedPython(t *testing.T) {
	for _, tc := range []struct{ name, target, pkg, revision, rule string }{
		{"different unit", "team.stock", "team.stock", "", "insufficient-detail"},
		{"different unit submodule", "team.stock.api", "team.stock", "", "insufficient-detail"},
		{"parent of a unit", "team", "team", "", "insufficient-detail"},
		{"outside all units", "xml", "xml", "", ""},
		{"same unit", "team.shop", "team.shop", "", ""},
		{"same unit stale", "team.shop", "team.shop", strings.Repeat("c", 40), "revision-mismatch"},
		{"wrong package", "xml.etree", "json", "", "unresolved-provider"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, e, _ := systemInputs()
			for i := range s.Units {
				s.Units[i].Language = model.Python
				s.Units[i].Root = "team." + s.Units[i].ID
				r[i].Scope = model.BuildScope{Language: model.Python, Interpreter: "3.14.0", Platform: "linux"}
			}
			s.Interfaces[0].Imports = []string{"team.stock.api"}
			r[0].Imports[0].Source = "team.shop"
			r[0].Imports[0].Target = tc.target
			r[0].Imports[0].Resolution = model.Resolution{Kind: model.Python, Package: tc.pkg, Detail: "collapsed", Revision: tc.revision}
			got := CheckSystem(t.Context(), s, r, e, nil)
			assertSystemGap(t, got, tc.rule)
			if tc.rule == "insufficient-detail" && got.Gaps[0].Fix != "Supply a report with exact import targets for the provider." {
				t.Fatal(got.Gaps)
			}
		})
	}
}

func TestSystemExactResultLimitAndDeduplication(t *testing.T) {
	for _, duplicates := range []bool{false, true} {
		t.Run(strconv.FormatBool(duplicates), func(t *testing.T) {
			assertResultLimit(t, duplicates)
		})
	}
}

func assertSystemGap(t *testing.T, got SystemResult, rule string) {
	t.Helper()
	if rule == "" {
		if !got.OK() {
			t.Fatal(got)
		}
		return
	}
	for _, g := range got.Gaps {
		if g.Rule == rule {
			return
		}
	}
	t.Fatalf("missing %s: %+v", rule, got)
}

func assertResultLimit(t *testing.T, duplicates bool) {
	t.Helper()
	s, r, e, b := systemInputs()
	im := r[0].Imports[0]
	r[0].Imports = nil
	for i := range 997 {
		if !duplicates {
			im.Site.Line = i + 1
		}
		r[0].Imports = append(r[0].Imports, im)
	}
	if duplicates {
		for range 100 {
			r[0].Imports = append(r[0].Imports, im)
		}
	}
	got := CheckSystem(t.Context(), s, r, e, b)
	if !got.OK() {
		t.Fatalf("valid result count failed: %+v", got.Gaps)
	}
	want := 997
	if duplicates {
		want = 1
	}
	if len(got.Imports) != want {
		t.Fatalf("got %d observations, want %d", len(got.Imports), want)
	}
}
