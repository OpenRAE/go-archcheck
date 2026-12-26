package code

import (
	"cmp"
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
)

// ErrChangedFiles reports a changed file list with an incorrect format.
const ErrChangedFiles ComparisonError = "changed file list is malformed; write it with git diff --name-only -z --no-renames"

// ErrImpactPackage reports a proposed package that the base snapshot does not have.
const ErrImpactPackage ComparisonError = "package not in base report"

// These names are output values of the impact report.
const (
	baseSide          = "base"
	headSide          = "head"
	knownEvidence     = "known"
	possibleEvidence  = "possible"
	changedFileReason = "changed-file"
	proposedReason    = "proposed"
	unknownFile       = "file"
)

// ImpactReport is the version 2 report of affected packages and declarations, their uses, importers and candidate tests.
type ImpactReport struct {
	Query   string `json:"query"`
	Version string `json:"version"`
	// Proposal is the package of a proposed change. Nil means a comparison.
	Proposal *string         `json:"proposal"`
	Scope    InspectionScope `json:"scope"`
	Gaps     []string        `json:"gaps"`
	Base     ImpactSide      `json:"base"`
	// Head is nil for a proposal.
	Head    *ImpactSide     `json:"head"`
	Unknown []ImpactUnknown `json:"unknown"`
}

// ImpactSide has the evidence of one revision.
type ImpactSide struct {
	Revision string `json:"revision"`
	// Model states whether the snapshot has package owners.
	Model    bool            `json:"model"`
	Affected []ImpactPackage `json:"affected"`
	// Declarations is empty for a proposed package.
	Declarations []ImpactDeclaration `json:"declarations"`
	Consumers    []ImpactImporter    `json:"consumers"`
	Tests        []ImpactImporter    `json:"tests"`
}

// ImpactPackage is one affected package with its owner at one revision.
type ImpactPackage struct {
	Package  string   `json:"package"`
	Owner    *string  `json:"owner"`
	Evidence string   `json:"evidence"`
	Reasons  []string `json:"reasons"`
	Files    []string `json:"files"`
}

// ImpactImporter is a package variant with one shortest path to an affected package.
type ImpactImporter struct {
	Path     string  `json:"path"`
	Variant  string  `json:"variant"`
	ForTest  *string `json:"forTest"`
	Owner    *string `json:"owner"`
	Evidence string  `json:"evidence"`
	Reason   string  `json:"reason"`
	// Steps is empty for a variant of an affected package.
	Steps []InspectionStep `json:"steps"`
}

// ImpactUnknown is one item without evidence. A nil side means both revisions.
type ImpactUnknown struct {
	Side   *string `json:"side"`
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Reason string  `json:"reason"`
}

// ImpactInput has the bytes of two snapshots and of the changed file list.
// The revisions are the labels that the two snapshots must have.
type ImpactInput struct {
	Base, Head, Changes        []byte
	BaseRevision, HeadRevision string
}

// ProposeImpact finds the importers and tests of one package in a base snapshot.
func ProposeImpact(ctx context.Context, base []byte, pkg string) (ImpactReport, error) {
	snapshot, err := parseSnapshot(baseSide, base)
	if err != nil {
		return ImpactReport{}, err
	}
	side := newImpactEvidence(baseSide, snapshot)
	if !side.packages[pkg] {
		return ImpactReport{}, ErrImpactPackage
	}
	return side.propose(ctx, pkg)
}

// propose reports a planned change to one package without head evidence.
func (e *impactEvidence) propose(ctx context.Context, pkg string) (ImpactReport, error) {
	e.mark(pkg, proposedReason)
	report := newImpactReport(e.snapshot.Scope, e.snapshot.Gaps, e)
	report.Proposal = &pkg
	report.Gaps = append(report.Gaps, headSide)
	return report.finish(ctx, e, nil)
}

// CompareImpact finds the importers and tests of the packages that changed between two snapshots.
func CompareImpact(ctx context.Context, input ImpactInput) (ImpactReport, error) {
	before, after, err := parseSnapshots(input)
	if err != nil {
		return ImpactReport{}, err
	}
	changes, err := parseChangedFiles(input.Changes)
	if err != nil {
		return ImpactReport{}, err
	}
	base, head := newImpactEvidence(baseSide, before), newImpactEvidence(headSide, after)
	base.compare(head, changes, "removed")
	head.compare(base, changes, "added")
	base.compareDeclarations(head, "removed")
	head.compareDeclarations(base, "added")
	report := newImpactReport(after.Scope, after.Gaps, base, head)
	report.Unknown = append(unknownFiles(base, head, changes), unsupportedChanges(base, head, changes)...)
	return report.finish(ctx, base, head)
}

