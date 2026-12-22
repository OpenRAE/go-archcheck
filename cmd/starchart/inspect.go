package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/autarchy-ai/starchart/internal/code"
)

const inspectUsage = "usage: starchart inspect [-tests] [-json]"
const inspectHelp = inspectUsage + "\n" +
	"Show the packages and direct imports of one Go build in the current module.\n" +
	"  -tests  Include separate test variants.\n" +
	"  -json   Write JSON version 1 instead of text.\n" +
	"A gap identifies data that the Go loader cannot supply.\n"

var errInspectArguments = errors.New("invalid arguments")

type inspectOptions struct{ tests, json bool }

func parseInspect(args []string) (inspectOptions, error) {
	var opts inspectOptions
	flags := flag.NewFlagSet("starchart inspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&opts.tests, "tests", false, "")
	flags.BoolVar(&opts.json, "json", false, "")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return inspectOptions{}, flag.ErrHelp
		}
		return inspectOptions{}, errInspectArguments
	}
	if flags.NArg() != 0 {
		return inspectOptions{}, errInspectArguments
	}
	return opts, nil
}

func runInspect(ctx context.Context, args []string, dir string, stdout, stderr io.Writer) int {
	opts, err := parseInspect(args)
	if err != nil {
		message := inspectHelp
		if !errors.Is(err, flag.ErrHelp) {
			message = "starchart inspect: invalid arguments\n" + message
		}
		if err = inspectMessage(stderr, message); err != nil {
			return 1
		}
		return 2
	}
	r, err := code.Inspect(ctx, dir, opts.tests)
	if err != nil {
		return inspectFailure(stderr, inspectionDiagnostic(err))
	}
	return writeInspection(ctx, r, opts.json, stdout, stderr)
}

func inspectionDiagnostic(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "inspection canceled"
	case errors.Is(err, code.ErrInspectionRoot):
		return code.ErrInspectionRoot.Error()
	case errors.Is(err, code.ErrInspectionIncomplete):
		return code.ErrInspectionIncomplete.Error()
	default:
		return code.ErrInspectionLoad.Error()
	}
}

func inspectMessage(w io.Writer, message string) error {
	n, err := io.WriteString(w, message)
	if err == nil && n != len(message) {
		return io.ErrShortWrite
	}
	return err
}

func inspectFailure(stderr io.Writer, message string) int {
	_ = inspectMessage(stderr, "starchart inspect: "+message+"\n")
	return 1
}

func writeInspection(ctx context.Context, r code.Inspection, jsonOutput bool, stdout, stderr io.Writer) int {
	if ctx.Err() != nil {
		return inspectFailure(stderr, "inspection canceled")
	}
	w := bufio.NewWriter(stdout)
	if err := renderInspection(w, r, jsonOutput); err != nil {
		return inspectFailure(stderr, "cannot write report")
	}
	if err := w.Flush(); err != nil {
		return inspectFailure(stderr, "cannot write report")
	}
	return 0
}

func renderInspection(w io.Writer, r code.Inspection, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	s := r.Scope
	if err := inspectionLine(w, "scope %s go=%s goos=%s goarch=%s tags=%s cgo=%s tests=%s\n", s.Module, s.GoVersion, s.GOOS, s.GOARCH, s.Tags, s.Cgo, s.Tests); err != nil {
		return err
	}
	if err := inspectionLine(w, "gaps %s\n", r.Gaps); err != nil {
		return err
	}
	for _, p := range r.Packages {
		if err := renderInspectionPackage(w, p); err != nil {
			return err
		}
	}
	return nil
}

func renderInspectionPackage(w io.Writer, p code.InspectionPackage) error {
	if err := inspectionLine(w, "package %s %s %s %s\n", p.Path, p.Name, p.Variant, p.ForTest); err != nil {
		return err
	}
	for _, f := range p.Files {
		if err := renderInspectionFile(w, f); err != nil {
			return err
		}
	}
	return nil
}

func renderInspectionFile(w io.Writer, f code.InspectionFile) error {
	if err := inspectionLine(w, "  file %s\n", f.Path); err != nil {
		return err
	}
	for _, imp := range f.Imports {
		if err := inspectionLine(w, "    import %s %s %s %s %s:%s\n", imp.Path, imp.Kind, imp.Module, imp.Replacement, imp.Line, imp.Column); err != nil {
			return err
		}
	}
	return nil
}

// inspectionLine gives every field the same escaping as the JSON report.
func inspectionLine(w io.Writer, format string, values ...any) error {
	fields := make([]any, len(values))
	for i, value := range values {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		fields[i] = string(data)
	}
	_, err := fmt.Fprintf(w, format, fields...)
	return err
}
