package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"

	"github.com/autarchy-ai/starchart/internal/code"
)

// runInspectComponents measures the production build with the default model.
// Model findings use the format of the ordinary check.
func runInspectComponents(ctx context.Context, opts inspectOptions, fsys fs.FS, dir string, stdout, stderr io.Writer) int {
	m, findings, err := validatedModel(fsys, defaultModel)
	if err != nil {
		if _, ok := errors.AsType[*fs.PathError](err); ok {
			return inspectFailure(stderr, "cannot read "+defaultModel)
		}
		return inspectFailure(stderr, "cannot parse "+defaultModel)
	}
	if len(findings) > 0 {
		writeFindings(stderr, findings)
		return 1
	}
	r, err := code.InspectComponents(ctx, dir, m, opts.component)
	if err != nil {
		return inspectFailure(stderr, inspectionDiagnostic(err))
	}
	return writeInspection(ctx, func(w io.Writer) error { return renderComponents(w, r, opts.json) }, stdout, stderr)
}

func renderComponents(w io.Writer, r code.ComponentInspection, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderSemanticHeader(w, r.Query, r.Version, r.Scope, r.Gaps); err != nil {
		return err
	}
	if err := inspectionLine(w, "testSupport %s\ncomponentFilter %s\n", r.TestSupport, r.Component); err != nil {
		return err
	}
	for _, a := range r.Assignments {
		if err := inspectionLine(w, "assignment %s %s\n", a.Package, a.Component); err != nil {
			return err
		}
	}
	for _, c := range r.Components {
		if err := inspectionLine(w, "component %s incoming=%s outgoing=%s incomingFrom=%s outgoingTo=%s\n", c.ID, c.Incoming, c.Outgoing, c.IncomingFrom, c.OutgoingTo); err != nil {
			return err
		}
	}
	for _, e := range r.Edges {
		if err := renderComponentEdge(w, e); err != nil {
			return err
		}
	}
	return nil
}

func renderComponentEdge(w io.Writer, e code.ComponentEdge) error {
	if err := inspectionLine(w, "edge %s %s\n", e.From, e.To); err != nil {
		return err
	}
	for _, imp := range e.Imports {
		if err := inspectionLine(w, "  import %s %s\n", imp.From, imp.To); err != nil {
			return err
		}
		for _, s := range imp.Sites {
			if err := inspectionLine(w, "    site %s:%s:%s\n", s.File, s.Line, s.Column); err != nil {
				return err
			}
		}
	}
	return nil
}