// parseSnapshots requires two complete snapshots of the expected revisions with equal builds.
func parseSnapshots(input ImpactInput) (base, head revisionSnapshot, err error) {
	if base, err = parseSnapshot(baseSide, input.Base); err != nil {
		return base, head, err
	}
	if head, err = parseSnapshot(headSide, input.Head); err != nil {
		return base, head, err
	}
	for _, s := range []struct {
		side     string
		snapshot revisionSnapshot
	}{{baseSide, base}, {headSide, head}} {
		if item := incompleteBuild(s.snapshot.Scope, s.snapshot.Gaps); item != "" {
			return base, head, ComparisonError(s.side + " report is incomplete: " + item)
		}
	}
	if base.Revision != input.BaseRevision {
		return base, head, ComparisonError("base report has a different revision")
	}
	if head.Revision != input.HeadRevision {
		return base, head, ComparisonError("head report has a different revision")
	}
	if item := incompatibleBuild(base.Scope, head.Scope); item != "" {
		return base, head, ComparisonError("head report is incompatible: different " + item)
	}
	return base, head, nil
}

// parseChangedFiles reads the output of git diff --name-only -z. It opens no file.
func parseChangedFiles(data []byte) (map[string]bool, error) {
	changes := map[string]bool{}
	if len(data) == 0 {
		return changes, nil
	}
	names, complete := strings.CutSuffix(string(data), "\x00")
	if !complete {
		return nil, ErrChangedFiles
	}
	for name := range strings.SplitSeq(names, "\x00") {
		// Git permits names that are not UTF-8. The inventory never has them.
		if name == "." || !fs.ValidPath(strings.ToValidUTF8(name, "\uFFFD")) {
			return nil, ErrChangedFiles
		}
		changes[name] = true
	}
	return changes, nil
}

// impactEvidence selects the affected packages of one snapshot.
type impactEvidence struct {
	side     string
	snapshot revisionSnapshot
	owners   map[string]string
	packages map[string]bool
	files    map[string]InspectionFile
	// production has the files of the production variants.
	production map[string]bool
	affected   map[string]*ImpactPackage
	// starts has the variants with a listed file.
	starts map[InspectionSelector]bool
	// traced states whether the report shows declarations and their uses.
	traced  bool
	changed []changedDeclaration
}

func newImpactEvidence(side string, s revisionSnapshot) *impactEvidence {
	e := &impactEvidence{
		side: side, snapshot: s, owners: packageOwners(s.Assignments), packages: map[string]bool{},
		files: map[string]InspectionFile{}, production: map[string]bool{}, affected: map[string]*ImpactPackage{}, starts: map[InspectionSelector]bool{},
	}
	for _, p := range s.Packages {
		e.packages[ownedPackage(p)] = true
		for _, f := range p.Files {
			e.files[*f.Path] = f
			e.production[*f.Path] = e.production[*f.Path] || p.Variant == productionVariant
		}
	}
	return e
}

func (e *impactEvidence) mark(pkg, reason string) *ImpactPackage {
	row, ok := e.affected[pkg]
	if !ok {
		row = &ImpactPackage{Package: pkg, Owner: e.owner(pkg), Evidence: knownEvidence, Files: []string{}}
		e.affected[pkg] = row
	}
	row.Reasons = append(row.Reasons, reason)
	return row
}

func (e *impactEvidence) owner(pkg string) *string {
	if owner, ok := e.owners[pkg]; ok {
		return &owner
	}
	return nil
}

// compare marks the packages of this side that differ from the other side.
func (e *impactEvidence) compare(other *impactEvidence, changes map[string]bool, absent string) {
	owned := e.snapshot.Model && other.snapshot.Model
	for pkg := range e.packages {
		switch {
		case !other.packages[pkg]:
			e.mark(pkg, absent)
		case owned && e.owners[pkg] != other.owners[pkg]:
			e.mark(pkg, "reassigned")
		}
	}
	for _, p := range e.snapshot.Packages {
		for _, f := range p.Files {
			if changes[*f.Path] {
				row := e.mark(ownedPackage(p), changedFileReason)
				row.Files = append(row.Files, *f.Path)
				e.starts[p.selector()] = true
			}
		}
	}
}

// affectedPackages gives the sorted rows. Variants can repeat a file or a reason.
func (e *impactEvidence) affectedPackages() []ImpactPackage {
	rows := make([]ImpactPackage, 0, len(e.affected))
	for _, pkg := range slices.Sorted(maps.Keys(e.affected)) {
		row := *e.affected[pkg]
		row.Reasons, row.Files = distinct(row.Reasons), distinct(row.Files)
		rows = append(rows, row)
	}
	return rows
}

// distinct gives a sorted copy, because the search still reads the original.
func distinct(values []string) []string {
	sorted := slices.Sorted(slices.Values(values))
	return append([]string{}, slices.Compact(sorted)...)
}

