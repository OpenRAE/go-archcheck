package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

type cancelSystemWriter struct{ cancel context.CancelFunc }

func (w cancelSystemWriter) Write(data []byte) (int, error) { w.cancel(); return len(data), nil }

func TestSystemOutputCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if err := systemOutput(ctx, cancelSystemWriter{cancel}, "json", code.NewSystemResult()); err == nil {
		t.Fatal("cancellation after output lost")
	}
	var out bytes.Buffer
	if err := systemOutput(ctx, &out, "text", code.NewSystemResult()); err == nil || out.Len() != 0 {
		t.Fatal("canceled output wrote data")
	}
}
func TestSystemOutputEmptyArrays(t *testing.T) {
	var out bytes.Buffer
	if err := systemOutput(t.Context(), &out, "json", code.NewSystemResult()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"reports", "imports", "services", "findings", "gaps"} {
		if !strings.Contains(out.String(), `"`+name+`":[]`) {
			t.Fatalf("empty array omitted: %s", out.String())
		}
	}
}

func TestSystemGapTextEvidence(t *testing.T) {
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
