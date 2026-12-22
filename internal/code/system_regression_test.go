package code

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/autarchy-ai/starchart/internal/model"
)

func TestRegressionSystemBindingIsolation(t *testing.T) {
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

func TestRegressionSystemLocalReplacementIdentity(t *testing.T) {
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

func TestRegressionSystemMissingExpectation(t *testing.T) {
	s, r, e, b := systemInputs()
	delete(e, "stock")
	got := CheckSystem(t.Context(), s, r, e, b)
	assertSystemGap(t, got, "missing-expectation")
	if slices.ContainsFunc(got.Gaps, func(g Gap) bool { return g.Rule == "revision-mismatch" }) {
		t.Fatal("revision advice without expectation", got.Gaps)
	}
}

func TestRegressionSystemResultLimitLinearTail(t *testing.T) {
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

func TestRegressionSystemOverflowGapLast(t *testing.T) {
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
