package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"unicode"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

//go:embed view.html.tmpl
var viewTemplate string

const reportJSON = "json"

func prepareReport(r *architectureReport, format string) ([]byte, error) {
	var buf bytes.Buffer
	if format == reportJSON {
		if err := json.NewEncoder(&buf).Encode(r); err != nil {
			return nil, err
		}
		return escapeReportControls(buf.Bytes(), reportJSON), nil
	}
	return prepareHTML(r, viewTemplate)
}

func prepareHTML(r *architectureReport, source string) ([]byte, error) {
	var buf bytes.Buffer
	rowsByContainer := indexContainerRelationships(r.Relationships, r.Containers)
	layerLabels := make(map[string]string, len(r.Layers))
	for _, l := range r.Layers {
		layerLabels[l.ID] = l.ID + " (" + l.Directory + ")"
	}
	targets := map[string]string{r.System.ID: "system-" + r.System.ID}
	for _, e := range r.People {
		targets[e.ID] = "person-" + e.ID
	}
	for _, e := range r.ExternalSystems {
		targets[e.ID] = "external-" + e.ID
	}
	for _, e := range r.Containers {
		targets[e.ID] = "container-" + e.ID
	}
	funcs := template.FuncMap{
		"target":        func(id string) string { return targets[id] },
		"rows":          groupedRelationships,
		"containerRows": func(id string) []reportRelationship { return rowsByContainer[id] },
		"layerLabel":    func(id string) string { return layerLabels[id] },
	}
	tmpl, err := template.New("view").Funcs(funcs).Funcs(indexObservations(r.Observations).funcs()).Parse(source)
	if err != nil {
		return nil, err
	}
	if err := tmpl.Execute(&buf, r); err != nil {
		return nil, err
	}
	return escapeReportControls(buf.Bytes(), "html"), nil
}

// escapeReportControls keeps serialized reports safe to write to a terminal.
// Escape after serialization so every model field is covered without changing its value.
func escapeReportControls(data []byte, format string) []byte {
	var b strings.Builder
	b.Grow(len(data))
	for _, r := range string(data) {
		if unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' {
			if format == reportJSON {
				_, _ = fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteString("&#x" + strconv.FormatInt(int64(r), 16) + ";")
			}
		} else {
			b.WriteRune(r)
		}
	}
	return []byte(b.String())
}

func deliverReport(ctx context.Context, w io.Writer, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := writeComplete(w, data); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return ctx.Err()
}

const viewUsage = "usage: starchart view [-model path] [-format html|json] [-observed [-tests] [-path FROM TO]]"
const viewHelp = viewUsage + `
Show the declared architecture on standard output.
-model path    Model path from the module root (default architecture/model.yaml)
-format format Output format: html or json (default html)
-observed      Add imports and findings for the current Go build (JSON version 2).
-tests         Include test variants with -observed.
-path FROM TO  Show one shortest directed import path with -observed.
Put both package selectors after all flags. Use an import path for production.
With -tests, use PATH:VARIANT:FORTEST for internal, external or recompiled variants.
FROM must be in the module. TO can also be a direct import except C.
By default, the command reads only the model.
No Go packages or design records are necessary for the default report.
`

type viewOptions struct {
	model, format string
	observed      bool
	query         code.ObservationQuery
}

func parseView(args []string, stderr io.Writer) (viewOptions, bool) {
	var opts viewOptions
	flags := flag.NewFlagSet("starchart view", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.model, "model", "architecture/model.yaml", "model path")
	flags.StringVar(&opts.format, "format", "html", "output format")
	flags.BoolVar(&opts.observed, "observed", false, "selected build")
	flags.BoolVar(&opts.query.Tests, "tests", false, "test variants")
	path := flags.Bool("path", false, "import path")
	flags.Usage = func() {
		// parseView writes help explicitly to stderr after flags.Parse returns.
	}
	err := flags.Parse(args)
	message := ""
	switch {
	case err != nil && !errors.Is(err, flag.ErrHelp):
		message = safeDiagnostic(err.Error())
	case err != nil:
	default:
		message = opts.complete(*path, flags.Args())
		if message == "" {
			return opts, true
		}
		message = "starchart view: " + message
	}
	if message != "" {
		_, _ = fmt.Fprintln(stderr, message)
	}
	_, _ = io.WriteString(stderr, viewHelp)
	return viewOptions{}, false
}

