package code

import (
	"cmp"
	"context"
	"slices"
)

// ErrImpactDeclaration reports a selector without a supported declaration in the base snapshot.
const ErrImpactDeclaration ComparisonError = "exported function, method or type not in base report"

// impactUseLimit bounds the output, because each selected method repeats the uses of its interface methods.
const impactUseLimit = 250_000

const errImpactUses ComparisonError = "impact report exceeds 250000 declaration uses"

const unknownEvidence = "unknown"

// ImpactDeclaration is a proposed or changed declaration with its uses at one revision.
type ImpactDeclaration struct {
	Package   string          `json:"package"`
	Kind      string          `json:"kind"`
	Receiver  *string         `json:"receiver"`
	Name      string          `json:"name"`
	Evidence  string          `json:"evidence"`
	Reasons   []string        `json:"reasons"`
	Signature *string         `json:"signature"`
	Site      *InspectionSite `json:"site"`
	Uses      []ImpactUse     `json:"uses"`
}

// ImpactUse is a known reference, or an interface use whose dynamic target is unknown.
type ImpactUse struct {
	Path     string  `json:"path"`
	Variant  string  `json:"variant"`
	ForTest  *string `json:"forTest"`
	Owner    *string `json:"owner"`
	Evidence string  `json:"evidence"`
	Use      string  `json:"use"`
	File     string  `json:"file"`
	Line     int     `json:"line"`
	Column   int     `json:"column"`
}

// changedDeclaration is a selected declaration of one snapshot with the reason.
type changedDeclaration struct {
	declaration SnapshotDeclaration
	reason      string
}

// ProposeDeclarationImpact finds the uses of one declaration in a base
// snapshot, and the importers and tests of its package.
func ProposeDeclarationImpact(ctx context.Context, base []byte, selector Selector) (ImpactReport, error) {
	snapshot, err := parseSnapshot(baseSide, base)
	if err != nil {
		return ImpactReport{}, err
	}
	d, err := snapshot.selectDeclaration(selector)
	if err != nil {
		return ImpactReport{}, err
	}
	side := newImpactEvidence(baseSide, snapshot)
	side.traced = true
	side.changed = []changedDeclaration{{d, proposedReason}}
	return side.propose(ctx, d.Package)
}

func (s *revisionSnapshot) selectDeclaration(selector Selector) (SnapshotDeclaration, error) {
	var found []SnapshotDeclaration
	for _, d := range s.Declarations {
		key := d.key()
		if slices.Contains(selector.candidates[:], selectorCandidate{key.pkg, key.receiver, key.name}) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 0:
		return SnapshotDeclaration{}, ErrImpactDeclaration
	case 1:
		return found[0], nil
	}
	return SnapshotDeclaration{}, ErrInspectionAmbiguous
}

// compareDeclarations marks the declarations of this side that differ from the other side.
func (e *impactEvidence) compareDeclarations(other *impactEvidence, absent string) {
	e.traced = true
	others := make(map[declarationKey]SnapshotDeclaration, len(other.snapshot.Declarations))
	for _, d := range other.snapshot.Declarations {
		others[d.key()] = d
	}
	for _, d := range e.snapshot.Declarations {
		reason := absent
		if o, found := others[d.key()]; found && o.Kind == d.Kind {
			reason = signatureChange(d, o)
		}
		if reason != "" {
			e.changed = append(e.changed, changedDeclaration{d, reason})
			e.mark(d.Package, "changed-declaration")
		}
	}
}

// signatureChange compares only text. It makes no statement about compatibility.
func signatureChange(a, b SnapshotDeclaration) string {
	switch {
	case !slices.Equal(a.TypeParameters, b.TypeParameters), !slices.Equal(a.Parameters, b.Parameters), !slices.Equal(a.Results, b.Results):
		return "signature"
	case compareNullable(a.Signature, b.Signature) != 0:
		return "parameter-names"
	}
	return ""
}

// declarations gives the selected declarations with their uses in this snapshot.
func (e *impactEvidence) declarations(ctx context.Context) ([]ImpactDeclaration, error) {
	files := e.snapshot.snapshotFiles()
	groups := make(map[methodShape][]SnapshotUse, len(e.snapshot.InterfaceUses))
	for _, g := range e.snapshot.InterfaceUses {
		groups[g.shape()] = g.Uses
	}
	rows, total := []ImpactDeclaration{}, 0
	for _, c := range e.changed {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d := c.declaration
		var dynamic []SnapshotUse
		if d.Kind == declarationMethod {
			dynamic = groups[d.shape()]
		}
		if total += len(d.Uses) + len(dynamic); total > impactUseLimit {
			return nil, errImpactUses
		}
		uses := make([]ImpactUse, 0, len(d.Uses)+len(dynamic))
		for _, u := range d.Uses {
			uses = append(uses, e.use(files[u.File], u, knownEvidence))
		}
		for _, u := range dynamic {
			uses = append(uses, e.use(files[u.File], u, unknownEvidence))
		}
		slices.SortFunc(uses, compareImpactUses)
		rows = append(rows, ImpactDeclaration{
			Package: d.Package, Kind: d.Kind, Receiver: d.Receiver, Name: d.Name, Evidence: knownEvidence,
			Reasons: []string{c.reason}, Signature: d.Signature, Site: d.Site, Uses: uses,
		})
	}
	return rows, nil
}

func (e *impactEvidence) use(p InspectionPackage, u SnapshotUse, evidence string) ImpactUse {
	return ImpactUse{
		Path: p.Path, Variant: p.Variant, ForTest: p.ForTest, Owner: e.owner(ownedPackage(p)),
		Evidence: evidence, Use: u.Use, File: u.File, Line: u.Line, Column: u.Column,
	}
}

func compareImpactUses(a, b ImpactUse) int {
	return cmp.Or(
		cmp.Compare(a.Path, b.Path), cmp.Compare(a.Variant, b.Variant), compareNullable(a.ForTest, b.ForTest),
		cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column), cmp.Compare(a.Evidence, b.Evidence),
	)
}

// untypedFiles gives the files without typed original syntax. The snapshot has no uses in them.
func (e *impactEvidence) untypedFiles() []ImpactUnknown {
	if !e.traced {
		return nil
	}
	unknown := []ImpactUnknown{}
	for name, f := range e.files {
		if importsC(f) {
			unknown = append(unknown, ImpactUnknown{Side: &e.side, Kind: unknownFile, Name: name, Reason: "no-typed-syntax"})
		}
	}
	return unknown
}

// unsupportedChanges gives the listed production files that explain no declaration in the report.
func unsupportedChanges(base, head *impactEvidence, changes map[string]bool) []ImpactUnknown {
	explained := map[string]bool{}
	for _, c := range slices.Concat(base.changed, head.changed) {
		if c.declaration.Site != nil {
			explained[c.declaration.Site.File] = true
		}
	}
	unknown := []ImpactUnknown{}
	for name := range changes {
		before, after := base.comparesFile(name), head.comparesFile(name)
		if explained[name] || !before && !after {
			continue
		}
		item := ImpactUnknown{Kind: unknownFile, Name: name, Reason: "no-supported-change"}
		switch {
		case !after:
			item.Side = &base.side
		case !before:
			item.Side = &head.side
		}
		unknown = append(unknown, item)
	}
	return unknown
}

// comparesFile reports whether the snapshot has the sites of the declarations in a production file.
func (e *impactEvidence) comparesFile(name string) bool {
	f, found := e.files[name]
	return found && e.production[name] && !importsC(f)
}
