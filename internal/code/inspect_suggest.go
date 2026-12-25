package code

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/autarchy-ai/starchart/internal/model"
)

// OwnershipInspection is the version 1 ownership report of one active Go build.
type OwnershipInspection struct {
	Query         string                `json:"query"`
	Version       string                `json:"version"`
	Scope         InspectionScope       `json:"scope"`
	Gaps          []string              `json:"gaps"`
	Model         bool                  `json:"model"`
	Assignments   []OwnershipAssignment `json:"assignments"`
	OwnershipGaps []OwnershipGap        `json:"ownershipGaps"`
	Candidates    []OwnershipCandidate  `json:"candidates"`
	Unresolved    []UnresolvedPackage   `json:"unresolved"`
	Packages      []InspectionPackage   `json:"packages"`
}

// OwnershipAssignment is a package with its declared layer and component.
type OwnershipAssignment struct {
	Path      string `json:"path"`
	Layer     string `json:"layer"`
	Component string `json:"component"`
}

// OwnershipGap is a package without a declared layer or component. Layer is
// nil when no declared layer contains the package.
type OwnershipGap struct {
	Path   string  `json:"path"`
	Layer  *string `json:"layer"`
	Reason string  `json:"reason"`
}

// OwnershipCandidate suggests one component in a directory. Layer is nil when
// the directory needs a new layer.
type OwnershipCandidate struct {
	Directory string   `json:"directory"`
	Layer     *string  `json:"layer"`
	Packages  []string `json:"packages"`
	Reason    string   `json:"reason"`
}

// UnresolvedPackage is a package that no candidate can contain.
type UnresolvedPackage struct {
	Path      string  `json:"path"`
	Directory *string `json:"directory"`
	Reason    string  `json:"reason"`
}

const missingComponent = "missing-component"

// InspectSuggest groups the packages of the active build into candidate layers
// and components. The model is nil or validated.
func InspectSuggest(ctx context.Context, dir string, tests bool, m *model.Model) (OwnershipInspection, error) {
	if err := matchModule(dir, m); err != nil {
		return OwnershipInspection{}, err
	}
	inventory, err := Inspect(ctx, dir, tests)
	if err != nil {
		return OwnershipInspection{}, err
	}
	return suggestOwners(ctx, inventory, m)
}

// matchModule rejects a model of another module before the load. The model can be nil.
func matchModule(dir string, m *model.Model) error {
	if m == nil {
		return nil
	}
	mod, err := modulePath(dir)
	if err != nil || !inspectionPath(mod) {
		return ErrInspectionRoot
	}
	if mod != m.Module {
		return ErrComponentModule
	}
	return nil
}

func suggestOwners(ctx context.Context, inventory Inspection, m *model.Model) (OwnershipInspection, error) {
	mod := inventory.Scope.Module
	if m != nil && m.Module != mod {
		return OwnershipInspection{}, ErrComponentModule
	}
	s := ownerSuggester{
		mod:    mod,
		model:  m,
		owned:  ownedPackages(inventory.Packages),
		groups: make(map[string]*OwnershipCandidate),
		report: OwnershipInspection{
			Query: "suggest", Version: "1", Scope: inventory.Scope, Gaps: inventory.Gaps, Model: m != nil,
			Assignments: []OwnershipAssignment{}, OwnershipGaps: []OwnershipGap{},
			Candidates: []OwnershipCandidate{}, Unresolved: []UnresolvedPackage{}, Packages: inventory.Packages,
		},
	}
	for _, pkg := range s.owned {
		if err := ctx.Err(); err != nil {
			return OwnershipInspection{}, err
		}
		if err := s.add(pkg); err != nil {
			return OwnershipInspection{}, err
		}
	}
	for _, group := range s.groups {
		s.report.Candidates = append(s.report.Candidates, *group)
	}
	slices.SortFunc(s.report.Candidates, func(a, b OwnershipCandidate) int { return cmp.Compare(a.Directory, b.Directory) })
	return s.report, nil
}

