package code

import (
	"errors"
	"go/token"
	"go/types"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func TestImplements(t *testing.T) {
	dir, roots := semanticFixture(t)
	for _, tc := range []struct {
		typ, iface     string
		value, pointer *bool
		want           error
		gap            bool
	}{
		{"T", "I", new(true), new(true), nil, false},
		{"T", "Empty", new(true), new(true), nil, false},
		{"I", "I", new(true), new(false), nil, false},
		{"T", "PI", new(false), new(true), nil, false},
		{"T", "Never", new(false), new(false), nil, false},
		{"Alias", "I", new(true), new(true), nil, false},
		{"Inst", "I", new(true), new(true), nil, false},
		{"G", "I", nil, nil, nil, true},
		{"GA", "Empty", nil, nil, nil, true},
		{"T", "GI", nil, nil, nil, true},
		{"T", "Constraint", nil, nil, nil, true},
		{"T", "T", nil, nil, ErrInspectionInterface, false},
		{"T", "V", nil, nil, ErrInspectionInterface, false},
		{"T", "Absent", nil, nil, ErrInspectionNoMatch, false},
		{"V", "T", nil, nil, ErrInspectionNoMatch, false},
		{"Absent", "T", nil, nil, ErrInspectionNoMatch, false},
	} {
		t.Run(tc.typ+"/"+tc.iface, func(t *testing.T) {
			r, err := inspectImplementsWithLoader(t.Context(), dir, selected(t, "example.com/m."+tc.typ, false), selected(t, "example.com/m."+tc.iface, false), graphLoader(roots))
			if !errors.Is(err, tc.want) {
				t.Fatalf("comparison=%+v %v", r, err)
			}
			if err != nil {
				return
			}
			if !cmp.Equal(r.Value, tc.value) || !cmp.Equal(r.Pointer, tc.pointer) || slices.Contains(r.Gaps, "types") != tc.gap || r.Type.Name != tc.typ || r.Interface.Name != tc.iface {
				t.Fatalf("comparison=%+v", r)
			}
		})
	}
	testInvalidComparison(t, dir, semanticFixturePackage(t, roots), roots)
}

func testInvalidComparison(t *testing.T, dir string, p *packages.Package, roots []*packages.Package) {
	t.Helper()
	for _, tc := range []struct {
		name string
		typ  types.Type
	}{
		{"BadBasic", types.Typ[types.Invalid]},
		{"BadNil", nil},
	} {
		p.Types.Scope().Insert(types.NewTypeName(token.NoPos, p.Types, tc.name, tc.typ))
		for _, pair := range [][2]string{{tc.name, "Empty"}, {"T", tc.name}} {
			_, err := inspectImplementsWithLoader(t.Context(), dir, selected(t, "example.com/m."+pair[0], false), selected(t, "example.com/m."+pair[1], false), graphLoader(roots))
			if !errors.Is(err, ErrInspectionIncomplete) {
				t.Errorf("invalid comparison %v=%v", pair, err)
			}
		}
	}
	alias := types.NewAlias(types.NewTypeName(token.NoPos, p.Types, "BadAlias", nil), types.Typ[types.Invalid])
	p.Types.Scope().Insert(alias.Obj())
	_, err := inspectImplementsWithLoader(t.Context(), dir, selected(t, "example.com/m.BadAlias", false), selected(t, "example.com/m.Empty", false), graphLoader(roots))
	if !errors.Is(err, ErrInspectionIncomplete) {
		t.Fatalf("invalid alias against empty interface=%v", err)
	}
}
