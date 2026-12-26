package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

const inspectUsage = "usage: starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector | -path FROM TO | -components [-component ID | -base FILE | [-edge FROM:TO] [-omit PATH:PATH | -model path]] | -suggest [-model path] | -snapshot REVISION [-model path] | -impact -base FILE (-package PATH | -symbol selector | -head FILE -revisions BASE:HEAD -changes FILE) | -report UNIT -revision REV [-bind JSON]...]"
const inspectHelp = inspectUsage + "\n" +
	"Inspect one Go build in the current module.\n" +
	"With no query, show packages and direct imports.\n" +
	"  -tests               Include separate test variants for inventory, -symbol, -path, -suggest or -report.\n" +
	"  -json                Write JSON. Each report has its own version.\n" +
	"  -symbol selector     Show a declaration and its uses in this module.\n" +
	"                       With -impact, propose a change to one exported function, method or type.\n" +
	"  -type selector       Check the value and pointer against -interface.\n" +
	"  -interface selector  Select the interface for -type.\n" +
	"  -path                Show one shortest import path and its source sites.\n" +
	"  -components          Show incoming and outgoing component dependencies for the production build.\n" +
	"  -component ID        With -components, show one component and its incoming and outgoing edges.\n" +
	"  -base FILE           With -components, show the changes since the component report in FILE.\n" +
	"                       With -impact, read the base snapshot from FILE.\n" +
	"  -edge FROM:TO        With -components, show one dependency and its shortest return path.\n" +
	"                       With -omit or -model, show this cycle before and after the trial.\n" +
	"  -omit PATH:PATH      With -components, try the build without one package import.\n" +
	"  -suggest             Show candidate layers and component owners.\n" +
	"  -model path          With -suggest, compare the packages with a local model.\n" +
	"                       With -snapshot, add the package owners of a local model.\n" +
	"                       With -components, try this model on the same build.\n" +
	"  -snapshot REVISION   Write a JSON snapshot with the commit ID of this checkout.\n" +
	"  -impact              Show the owners, importers, candidate tests and declaration uses of a change.\n" +
	"  -package PATH        With -impact, propose a change to one package in the base snapshot.\n" +
	"  -head FILE           With -impact, read the head snapshot from FILE.\n" +
	"  -revisions BASE:HEAD With -impact, give the commit IDs that the two snapshots must have.\n" +
	"  -changes FILE        With -impact, read the changed file names from FILE.\n" +
	"  -report UNIT         Write the import report of this module for starchart system.\n" +
	"  -revision REV        With -report, give the checkout revision of this module.\n" +
	"  -bind JSON           With -report, give the revision of one selected module. Repeat for each module.\n" +
	"Use -components without -tests or another query. It reads architecture/model.yaml.\n" +
	"Use only one of -component, -base and -edge.\n" +
	"Use only one of -omit and -model, without -component or -base. A trial changes no file.\n" +
	"Give the package with the import first in -omit. Use two package paths of this module.\n" +
	"Set GOOS, GOARCH and CGO_ENABLED for a trial. After an edit, run starchart and the tests.\n" +
	"For -components, write FILE with starchart inspect -components -json in the base checkout.\n" +
	"Each FILE must be a regular file below the current directory. Use forward slashes.\n" +
	"Use only letters, digits, _, . and - in each part of the name.\n" +
	"Set GOOS, GOARCH and CGO_ENABLED to the same values for both reports.\n" +
	"Use -snapshot and -impact without -tests or another query. Snapshots always include tests.\n" +
	"Write each snapshot with starchart inspect -snapshot REVISION in its checkout.\n" +
	"Write the changed names with git diff --name-only -z --no-renames BASE HEAD.\n" +
	"Use complete, different commit IDs. An impact report does not permit you to omit tests.\n" +
	"An impact report does not compare function bodies or type definitions, and it does not show compatibility.\n" +
	"Use import/path.Name or, for -symbol only, import/path.Receiver.Method.\n" +
	"Omit the pointer star. Use -type and -interface together without -tests.\n" +
	"Use -path alone with two package selectors after all flags.\n" +
	"Use a package path for production, also with -tests.\n" +
	"For a test variant, use -tests and PATH:VARIANT:FORTEST.\n" +
	"Use internal, external or recompiled for VARIANT.\n" +
	"Use the package path under test for FORTEST.\n" +
	"FROM must be in the module.\n" +
	"TO can also be a direct import of any package in the module, except C.\n" +
	"The search stops at packages outside the inventory.\n" +
	"Use -suggest without selectors. Give the model path relative to the module root.\n" +
	"Use -report with -revision and without -json or another query. It always writes JSON.\n" +
	"Set GOOS, GOARCH and CGO_ENABLED for -report.\n" +
	"REV is a full Git object ID. JSON is a -bind value of starchart system for consumer UNIT.\n" +
	"Without a binding, the report gives no provider revision and the system check reports a gap.\n" +
	"A gap identifies a limit of the evidence.\n"

