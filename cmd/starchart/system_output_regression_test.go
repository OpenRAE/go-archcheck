package main

import (
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

func TestRegressionSystemGapTextEvidence(t *testing.T) {
	r := code.NewSystemResult()
	r.Gaps = []code.Gap{
		{Rule: "missing-binding", Unit: "shop", Provider: "stock", Site: &model.Site{Path: "src/main.go", Line: 2, Column: 8}},
		{Rule: "unresolved-provider", Unit: "shop", Site: &model.Site{Path: "other.go", Line: 3, Column: 4}},
	}
	got := string(systemText(r))
	for _, want := range []string{"missing-binding shop -> stock src/main.go:2:8:", "unresolved-provider shop other.go:3:4:"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
}
