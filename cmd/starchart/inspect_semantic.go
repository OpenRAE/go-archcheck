package main

import (
	"context"
	"encoding/json"
	"io"

	"github.com/autarchy-ai/starchart/internal/code"
)

func inspectionRenderer(ctx context.Context, dir string, opts inspectOptions) (func(io.Writer) error, error) {
	if opts.path {
		r, err := code.InspectPath(ctx, dir, opts.tests, opts.from, opts.to)
		return func(w io.Writer) error { return renderInspectionPath(w, r, opts.json) }, err
	}
	if opts.report.unit != "" {
		return inspectImports(ctx, dir, opts)
	}
	if opts.suggest {
		r, err := inspectOwners(ctx, dir, opts)
		return func(w io.Writer) error { return renderOwnershipInspection(w, r, opts.json) }, err
	}
	if opts.snapshot != "" {
		data, err := inspectSnapshot(ctx, dir, opts)
		return func(w io.Writer) error { return inspectMessage(w, string(data)) }, err
	}
	if opts.impact {
		r, err := inspectImpact(ctx, dir, opts)
		return func(w io.Writer) error { return renderImpact(w, r, opts.json) }, err
	}
	if opts.symbol != (code.Selector{}) {
		r, err := code.InspectSymbol(ctx, dir, opts.tests, opts.symbol)
		return func(w io.Writer) error { return renderSymbolInspection(w, r, opts.json) }, err
	}
	if opts.typ != (code.Selector{}) {
		r, err := code.InspectImplements(ctx, dir, opts.typ, opts.iface)
		return func(w io.Writer) error { return renderImplementsInspection(w, r, opts.json) }, err
	}
	r, err := code.Inspect(ctx, dir, opts.tests)
	return func(w io.Writer) error { return renderInspection(w, r, opts.json) }, err
}

func renderSymbolInspection(w io.Writer, r code.SymbolInspection, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderSemanticHeader(w, r.Query, r.Version, r.Scope, r.Gaps); err != nil {
		return err
	}
	for _, result := range r.Results {
		if err := renderSymbolResult(w, result); err != nil {
			return err
		}
	}
	return nil
}

func renderSymbolResult(w io.Writer, r code.InspectionSymbolResult) error {
	d := r.Declaration
	if err := inspectionLine(w, "declaration %s %s %s %s %s\n", d.Package, d.Kind, d.Receiver, d.Name, d.Site); err != nil {
		return err
	}
	for _, ref := range r.References {
		if err := inspectionLine(w, "  reference %s %s %s from=%s\n", ref.Package, ref.Site, ref.Use, ref.From); err != nil {
			return err
		}
	}
	return nil
}

func renderImplementsInspection(w io.Writer, r code.ImplementsInspection, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderSemanticHeader(w, r.Query, r.Version, r.Scope, r.Gaps); err != nil {
		return err
	}
	if err := inspectionLine(w, "type %s\n", r.Type); err != nil {
		return err
	}
	if err := inspectionLine(w, "interface %s\n", r.Interface); err != nil {
		return err
	}
	return inspectionLine(w, "value %s pointer %s\n", r.Value, r.Pointer)
}

func renderSemanticHeader(w io.Writer, query, version string, scope code.InspectionScope, gaps []string) error {
	if err := inspectionLine(w, "query %s version=%s\n", query, version); err != nil {
		return err
	}
	return renderInspectionHeader(w, scope, gaps)
}
