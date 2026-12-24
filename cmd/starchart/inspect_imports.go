package main

import (
	"context"
	"io"
	"runtime/debug"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

// reportOptions holds the caller facts of an import report. An empty unit selects a different query.
type reportOptions struct {
	unit, revision string
	arguments      []string
	bindings       map[string]model.Binding
}

// validate permits the other report flags only with a unit and its revision.
func (o *reportOptions) validate(json bool) error {
	if (o.unit == "") != (o.revision == "") || o.unit == "" && len(o.arguments) > 0 || o.unit != "" && json {
		return errInspectArguments
	}
	return nil
}

// bind indexes the bindings by original module after all flags are known.
func (o *reportOptions) bind() error {
	if o.unit == "" {
		return nil
	}
	o.bindings = make(map[string]model.Binding, len(o.arguments))
	for _, argument := range o.arguments {
		binding, err := model.ParseBinding([]byte(argument))
		if err != nil || binding.Consumer != o.unit || binding.Resolution.Kind != "go" {
			return errInspectBinding
		}
		if _, ok := o.bindings[binding.Resolution.Module]; ok {
			return errInspectBinding
		}
		o.bindings[binding.Resolution.Module] = *binding
	}
	return nil
}

func inspectImports(ctx context.Context, dir string, opts inspectOptions) (func(io.Writer) error, error) {
	header := model.ImportReport{
		Producer: model.Producer{Name: "starchart", Version: producerVersion(debug.ReadBuildInfo())},
		Unit:     opts.report.unit,
		Revision: opts.report.revision,
	}
	data, err := code.InspectImports(ctx, dir, opts.tests, header, opts.report.bindings)
	return func(w io.Writer) error {
		_, writeErr := w.Write(data)
		return writeErr
	}, err
}

func producerVersion(info *debug.BuildInfo, ok bool) string {
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return "devel"
	}
	return info.Main.Version
}
