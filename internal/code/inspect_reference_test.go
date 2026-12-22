package code

import (
	"context"
	"errors"
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

const referenceSourceText = `package m
func consume(...any) {}
func Self(any) {}
func Calls(i I) {
 F()
 (F)()
 _ = F
 defer F()
 go F()
 consume(F, F)
 func(){ F() }()
 Callback()
 _ = Callback
 T{}.M()
 E{}.M()
 T.M(T{})
 _ = T.M
 _ = T{}.M
 i.M()
 _ = i.M
 I.M(i)
 Generic[int](1)
 Generic(2)
 G[int]{}.M()
 [1]func(){F}[0]()
 _ = len([]func(){F})
 Self(Self)
 _ = T(T{})
 T{}.Field()
 _ = V // read
 V = 2 // assignment
 _ = C
 { F := func(){}; F() }
}
var saved = F
var initialized = func() int { F(); return 1 }()
func init() { F() }
func init() { func(){ F() }() }
func (T) Context() { func(){ F() }() }
func InvokeSaved() { saved() }
`

func referenceFixture(t *testing.T) (string, []*packages.Package) {
	t.Helper()
	dir, _ := semanticFixture(t)
	writeFiles(t, dir, map[string]string{
		"uses.go":      referenceSourceText,
		"qualified.go": "package m\nimport (renamed \"example.com/m/dep\"; . \"example.com/m/dep\")\nvar _ = renamed.N\nvar _ = N\n",
	})
	roots, err := load(&packages.Config{Context: t.Context(), Dir: dir, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, "./...")
	if err != nil {
		t.Fatal(err)
	}
	return dir, roots
}

func symbolUses(t *testing.T, dir string, roots []*packages.Package, name string) SymbolInspection {
	t.Helper()
	r, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, name, true), graphLoader(roots))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSymbolCalls(t *testing.T) {
	dir, roots := referenceFixture(t)
	for _, tc := range []struct {
		name  string
		lines []int
		uses  []string
	}{
		{"F", []int{5, 6, 7, 8, 9, 10, 10, 11, 25, 26, 35, 36, 37, 38, 39}, []string{"call", "call", "value", "call", "call", "value", "value", "call", "value", "value", "value", "call", "call", "call", "call"}},
		{"Callback", []int{12, 13}, []string{"dynamic-call", "reference"}},
		{"T.M", []int{14, 15, 16, 17, 18}, []string{"call", "call", "call", "value", "value"}},
		{"I.M", []int{19, 20, 21}, []string{"dynamic-call", "value", "dynamic-call"}},
		{"Generic", []int{22, 23}, []string{"call", "call"}},
		{"G.M", []int{24}, []string{"call"}},
		{"Self", []int{27, 27}, []string{"call", "value"}},
		{"V", []int{30, 31}, []string{"reference", "reference"}},
		{"saved", []int{40}, []string{"dynamic-call"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := symbolUses(t, dir, roots, "example.com/m."+tc.name)
			refs := r.Results[0].References
			slices.SortFunc(refs, func(a, b InspectionReference) int { return a.Site.Line - b.Site.Line })
			lines := []int{}
			uses := []string{}
			for _, ref := range refs {
				lines = append(lines, ref.Site.Line)
				uses = append(uses, ref.Use)
				if ref.Site.File != "uses.go" {
					t.Fatalf("unexpected source=%+v", ref)
				}
			}
			if diff := cmp.Diff(tc.lines, lines); diff != "" {
				t.Fatal(diff)
			}
			if diff := cmp.Diff(tc.uses, uses); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestSymbolReceiverIdentity(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\ntype A struct{}\ntype B struct{}\nfunc (A) M(){}\nfunc (B) M(){}\nfunc Use(){ A{}.M(); B{}.M() }\n",
	})
	for _, receiver := range []string{"A", "B"} {
		r, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/m."+receiver+".M", true))
		if err != nil || len(r.Results) != 1 {
			t.Fatalf("receiver %s = %+v, %v", receiver, r, err)
		}
		result := r.Results[0]
		if result.Declaration.Receiver == nil || *result.Declaration.Receiver != receiver || len(result.References) != 1 || result.References[0].Use != "call" {
			t.Fatalf("receiver %s = %+v", receiver, result)
		}
		wantColumn := 17
		if receiver == "B" {
			wantColumn = 26
		}
		if result.References[0].Site.Column != wantColumn {
			t.Fatalf("receiver %s reference = %+v", receiver, result.References[0])
		}
	}
}

func TestSymbolReferences(t *testing.T) {
	dir, roots := referenceFixture(t)
	r := symbolUses(t, dir, roots, "example.com/m/dep.N")
	if len(r.Results[0].References) != 3 {
		t.Fatalf("renamed and dot imports=%+v", r)
	}
	r = symbolUses(t, dir, roots, "example.com/m.T")
	for _, ref := range r.Results[0].References {
		if ref.Use != "reference" {
			t.Fatalf("type conversion or embedding classified as a call: %+v", ref)
		}
	}
	if len(r.Results[0].References) == 0 {
		t.Fatal("missing type uses")
	}
}

func TestSymbolContext(t *testing.T) {
	dir, roots := referenceFixture(t)
	r := symbolUses(t, dir, roots, "example.com/m.F")
	want := map[int]string{5: "func:Calls:4", 11: "func:Calls:4", 35: "package::", 36: "package::", 37: "func:init:37", 38: "func:init:38", 39: "method:Context:39"}
	for _, ref := range r.Results[0].References {
		expected, ok := want[ref.Site.Line]
		if !ok {
			continue
		}
		from := ref.From
		if got := semanticContext(from); got != expected {
			t.Errorf("context at %d=%s want %s", ref.Site.Line, got, expected)
		}
		if from.Kind == "package" && (from.Receiver != nil || from.Column != nil) {
			t.Fatal("package context has detail")
		}
		if from.Kind == "method" && (from.Receiver == nil || *from.Receiver != "T") {
			t.Fatal("missing receiver")
		}
		delete(want, ref.Site.Line)
	}
	if len(want) != 0 {
		t.Fatalf("missing context evidence: %v", want)
	}
}

func TestSemanticSource(t *testing.T) {
	dir, roots := referenceFixture(t)
	p := semanticFixturePackage(t, roots)
	use := semanticUse(t, p.TypesInfo, "F")
	selection := slices.Collect(maps.Keys(p.TypesInfo.Selections))[0]
	slices.Reverse(p.Syntax)
	r := symbolUses(t, dir, roots, "example.com/m.F")
	if len(r.Results[0].References) != 15 {
		t.Fatal("syntax order changed sites")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*types.Info)
	}{
		{"missing use", func(info *types.Info) { delete(info.Uses, use) }},
		{"conflicting selection", func(info *types.Info) { info.Uses[selection.Sel] = p.Types.Scope().Lookup("F") }},
		{"missing selection", func(info *types.Info) { delete(info.Selections, selection) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			info := *p.TypesInfo
			info.Uses = maps.Clone(info.Uses)
			info.Selections = maps.Clone(info.Selections)
			tc.mutate(&info)
			copyPackage := *p
			copyPackage.TypesInfo = &info

			_, err := inspectSymbolWithLoader(t.Context(), dir, false, selected(t, "example.com/m.F", true), graphLoader([]*packages.Package{&copyPackage}))
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Fatalf("corrupt source=%v", err)
			}
		})
	}
}

func TestSemanticCancelRetry(t *testing.T) {
	dir, roots := referenceFixture(t)
	selector := selected(t, "example.com/m.F", true)
	t.Run("load", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, err := inspectSymbolWithLoader(ctx, dir, false, selector, func(*packages.Config, ...string) ([]*packages.Package, error) { cancel(); return roots, nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled=%v", err)
		}
	})
	t.Run("source traversal", func(t *testing.T) {
		b, err := loadInspection(t.Context(), dir, false, false, graphLoader(roots), nil)
		if err != nil {
			t.Fatal(err)
		}
		declarations, err := b.selectDeclarations(t.Context(), selector, false)
		if err != nil {
			t.Fatal(err)
		}
		r := SymbolInspection{Results: []InspectionSymbolResult{{Declaration: declarations[0].report, References: []InspectionReference{}}}}
		// Exclude later package checkpoints so only source traversal can cancel.
		b.entries = b.entries[:1]
		// The first checkpoint is between packages; the second is in ast.Inspect.
		ctx := &checkpointContext{remaining: 2, done: make(chan struct{})}
		if err := b.references(ctx, declarations, &r); !errors.Is(err, context.Canceled) {
			t.Fatalf("source traversal=%v", err)
		}
	})
	r := symbolUses(t, dir, roots, "example.com/m.F")
	if len(r.Results[0].References) != 15 || slices.Contains(r.Gaps, "syntax") {
		t.Fatalf("retry=%+v", r)
	}
}

func TestSemanticPhysicalSites(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\n//line /private/marker.go:900\n/*é*/ func F(){}\nfunc Use(){ /*é*/ F() }\n",
	})
	r, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/m.F", true))
	if err != nil || len(r.Results) != 1 {
		t.Fatalf("physical sites=%+v %v", r, err)
	}
	result := r.Results[0]
	if diff := cmp.Diff(&InspectionSite{File: "p.go", Line: 3, Column: 13}, result.Declaration.Site); diff != "" {
		t.Fatal(diff)
	}
	want := []InspectionReference{{
		Package: InspectionIdentity{Path: "example.com/m", Variant: "production"},
		Site:    InspectionSite{File: "p.go", Line: 4, Column: 20}, Use: "call",
		From: InspectionFrom{Kind: "func", Name: new("Use"), Line: new(4), Column: new(6)},
	}}
	if diff := cmp.Diff(want, result.References); diff != "" {
		t.Fatal(diff)
	}
}

