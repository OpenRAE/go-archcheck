package main

import (
	"context"
	"encoding/json"
	"io"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

func inspectSnapshot(ctx context.Context, dir string, opts inspectOptions) ([]byte, error) {
	var m *model.Model
	if opts.model != "" {
		var err error
		if m, err = confinedModel(dir, opts.model); err != nil {
			return nil, err
		}
	}
	return code.InspectSnapshot(ctx, dir, opts.snapshot, m)
}

// inspectImpact reads only the named reports. It loads no build and no model.
func inspectImpact(ctx context.Context, dir string, opts inspectOptions) (code.ImpactReport, error) {
	inputs := []inspectInput{{baseReport, opts.base, code.SnapshotLimit}}
	if opts.head != "" {
		inputs = append(inputs, inspectInput{"head report", opts.head, code.SnapshotLimit}, inspectInput{"changed file list", opts.changes, model.ReportLimit})
	}
	contents, err := readInspectInputs(ctx, dir, inputs...)
	if err != nil {
		return code.ImpactReport{}, err
	}
	if opts.pkg != "" {
		return code.ProposeImpact(ctx, contents[0], opts.pkg)
	}
	if opts.head == "" {
		return code.ProposeDeclarationImpact(ctx, contents[0], opts.symbol)
	}
	return code.CompareImpact(ctx, code.ImpactInput{
		Base: contents[0], Head: contents[1], Changes: contents[2], BaseRevision: opts.baseRev, HeadRevision: opts.headRev,
	})
}

func renderImpact(w io.Writer, r code.ImpactReport, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderSemanticHeader(w, r.Query, r.Version, r.Scope, r.Gaps); err != nil {
		return err
	}
	if err := inspectionLine(w, "proposal %s\n", r.Proposal); err != nil {
		return err
	}
	if err := renderImpactSide(w, "base", r.Base); err != nil {
		return err
	}
	if r.Head != nil {
		if err := renderImpactSide(w, "head", *r.Head); err != nil {
			return err
		}
	}
	for _, u := range r.Unknown {
		if err := inspectionLine(w, "unknown %s %s %s %s\n", u.Side, u.Kind, u.Name, u.Reason); err != nil {
			return err
		}
	}
	return nil
}

// renderImpactSide puts a fixed label before the revision.
func renderImpactSide(w io.Writer, label string, s code.ImpactSide) error {
	if err := inspectionLine(w, label+" %s model=%s\n", s.Revision, s.Model); err != nil {
		return err
	}
	for _, a := range s.Affected {
		if err := inspectionLine(w, "affected %s owner=%s evidence=%s reasons=%s\n", a.Package, a.Owner, a.Evidence, a.Reasons); err != nil {
			return err
		}
		for _, file := range a.Files {
			if err := inspectionLine(w, "  file %s\n", file); err != nil {
				return err
			}
		}
	}
	for _, d := range s.Declarations {
		if err := renderImpactDeclaration(w, d); err != nil {
			return err
		}
	}
	if err := renderImpactImporters(w, "consumer", s.Consumers); err != nil {
		return err
	}
	return renderImpactImporters(w, "test", s.Tests)
}

func renderImpactDeclaration(w io.Writer, d code.ImpactDeclaration) error {
	if err := inspectionLine(w, "declaration %s %s %s %s evidence=%s reasons=%s signature=%s site=%s\n", d.Package, d.Kind, d.Receiver, d.Name, d.Evidence, d.Reasons, d.Signature, d.Site); err != nil {
		return err
	}
	for _, u := range d.Uses {
		if err := inspectionLine(w, "  use %s %s %s owner=%s evidence=%s use=%s at %s:%s:%s\n", u.Path, u.Variant, u.ForTest, u.Owner, u.Evidence, u.Use, u.File, u.Line, u.Column); err != nil {
			return err
		}
	}
	return nil
}

// renderImpactImporters puts a fixed label before each package variant.
func renderImpactImporters(w io.Writer, label string, importers []code.ImpactImporter) error {
	for _, i := range importers {
		if err := inspectionLine(w, label+" %s %s %s owner=%s evidence=%s reason=%s\n", i.Path, i.Variant, i.ForTest, i.Owner, i.Evidence, i.Reason); err != nil {
			return err
		}
		if err := renderInspectionSteps(w, i.Steps); err != nil {
			return err
		}
	}
	return nil
}