// ownedPackages returns the sorted import paths that need an owner. A test
// variant belongs to the package under test, and a recompiled copy adds none.
func ownedPackages(packages []InspectionPackage) []string {
	var paths []string
	for _, p := range packages {
		if p.Variant != recompiledVariant {
			paths = append(paths, ownedPackage(p))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

// ownedPackage gives the path that decides the owner of one variant. An
// external test belongs to the package that it tests.
func ownedPackage(p InspectionPackage) string {
	if p.Variant == externalVariant {
		return *p.ForTest
	}
	return p.Path
}

// ownerSuggester collects the report from the sorted packages in owned.
type ownerSuggester struct {
	mod    string
	model  *model.Model
	owned  []string
	groups map[string]*OwnershipCandidate // by directory
	report OwnershipInspection
}

func (s *ownerSuggester) add(pkg string) error {
	if pkg == s.mod {
		s.unresolved(pkg, nil, "root-package")
		return nil
	}
	rel, ok := strings.CutPrefix(pkg, s.mod+"/")
	if !ok {
		return ErrInspectionIncomplete
	}
	candidate := s.newLayer(rel)
	if s.model != nil {
		gap := OwnershipGap{Path: pkg, Reason: "missing-layer"}
		if layer, found := model.LayerOf(s.model, pkg); found {
			if owner, owned := componentOwner(s.model, pkg); owned {
				s.report.Assignments = append(s.report.Assignments, OwnershipAssignment{Path: pkg, Layer: layer.ID, Component: owner.ID})
				return nil
			}
			gap = OwnershipGap{Path: pkg, Layer: &layer.ID, Reason: missingComponent}
			candidate = OwnershipCandidate{Directory: layer.Directory, Layer: &layer.ID, Reason: missingComponent}
		}
		s.report.OwnershipGaps = append(s.report.OwnershipGaps, gap)
	}
	return s.suggest(pkg, candidate)
}

// newLayer applies the directory rule to a package outside all declared layers.
func (s *ownerSuggester) newLayer(rel string) OwnershipCandidate {
	first, rest, _ := strings.Cut(rel, "/")
	if first != "cmd" && first != "internal" {
		return OwnershipCandidate{Directory: first, Reason: "first-directory"}
	}
	if _, parent := slices.BinarySearch(s.owned, s.mod+"/"+first); parent {
		return OwnershipCandidate{Directory: first, Reason: "parent-package"}
	}
	second, _, _ := strings.Cut(rest, "/")
	return OwnershipCandidate{Directory: first + "/" + second, Reason: "second-directory"}
}

// suggest adds pkg to the group of the candidate, or reports the first reason
// that prevents the group.
func (s *ownerSuggester) suggest(pkg string, candidate OwnershipCandidate) error {
	reason, err := s.conflict(pkg, candidate)
	if err != nil {
		return ErrInspectionIncomplete
	}
	if reason != "" {
		s.unresolved(pkg, &candidate.Directory, reason)
		return nil
	}
	group, ok := s.groups[candidate.Directory]
	if !ok {
		group = &candidate
		s.groups[candidate.Directory] = group
	}
	group.Packages = append(group.Packages, pkg)
	return nil
}

func (s *ownerSuggester) conflict(pkg string, candidate OwnershipCandidate) (string, error) {
	if valid, err := model.ValidLayerDirectory(candidate.Directory); err != nil || !valid {
		return "invalid-directory", err
	}
	if s.model != nil && candidate.Layer == nil && slices.ContainsFunc(s.model.Layers, func(l model.Layer) bool { return model.Within(l.Directory, candidate.Directory) }) {
		return "layer-overlap", nil
	}
	if valid, err := model.ValidComponentPackage(pkg); err != nil || !valid {
		return "invalid-package", err
	}
	return "", nil
}

func (s *ownerSuggester) unresolved(pkg string, directory *string, reason string) {
	s.report.Unresolved = append(s.report.Unresolved, UnresolvedPackage{Path: pkg, Directory: directory, Reason: reason})
}
