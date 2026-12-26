package code

import (
	"bytes"
	"context"
	"encoding/json"
	"go/token"
	"io/fs"

	"github.com/autarchy-ai/starchart/internal/model"
)

// SnapshotLimit bounds the JSON text of a snapshot in the capture and in the reader.
const SnapshotLimit = 32 << 20

const errSnapshotLimit ComparisonError = "snapshot exceeds 32 MiB"

// revisionSnapshot is the version 2 inventory of one build with its declarations and a revision label.
type revisionSnapshot struct {
	Query    string          `json:"query"`
	Version  string          `json:"version"`
	Revision string          `json:"revision"`
	Scope    InspectionScope `json:"scope"`
	Gaps     []string        `json:"gaps"`
	// Model states whether the assignments come from a model.
	Model       bool                  `json:"model"`
	Assignments []ComponentAssignment `json:"assignments"`
	Packages    []InspectionPackage   `json:"packages"`
	// Declarations has the exported functions, types and methods of the production packages.
	Declarations  []SnapshotDeclaration  `json:"declarations"`
	InterfaceUses []SnapshotInterfaceUse `json:"interfaceUses"`
}

// InspectSnapshot gives the JSON text of the active build with its tests, the
// caller's revision label and the owners from m. The model is nil or validated.
func InspectSnapshot(ctx context.Context, dir, revision string, m *model.Model) ([]byte, error) {
	if err := matchModule(dir, m); err != nil {
		return nil, err
	}
	b, err := loadInspection(ctx, dir, true, true, load, nil)
	if err != nil {
		return nil, err
	}
	if err := addBuildSettings(ctx, dir, &b.report, load); err != nil {
		return nil, err
	}
	s := newSnapshot(b.report, revision, m)
	if err := s.addDeclarations(ctx, b); err != nil {
		return nil, err
	}
	return s.encode()
}

func newSnapshot(r Inspection, revision string, m *model.Model) revisionSnapshot {
	s := revisionSnapshot{
		Query: "snapshot", Version: "2", Revision: revision, Scope: r.Scope, Gaps: r.Gaps,
		Model: m != nil, Assignments: []ComponentAssignment{}, Packages: r.Packages,
	}
	if m == nil {
		return s
	}
	for _, pkg := range ownedPackages(r.Packages) {
		if owner, ok := componentOwner(m, pkg); ok {
			s.Assignments = append(s.Assignments, ComponentAssignment{Package: pkg, Component: owner.ID})
		}
	}
	return s
}

// encode gives the only text that parseSnapshot accepts for the snapshot.
func (s *revisionSnapshot) encode() ([]byte, error) {
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(s); err != nil {
		return nil, ErrInspectionIncomplete
	}
	if out.Len() > SnapshotLimit {
		return nil, errSnapshotLimit
	}
	return out.Bytes(), nil
}

// parseSnapshot accepts only the unchanged output of InspectSnapshot. It
// calculates the order and the gaps again, so a changed report fails.
func parseSnapshot(side string, data []byte) (revisionSnapshot, error) {
	malformed := ComparisonError(side + " report is malformed; write it again with starchart inspect -snapshot REVISION")
	var s revisionSnapshot
	if err := json.Unmarshal(data, &s); err != nil {
		return revisionSnapshot{}, malformed
	}
	if s.Query != "snapshot" || s.Version != "2" {
		return revisionSnapshot{}, ComparisonError(side + " report is incompatible: not snapshot report version 2")
	}
	if !s.valid() || s.complete() != nil {
		return revisionSnapshot{}, malformed
	}
	if text, err := s.encode(); err != nil || !bytes.Equal(text, data) {
		return revisionSnapshot{}, malformed
	}
	return s, nil
}

// valid checks the values that the byte comparison cannot check.
func (s *revisionSnapshot) valid() bool {
	if !model.ValidRevision(s.Revision) || !s.Scope.Tests || !inspectionPath(s.Scope.Module) || !validBuild(s.Scope) {
		return false
	}
	variants := make(map[InspectionSelector]bool, len(s.Packages))
	owned := make(map[string]bool, len(s.Packages))
	for _, p := range s.Packages {
		if !validVariant(p, s.Scope.Module) || variants[p.selector()] {
			return false
		}
		variants[p.selector()] = true
		owned[ownedPackage(p)] = true
	}
	for _, p := range s.Packages {
		if !validFiles(p, s.Scope.Module, variants) {
			return false
		}
	}
	return s.validAssignments(owned) && s.validDeclarations()
}