// complete validates the flags, adds the path query and returns a usage problem, if any.
func (o *viewOptions) complete(path bool, args []string) string {
	switch {
	case !o.observed && (o.query.Tests || path):
		return "-tests and -path require -observed"
	case !path && len(args) != 0:
		return "unexpected argument"
	case o.format != "html" && o.format != reportJSON:
		return "-format must be html or json"
	case !fs.ValidPath(o.model) || o.model == ".":
		return "-model must be a relative file path"
	case !path:
		return ""
	case len(args) != 2:
		return "-path requires FROM and TO"
	}
	from, fromErr := parseInspectSelector(args[0], o.query.Tests)
	to, toErr := parseInspectSelector(args[1], o.query.Tests)
	if fromErr != nil || toErr != nil {
		return "invalid package selector"
	}
	o.query.Path = &code.PathQuery{From: from, To: to}
	return ""
}

func runView(ctx context.Context, args []string, fsys fs.FS, dir string, stdout, stderr io.Writer) int {
	opts, ok := parseView(args, stderr)
	if !ok {
		return 2
	}
	if cancelErr := ctx.Err(); cancelErr != nil {
		return viewError(stderr, cancelErr)
	}
	m, findings, err := validatedModel(fsys, opts.model)
	if err != nil {
		return viewError(stderr, err)
	}
	if cancelErr := ctx.Err(); cancelErr != nil {
		return viewError(stderr, cancelErr)
	}
	if len(findings) > 0 {
		for _, f := range findings {
			_, _ = fmt.Fprintln(stderr, safeFinding(f))
		}
		_, _ = fmt.Fprintf(stderr, "starchart: %d %s\n", len(findings), plural(len(findings), "finding", "findings"))
		return 1
	}
	data, err := renderView(ctx, m, dir, opts)
	if err != nil {
		return viewError(stderr, err)
	}
	if err := deliverReport(ctx, stdout, data); err != nil {
		return viewError(stderr, err)
	}
	return 0
}

// renderView prepares the complete report of a valid model before any output.
func renderView(ctx context.Context, m *model.Model, dir string, opts viewOptions) ([]byte, error) {
	r, err := buildReport(m)
	if err != nil {
		return nil, err
	}
	if opts.observed {
		o, observeErr := code.Observe(ctx, dir, m, opts.model, opts.query)
		if errors.Is(observeErr, code.ErrInspectionModule) {
			return nil, code.ErrInspectionModule
		}
		if observeErr != nil {
			// The loader error can contain private build data.
			return nil, errors.New("observations unavailable: " + inspectionDiagnostic(observeErr))
		}
		r.addObservations(o)
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	data, err := prepareReport(r, opts.format)
	if err != nil {
		return nil, fmt.Errorf("prepare %s report: %w", opts.format, err)
	}
	return data, nil
}

func viewError(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "starchart: %s\n", safeDiagnostic(err.Error()))
	return 1
}

// safeDiagnostic preserves readable Unicode and prevents terminal control injection.
func safeDiagnostic(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			q := strconv.QuoteRune(r)
			b.WriteString(q[1 : len(q)-1])
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// safeFinding escapes untrusted fields while retaining the diagnostic layout.
func safeFinding(f finding.Finding) string {
	f.Location = safeDiagnostic(f.Location)
	f.Rule = safeDiagnostic(f.Rule)
	f.Message = safeDiagnostic(f.Message)
	f.Fix = safeDiagnostic(f.Fix)
	return f.String()
}