// isStart reports whether the search starts at the variant. A changed file
// alone starts only at the variants that contain it.
func (e *impactEvidence) isStart(p InspectionPackage) bool {
	row, ok := e.affected[ownedPackage(p)]
	if !ok {
		return false
	}
	other := func(reason string) bool { return reason != changedFileReason }
	return slices.ContainsFunc(row.Reasons, other) || e.starts[p.selector()]
}

// report gives the complete evidence of the side.
func (e *impactEvidence) report(ctx context.Context) (ImpactSide, error) {
	r := ImpactSide{Revision: e.snapshot.Revision, Model: e.snapshot.Model, Affected: e.affectedPackages()}
	var err error
	if r.Declarations, err = e.declarations(ctx); err != nil {
		return ImpactSide{}, err
	}
	r.Consumers, r.Tests, err = e.importers(ctx)
	return r, err
}

func newImpactReport(scope InspectionScope, gaps []string, sides ...*impactEvidence) ImpactReport {
	r := ImpactReport{
		Query: "impact", Version: "2", Scope: scope,
		Gaps: append([]string{"dynamic-use", "external-consumer", "other-build", "unsupported-change"}, gaps...), Unknown: []ImpactUnknown{},
	}
	for _, e := range sides {
		if !e.snapshot.Model {
			r.Gaps = append(r.Gaps, e.side+"-model")
		}
	}
	return r
}

// finish searches each side and puts the gaps and the unknown items in order.
func (r ImpactReport) finish(ctx context.Context, base, head *impactEvidence) (ImpactReport, error) {
	var err error
	if r.Base, err = base.report(ctx); err != nil {
		return ImpactReport{}, err
	}
	r.Unknown = append(r.Unknown, base.unknownEvidence(r.Base)...)
	if head != nil {
		side, headErr := head.report(ctx)
		if headErr != nil {
			return ImpactReport{}, headErr
		}
		r.Head = &side
		r.Unknown = append(r.Unknown, head.unknownEvidence(side)...)
	}
	slices.Sort(r.Gaps)
	slices.SortFunc(r.Unknown, func(a, b ImpactUnknown) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name), compareNullable(a.Side, b.Side), cmp.Compare(a.Reason, b.Reason))
	})
	return r, nil
}

// unknownFiles gives the listed files without evidence, and the files that
// the snapshots show as changed but the list does not have.
func unknownFiles(base, head *impactEvidence, changes map[string]bool) []ImpactUnknown {
	unknown := []ImpactUnknown{}
	add := func(side *string, name, reason string) {
		unknown = append(unknown, ImpactUnknown{Side: side, Kind: unknownFile, Name: name, Reason: reason})
	}
	const omitted = "not-in-changes"
	for name := range changes {
		_, before := base.files[name]
		_, after := head.files[name]
		if !before && !after {
			add(nil, name, "outside-inventory")
		}
	}
	for name, file := range base.files {
		current, found := head.files[name]
		switch {
		case changes[name]:
		case !found:
			add(&base.side, name, omitted)
		case !slices.EqualFunc(file.Imports, current.Imports, sameImportSite):
			add(nil, name, omitted)
		}
	}
	for name := range head.files {
		if _, found := base.files[name]; !found && !changes[name] {
			add(&head.side, name, omitted)
		}
	}
	return unknown
}

func sameImportSite(a, b InspectionImport) bool {
	return a.Path == b.Path && *a.Line == *b.Line && *a.Column == *b.Column
}

// unknownEvidence gives the files without uses and the packages without owners.
func (e *impactEvidence) unknownEvidence(r ImpactSide) []ImpactUnknown {
	return append(e.untypedFiles(), e.unknownOwners(r)...)
}

// unknownOwners gives the packages in the report that the model gives no component.
func (e *impactEvidence) unknownOwners(r ImpactSide) []ImpactUnknown {
	if !r.Model {
		return nil
	}
	missing := map[string]bool{}
	for _, row := range r.Affected {
		missing[row.Package] = row.Owner == nil
	}
	for _, row := range slices.Concat(r.Consumers, r.Tests) {
		missing[row.owned()] = row.Owner == nil
	}
	for _, d := range r.Declarations {
		for _, u := range d.Uses {
			missing[ownedPackage(InspectionPackage{Path: u.Path, Variant: u.Variant, ForTest: u.ForTest})] = u.Owner == nil
		}
	}
	unknown := []ImpactUnknown{}
	for pkg, absent := range missing {
		if absent {
			unknown = append(unknown, ImpactUnknown{Side: &e.side, Kind: "owner", Name: pkg, Reason: "no-component"})
		}
	}
	return unknown
}

func (i ImpactImporter) owned() string {
	return ownedPackage(InspectionPackage{Path: i.Path, Variant: i.Variant, ForTest: i.ForTest})
}