func TestSymbolRuleCompatibility(t *testing.T) {
	dir, roots := referenceFixture(t)
	before := map[string][]Symbol{}
	for _, p := range roots {
		for _, syntax := range p.Syntax {
			file := fileOf(p, syntax, p.Fset.PositionFor(syntax.Pos(), false).Filename, nil)
			before[file.Name] = file.Symbols
		}
	}
	_ = symbolUses(t, dir, roots, "example.com/m.T.M")
	for _, p := range roots {
		checkRuleSymbols(t, p, before)
	}
}

func TestSemanticLabels(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\nfunc F(){}\nfunc Use(){ next: F(); if false { goto next } }\n",
	})
	r, err := InspectSymbol(t.Context(), dir, false, selected(t, "example.com/m.F", true))
	if err != nil || len(r.Results[0].References) != 1 {
		t.Fatalf("label query=%+v %v", r, err)
	}
}

func semanticContext(from InspectionFrom) string {
	name, line := "", ""
	if from.Name != nil {
		name = *from.Name
	}
	if from.Line != nil {
		line = strconv.Itoa(*from.Line)
	}
	return from.Kind + ":" + name + ":" + line
}

func checkRuleSymbols(t *testing.T, p *packages.Package, before map[string][]Symbol) {
	t.Helper()
	for _, syntax := range p.Syntax {
		file := fileOf(p, syntax, p.Fset.PositionFor(syntax.Pos(), false).Filename, nil)
		if diff := cmp.Diff(before[file.Name], file.Symbols); diff != "" {
			t.Fatal(diff)
		}
		for _, s := range file.Symbols {
			if strings.Contains(s.Name, ".M") {
				t.Fatal("method broadened rule contract")
			}
		}
	}
}

func semanticUse(t *testing.T, info *types.Info, name string) *ast.Ident {
	t.Helper()
	for id := range info.Uses {
		if id.Name == name {
			return id
		}
	}
	t.Fatalf("fixture has no use of %s", name)
	return nil
}
