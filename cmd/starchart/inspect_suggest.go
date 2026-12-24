package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

// errInspectModel hides the content of a model that the command cannot use.
var errInspectModel = errors.New("check the architecture model")

func inspectOwners(ctx context.Context, dir string, opts inspectOptions) (code.OwnershipInspection, error) {
	var m *model.Model
	if opts.model != "" {
		var err error
		if m, err = confinedModel(dir, opts.model); err != nil {
			return code.OwnershipInspection{}, err
		}
	}
	return code.InspectSuggest(ctx, dir, opts.tests, m)
}

// confinedModel reads a complete valid model from a regular file below dir.
func confinedModel(dir, name string) (*model.Model, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errInspectModel
	}
	defer func() { _ = root.Close() }()
	reader := systemReader{root: root}
	if err = reader.validatePath(name); err != nil {
		return nil, errInspectModel
	}
	m, findings, err := validatedModel(root.FS(), name)
	if err != nil || len(findings) > 0 {
		return nil, errInspectModel
	}
	return m, nil
}

func renderOwnershipInspection(w io.Writer, r code.OwnershipInspection, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderSemanticHeader(w, r.Query, r.Version, r.Scope, r.Gaps); err != nil {
		return err
	}
	type line struct {
		format string
		values []any
	}
	lines := []line{{"model %s\n", []any{r.Model}}}
	for _, a := range r.Assignments {
		lines = append(lines, line{"assignment %s %s %s\n", []any{a.Path, a.Layer, a.Component}})
	}
	for _, g := range r.OwnershipGaps {
		lines = append(lines, line{"ownership-gap %s %s %s\n", []any{g.Path, g.Layer, g.Reason}})
	}
	for _, c := range r.Candidates {
		lines = append(lines, line{"candidate %s %s %s %s\n", []any{c.Directory, c.Layer, c.Packages, c.Reason}})
	}
	for _, u := range r.Unresolved {
		lines = append(lines, line{"unresolved %s %s %s\n", []any{u.Path, u.Directory, u.Reason}})
	}
	for _, l := range lines {
		if err := inspectionLine(w, l.format, l.values...); err != nil {
			return err
		}
	}
	return renderInspectionPackages(w, r.Packages)
}