var (
	errInspectArguments = errors.New("invalid arguments")
	errInspectBinding   = errors.New("invalid binding")
)

type inspectOptions struct {
	tests, json, path  bool
	suggest            bool
	model              string
	snapshot           string
	impact             bool
	pkg, head, changes string
	baseRev, headRev   string
	components         bool
	component, base    string
	edgeFrom, edgeTo   string
	trial              code.Trial
	symbol, typ, iface code.Selector
	from, to           code.InspectionSelector
	report             reportOptions
}

func parseInspect(args []string) (inspectOptions, error) {
	var opts inspectOptions
	flags := inspectFlags(&opts)
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return inspectOptions{}, flag.ErrHelp
		}
		return inspectOptions{}, errInspectArguments
	}
	if !opts.path && flags.NArg() != 0 {
		return inspectOptions{}, errInspectArguments
	}
	if err := validateInspectQueries(opts); err != nil {
		return inspectOptions{}, err
	}
	if opts.path {
		if err := parseInspectPath(flags.Args(), &opts); err != nil {
			return inspectOptions{}, err
		}
	}
	if err := opts.report.bind(); err != nil {
		return inspectOptions{}, err
	}
	return opts, nil
}

func inspectFlags(opts *inspectOptions) *flag.FlagSet {
	flags := flag.NewFlagSet("starchart inspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&opts.tests, "tests", false, "")
	flags.BoolVar(&opts.json, "json", false, "")
	flags.Func("symbol", "", func(value string) error {
		var err error
		opts.symbol, err = code.ParseSelector(value, true)
		return err
	})
	flags.Func("type", "", func(value string) error {
		var err error
		opts.typ, err = code.ParseSelector(value, false)
		return err
	})
	flags.Func("interface", "", func(value string) error {
		var err error
		opts.iface, err = code.ParseSelector(value, false)
		return err
	})
	flags.BoolVar(&opts.path, "path", false, "")
	flags.BoolVar(&opts.suggest, "suggest", false, "")
	flags.Func("model", "", func(value string) error {
		if strings.HasPrefix(value, "-") || !model.SafePath(value) {
			return errInspectArguments
		}
		opts.model = value
		return nil
	})
	flags.BoolVar(&opts.components, "components", false, "")
	impactFlags(flags, opts)
	reportFlags(flags, &opts.report)
	flags.Func("component", "", nonemptyFlag(&opts.component))
	flags.Func("base", "", nonemptyFlag(&opts.base))
	flags.Func("omit", "", func(value string) error {
		from, to, _ := strings.Cut(value, ":")
		if !code.InspectionSelectorPath(from) || !code.InspectionSelectorPath(to) {
			return errInspectArguments
		}
		opts.trial.OmitFrom, opts.trial.OmitTo = from, to
		return nil
	})
	flags.Func("edge", "", func(value string) error {
		from, to, _ := strings.Cut(value, ":")
		if from == "" || to == "" {
			return errInspectArguments
		}
		opts.edgeFrom, opts.edgeTo = from, to
		return nil
	})
	return flags
}

// reportFlags adds the flags of the import report query.
func reportFlags(flags *flag.FlagSet, opts *reportOptions) {
	flags.Func("report", "", validFlag(&opts.unit, model.ValidUnitID))
	flags.Func("revision", "", validFlag(&opts.revision, model.ValidRevision))
	flags.Func("bind", "", func(value string) error {
		opts.arguments = append(opts.arguments, value)
		return nil
	})
}

// impactFlags adds the flags of the snapshot and impact queries.
func impactFlags(flags *flag.FlagSet, opts *inspectOptions) {
	flags.Func("snapshot", "", validFlag(&opts.snapshot, model.ValidRevision))
	flags.BoolVar(&opts.impact, "impact", false, "")
	flags.Func("package", "", func(value string) error {
		if !code.InspectionSelectorPath(value) {
			return errInspectArguments
		}
		opts.pkg = value
		return nil
	})
	flags.Func("head", "", nonemptyFlag(&opts.head))
	flags.Func("changes", "", nonemptyFlag(&opts.changes))
	flags.Func("revisions", "", func(value string) error {
		base, head, _ := strings.Cut(value, ":")
		if !model.ValidRevision(base) || !model.ValidRevision(head) || base == head {
			return errInspectArguments
		}
		opts.baseRev, opts.headRev = base, head
		return nil
	})
}

func nonemptyFlag(dst *string) func(string) error {
	return validFlag(dst, func(value string) bool { return value != "" })
}

// validFlag keeps only a value that passes the check.
func validFlag(dst *string, check func(string) bool) func(string) error {
	return func(value string) error {
		if !check(value) {
			return errInspectArguments
		}
		*dst = value
		return nil
	}
}

func validateInspectQueries(opts inspectOptions) error {
	hasSymbol, hasType, hasInterface := opts.symbol != (code.Selector{}), opts.typ != (code.Selector{}), opts.iface != (code.Selector{})
	queries := 0
	// With -impact, -symbol selects a declaration in the snapshot.
	for _, active := range []bool{hasSymbol && !opts.impact, hasType || hasInterface, opts.path, opts.components, opts.suggest, opts.snapshot != "", opts.impact, opts.report.unit != ""} {
		if active {
			queries++
		}
	}
	if queries > 1 || hasType != hasInterface || opts.tests && (hasType || opts.components || opts.snapshot != "" || opts.impact) {
		return errInspectArguments
	}
	if opts.model != "" && !opts.suggest && !opts.components && opts.snapshot == "" {
		return errInspectArguments
	}
	if !validImpactInputs(opts) {
		return errInspectArguments
	}
	if err := opts.report.validate(opts.json); err != nil {
		return err
	}
	if err := validateTrial(opts); err != nil {
		return err
	}
	return validateComponentQueries(opts)
}

// trying reports whether a component query has a trial.
func (o *inspectOptions) trying() bool {
	return o.components && (o.trial.OmitFrom != "" || o.model != "")
}

// validateTrial permits one trial of the complete component report.
func validateTrial(opts inspectOptions) error {
	if opts.trial.OmitFrom != "" && (!opts.components || opts.model != "") {
		return errInspectArguments
	}
	if opts.trying() && (opts.component != "" || opts.base != "") {
		return errInspectArguments
	}
	return nil
}

// validImpactInputs requires a base snapshot with one package, one declaration or all head inputs.
func validImpactInputs(opts inspectOptions) bool {
	head := []string{opts.head, opts.changes, opts.headRev}
	given := len(slices.DeleteFunc(head, func(value string) bool { return value == "" }))
	if !opts.impact {
		return opts.pkg == "" && given == 0
	}
	proposals := 0
	for _, selected := range []bool{opts.pkg != "", opts.symbol != (code.Selector{})} {
		if selected {
			proposals++
		}
	}
	return opts.base != "" && (proposals == 1 && given == 0 || proposals == 0 && given == 3)
}

// validateComponentQueries permits one filter, base report or edge, only with -components.
// An impact query reads a base snapshot with the same flag.
func validateComponentQueries(opts inspectOptions) error {
	selected := 0
	for _, value := range []string{opts.component, opts.base, opts.edgeFrom} {
		if value != "" {
			selected++
		}
	}
	if selected > 1 || selected == 1 && !opts.components && (!opts.impact || opts.base == "") {
		return errInspectArguments
	}
	return nil
}

func parseInspectPath(args []string, opts *inspectOptions) error {
	if len(args) != 2 {
		return errInspectArguments
	}
	var err error
	opts.from, err = parseInspectSelector(args[0], opts.tests)
	if err != nil {
		return err
	}
	opts.to, err = parseInspectSelector(args[1], opts.tests)
	return err
}

func parseInspectSelector(value string, tests bool) (code.InspectionSelector, error) {
	parts := strings.Split(value, ":")
	if !code.InspectionSelectorPath(parts[0]) {
		return code.InspectionSelector{}, errInspectArguments
	}
	if len(parts) == 1 {
		return code.InspectionSelector{Path: parts[0], Variant: "production"}, nil
	}
	if !tests || len(parts) != 3 || !code.InspectionSelectorPath(parts[2]) {
		return code.InspectionSelector{}, errInspectArguments
	}
	switch parts[1] {
	case "internal", "external", "recompiled":
		return code.InspectionSelector{Path: parts[0], Variant: parts[1], ForTest: parts[2]}, nil
	default:
		return code.InspectionSelector{}, errInspectArguments
	}
}

func runInspect(ctx context.Context, args []string, fsys fs.FS, dir string, stdout, stderr io.Writer) int {
	opts, err := parseInspect(args)
	if err != nil {
		message := inspectHelp
		if !errors.Is(err, flag.ErrHelp) {
			message = "starchart inspect: " + err.Error() + "\n" + message
		}
		if err = inspectMessage(stderr, message); err != nil {
			return 1
		}
		return 2
	}
	if opts.components {
		return runInspectComponents(ctx, opts, fsys, dir, stdout, stderr)
	}
	render, err := inspectionRenderer(ctx, dir, opts)
	if err != nil {
		return inspectFailure(stderr, inspectionDiagnostic(err))
	}
	return writeInspection(ctx, render, stdout, stderr)
}

// inspectionDiagnostic returns a fixed message and never a raw loader error.
func inspectionDiagnostic(err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "inspection canceled"
	}
	if known, ok := errors.AsType[code.ComparisonError](err); ok {
		return known.Error()
	}
	for _, known := range []error{
		code.ErrInspectionRoot, code.ErrInspectionIncomplete, code.ErrInspectionNoMatch, code.ErrInspectionAmbiguous,
		code.ErrInspectionInterface, code.ErrInspectionSource, code.ErrInspectionTarget,
		code.ErrComponentsEmpty, code.ErrComponentUnknown, code.ErrComponentModule, code.ErrComponentNoOwner, code.ErrComponentEdge,
		code.ErrPackageImport, code.ErrImportScope, code.ErrImportReport, errInspectModel, errTrialModel,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return code.ErrInspectionLoad.Error()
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

func writeInspection(ctx context.Context, render func(io.Writer) error, stdout, stderr io.Writer) int {
	if ctx.Err() != nil {
		return inspectFailure(stderr, "inspection canceled")
	}
	w := bufio.NewWriter(stdout)
	if err := render(w); err != nil {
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
	if err := renderInspectionHeader(w, r.Scope, r.Gaps); err != nil {
		return err
	}
	return renderInspectionPackages(w, r.Packages)
}

func renderInspectionPackages(w io.Writer, packages []code.InspectionPackage) error {
	for _, p := range packages {
		if err := renderInspectionPackage(w, p); err != nil {
			return err
		}
	}
	return nil
}

func renderInspectionHeader(w io.Writer, s code.InspectionScope, gaps []string) error {
	if err := inspectionLine(w, "scope %s go=%s goos=%s goarch=%s tags=%s cgo=%s tests=%s\n", s.Module, s.GoVersion, s.GOOS, s.GOARCH, s.Tags, s.Cgo, s.Tests); err != nil {
		return err
	}
	return inspectionLine(w, "gaps %s\n", gaps)
}

func renderInspectionPath(w io.Writer, r code.InspectionPath, jsonOutput bool) error {
	if jsonOutput {
		return json.NewEncoder(w).Encode(r)
	}
	if err := renderInspectionHeader(w, r.Scope, r.Gaps); err != nil {
		return err
	}
	f, to := r.From, r.To
	if err := inspectionLine(w, "from %s %s %s %s\n", f.Path, f.Variant, f.ForTest, f.Kind); err != nil {
		return err
	}
	if err := inspectionLine(w, "to %s %s %s %s found=%s\n", to.Path, to.Variant, to.ForTest, to.Kind, r.Found); err != nil {
		return err
	}
	return renderInspectionSteps(w, r.Steps)
}

func renderInspectionSteps(w io.Writer, steps []code.InspectionStep) error {
	for _, step := range steps {
		to := step.To
		if err := inspectionLine(w, "  step %s %s %s %s at %s:%s:%s\n", to.Path, to.Variant, to.ForTest, to.Kind, step.File, step.Line, step.Column); err != nil {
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