// validAssignments requires one owner at most for each package, in path order.
func (s *revisionSnapshot) validAssignments(owned map[string]bool) bool {
	if !s.Model && len(s.Assignments) > 0 {
		return false
	}
	previous := ""
	for _, a := range s.Assignments {
		if a.Package <= previous || a.Component == "" || !owned[a.Package] {
			return false
		}
		previous = a.Package
	}
	return true
}

// validVariant applies the identity rules of an inventory package.
func validVariant(p InspectionPackage, mod string) bool {
	if !token.IsIdentifier(p.Name) || !inspectionPath(p.Path) || len(p.Files) == 0 {
		return false
	}
	if p.ForTest == nil {
		return p.Variant == productionVariant && model.Within(p.Path, mod)
	}
	if !inspectionPath(*p.ForTest) || !model.Within(*p.ForTest, mod) {
		return false
	}
	switch p.Variant {
	case internalVariant:
		return p.Path == *p.ForTest
	case externalVariant:
		return p.Path == *p.ForTest+"_test"
	case recompiledVariant:
		return p.Path != *p.ForTest && model.Within(p.Path, mod)
	}
	return false
}

func validFiles(p InspectionPackage, mod string, variants map[InspectionSelector]bool) bool {
	for _, f := range p.Files {
		if f.Path == nil || *f.Path == "." || !fs.ValidPath(*f.Path) {
			return false
		}
		for _, imp := range f.Imports {
			if imp.Line == nil || *imp.Line < 1 || imp.Column == nil || *imp.Column < 1 || !validImportOwner(imp, mod) {
				return false
			}
			// A changed kind must not hide an import of the module.
			if _, found := importTarget(variants, imp.Path, p.ForTest); found != (imp.Kind == inspectionMain) {
				return false
			}
		}
	}
	return true
}

// validImportOwner requires the module and the replacement that inspectionOwner gives for the kind.
func validImportOwner(imp InspectionImport, mod string) bool {
	replacement := ""
	if imp.Replacement != nil {
		replacement = *imp.Replacement
	}
	path := inspectionPath(imp.Path)
	switch imp.Kind {
	case inspectionMain:
		return path && imp.Module != nil && *imp.Module == mod && replacement == noReplacement
	case dependencyImportKind:
		known := replacement == noReplacement || replacement == moduleSetting || replacement == "local"
		return path && imp.Module != nil && *imp.Module != mod && inspectionPath(*imp.Module) && known
	case standardImportKind:
		return path && imp.Module == nil && replacement == noReplacement
	case cgoImportKind:
		return imp.Path == "C" && imp.Module == nil && replacement == noReplacement
	case unknownImportKind:
		return path && imp.Module == nil && imp.Replacement == nil
	}
	return false
}

// importTarget selects the variant that an import uses. The go command
// compiles the package under test, and each package that imports it, again for
// the test. All packages of that test use these copies. No import can use an
// external test package.
func importTarget(variants map[InspectionSelector]bool, path string, forTest *string) (InspectionSelector, bool) {
	if forTest != nil {
		target := InspectionSelector{Path: path, Variant: recompiledVariant, ForTest: *forTest}
		if path == *forTest {
			target.Variant = internalVariant
		}
		if variants[target] {
			return target, true
		}
	}
	target := InspectionSelector{Path: path, Variant: productionVariant}
	return target, variants[target]
}

// complete gives the canonical order and gaps. A null list becomes an empty list.
func (s *revisionSnapshot) complete() error {
	r := Inspection{Scope: s.Scope, Gaps: []string{}, Packages: append([]InspectionPackage{}, s.Packages...)}
	for i := range r.Packages {
		files := append([]InspectionFile{}, r.Packages[i].Files...)
		for j := range files {
			files[j].Imports = append([]InspectionImport{}, files[j].Imports...)
		}
		r.Packages[i].Files = files
	}
	if r.Scope.Tags != nil {
		r.Scope.Tags = canonicalTags(r.Scope.Tags)
	}
	if err := finishInspection(&r); err != nil {
		return err
	}
	s.Scope, s.Gaps, s.Packages = r.Scope, r.Gaps, r.Packages
	s.Assignments = append([]ComponentAssignment{}, s.Assignments...)
	s.completeDeclarations()
	return nil
}
