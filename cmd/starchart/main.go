// Command starchart checks a Go module against its architecture model.
//
// All forms use the module root as the working directory.
//
//	starchart [-model path] [-designs dir] [-base-model path] [-base-designs path] [-reservations path] [-code=false]
//	starchart view [-model path] [-format html|json] [-observed [-tests] [-path FROM TO]]
//	starchart reserve -repo owner/name -issue N [-designs dir]
//	starchart inspect [-tests] [-json] [-symbol selector | -type selector -interface selector | -path FROM TO | -components [-component ID | -base FILE | [-edge FROM:TO] [-omit PATH:PATH | -model path]] | -suggest [-model path] | -snapshot REVISION [-model path] | -impact -base FILE (-package PATH | -symbol selector | -head FILE -revisions BASE:HEAD -changes FILE) | -report UNIT -revision REV [-bind JSON]...]
//	starchart system -model FILE [-format text|json] [-report UNIT=FILE]... [-expect UNIT=REV]... [-bind JSON]...
//
// The command checks the model, design records, and Go packages. The path and
// method rules of model version 2 use only the active Go build. The
// -code=false flag skips the package check. The -base-model and -base-designs
// flags must appear together. They require a record with a new design
// number for a structural change. The base design list has one file name per
// line, as "git ls-tree --name-only" prints them. With -reservations, the
// checker reads a local list of tags. Each record then needs the number of its
// issue, or a tag that reserves its number for its issue.
//
// The view command writes declared architecture as offline HTML or versioned JSON
// on stdout. By default, it reads only the model and does not load Go code or
// design records. With -observed, it loads one Go build and adds its imports,
// findings and, with -path, one shortest import path. Findings and an unreachable
// pair give status 0. Missing evidence gives status 1 and no report.
//
// The reserve command uses GH_TOKEN to create a reservation tag in GitHub.
// The token needs write access to the repository contents.
//
// The inspect command reports packages and direct imports of one Go build.
// The -components query reads the architecture model. It counts the direct
// neighbors of each component in the production build and gives the import sites.
// Use -component with a component ID to show one component and its edges.
// Use -base with a component report to show the changes since that report. Use
// -edge to show one component dependency and its shortest return path. Use -omit
// or -model to try the build without one package import or with a second model.
// The -suggest query reads a model only with -model.
// The -snapshot query writes the packages, tests and owners of one checkout with
// its commit ID. The -impact query reads such snapshots. It shows the owners,
// importers and candidate tests of one proposed package, or of the packages that
// changed between two commits. It also shows the uses of changed exported
// functions, methods and types, or with -symbol, of one proposed declaration. It
// runs neither Git nor tests.
// Use -symbol to select a declaration and its module uses. Use -type with
// -interface to check value and pointer satisfaction.
//
// See docs/model.md for selectors, report fields, evidence limits and diagnostics.
//
// The -tests flag includes separate test variants, and -json selects JSON.
// The -path flag requires two exact package selectors and shows one shortest
// directed import path with a physical source site per step. Production uses
// a package path; test variants use PATH:VARIANT:FORTEST with -tests.
//
// The -suggest flag groups packages into candidate layers and components. It
// shows declared owners, ownership gaps and unresolved packages. It writes no
// model and gives no permissions.
//
// Each JSON report has its own version. See docs/model.md.
// External packages can terminate a path but cannot supply outgoing edges.
//
// The check exits with status 0 when it has no findings. It exits with
// status 1 when it reports findings or an error. The reserve command exits
// with status 0 when it prints the reserved number and status 1 on error.
// Inspection exits with status 0 for a complete report and 1 on error.
// Present but unreachable endpoints give found=false with status 0.
// All forms use status 2 for a usage error or a request for help.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path"
	"slices"
	"strings"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
	"github.com/autarchy-ai/starchart/internal/record"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	env := environment{getenv: os.Getenv, api: gitHubAPI}
	status := run(ctx, os.Args[1:], os.DirFS("."), ".", env, os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}

// defaultModel is the path of the model from the module root.
const defaultModel = "architecture/model.yaml"

// options are the parsed command-line flags.
type options struct {
	model        string
	designs      string
	baseModel    string
	baseDesigns  string
	reservations string
	code         bool
}

// environment is the input of the command from the process, other than the
// arguments and the files.
type environment struct {
	getenv func(string) string
	api    string // the base URL of the GitHub REST API
}

// run executes the command on the module in dir, which fsys also reads, and
// returns its exit status. A failed write to the output streams has no
// recovery, so the exit status alone reports it.
func run(ctx context.Context, args []string, fsys fs.FS, dir string, env environment, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "system" {
		return runSystem(ctx, args[1:], dir, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "view" {
		return runView(ctx, args[1:], fsys, dir, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "inspect" {
		return runInspect(ctx, args[1:], fsys, dir, stdout, stderr)
	}
	if len(args) > 0 && args[0] == "reserve" {
		return runReserve(ctx, args[1:], fsys, env, stdout, stderr)
	}
	opts, ok := parse(args, stderr)
	if !ok {
		return 2
	}
	findings, err := check(ctx, opts, fsys, dir)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "starchart: %v\n", err)
		return 1
	}
	if len(findings) > 0 {
		writeFindings(stderr, findings)
		return 1
	}
	if err := writeComplete(stdout, []byte("starchart: no findings\n")); err != nil {
		_, _ = fmt.Fprintf(stderr, "starchart: write output: %v\n", err)
		return 1
	}
	return 0
}

func parse(args []string, stderr io.Writer) (options, bool) {
	var opts options
	flags := flag.NewFlagSet("starchart", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "usage: starchart [-model path] [-designs dir] [-base-model path -base-designs path] [-reservations path] [-code=false]")
		_, _ = fmt.Fprintln(stderr, viewUsage)
		_, _ = fmt.Fprintln(stderr, reserveUsage)
		_, _ = fmt.Fprintln(stderr, inspectUsage)
		_, _ = fmt.Fprintln(stderr, "usage: starchart system -model FILE [-format text|json] [-report UNIT=FILE]... [-expect UNIT=REV]... [-bind JSON]...")
		flags.PrintDefaults()
	}
	flags.StringVar(&opts.model, "model", defaultModel, "the path of the architecture model")
	flags.StringVar(&opts.designs, "designs", "architecture/designs", "the directory of the design records")
	flags.StringVar(&opts.baseModel, "base-model", "", "the path of the model at the base revision")
	flags.StringVar(&opts.baseDesigns, "base-designs", "", "a file that lists the design record names at the base revision")
	flags.StringVar(&opts.reservations, "reservations", "", "a file that lists the reservation tags of design numbers")
	flags.BoolVar(&opts.code, "code", true, "Check Go packages. Version 2 path and method rules use only the active build.")
	if err := flags.Parse(args); err != nil {
		return options{}, false
	}
	if flags.NArg() != 0 || (opts.baseModel == "") != (opts.baseDesigns == "") {
		_, _ = fmt.Fprintln(stderr, "usage: starchart [-model path] [-designs dir] [-base-model path -base-designs path] [-reservations path] [-code=false]")
		_, _ = fmt.Fprintln(stderr, reserveUsage)
		_, _ = fmt.Fprintln(stderr, viewUsage)
		_, _ = fmt.Fprintln(stderr, inspectUsage)
		_, _ = fmt.Fprintln(stderr, "usage: starchart system -model FILE [-format text|json] [-report UNIT=FILE]... [-expect UNIT=REV]... [-bind JSON]...")
		return options{}, false
	}
	return opts, true
}

// check returns the findings of the model, the design records and the code.
// It checks the semantics of the model only when the model meets the schema,
// and the code only when the model has no defect. Findings of the design
// records do not stop the code check.
func check(ctx context.Context, opts options, fsys fs.FS, dir string) ([]finding.Finding, error) {
	m, findings, err := validatedModel(fsys, opts.model)
	if err != nil {
		return nil, err
	}
	validModel := len(findings) == 0
	recordFindings, err := checkRecords(fsys, opts)
	if err != nil {
		return nil, err
	}
	findings = append(findings, recordFindings...)
	if m != nil && opts.baseModel != "" {
		changeFindings, changeErr := checkChange(fsys, opts, m)
		if changeErr != nil {
			return nil, changeErr
		}
		findings = append(findings, changeFindings...)
	}
	if !validModel || !opts.code {
		return finding.Sort(findings), nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	g, err := code.Load(ctx, dir)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	findings = append(findings, code.Check(m, opts.model, g)...)
	active, err := code.CheckActive(ctx, dir, m)
	if err != nil {
		return nil, err
	}
	return finding.Sort(append(findings, active...)), nil
}

// checkChange compares the model with the base model. The base files can sit
// outside the module, so it reads them by their operating system paths.
func checkChange(fsys fs.FS, opts options, head *model.Model) ([]finding.Finding, error) {
	data, err := os.ReadFile(opts.baseModel)
	if err != nil {
		return nil, fmt.Errorf("read the base model: %w", err)
	}
	base, baseFindings, err := model.Parse(data, opts.baseModel)
	if err != nil {
		return nil, fmt.Errorf("the base model: %w", err)
	}
	if len(baseFindings) > 0 {
		return nil, fmt.Errorf("the base model breaks the schema: %s", baseFindings[0].Message)
	}
	listing, err := os.ReadFile(opts.baseDesigns)
	if err != nil {
		return nil, fmt.Errorf("read the base design record list: %w", err)
	}
	headNames, err := record.Names(fsys, opts.designs)
	if err != nil {
		return nil, err
	}
	return record.CheckChange(base, head, baseNames(listing), headNames, opts.model)
}

// baseNames returns the record file names in the whole listing with one path
// on each line and no line length limit. Blank lines and paths that are not
// Markdown files do not count.
func baseNames(listing []byte) []string {
	var names []string
	for line := range bytes.SplitSeq(listing, []byte("\n")) {
		name := path.Base(strings.TrimSpace(string(line)))
		if strings.HasSuffix(name, ".md") && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// checkRecords returns the findings of the design records. With
// -reservations, it reads the reservations file by its operating system path
// and checks the number of each record against its issue and the tags.
func checkRecords(fsys fs.FS, opts options) ([]finding.Finding, error) {
	var reservations map[int]int
	if opts.reservations != "" {
		data, err := os.ReadFile(opts.reservations)
		if err != nil {
			return nil, fmt.Errorf("read the reservations: %w", err)
		}
		if reservations, err = record.ParseReservations(data); err != nil {
			return nil, fmt.Errorf("%s: %w", opts.reservations, err)
		}
	}
	return record.Check(fsys, opts.designs, reservations)
}

// readModel reads and parses the model. It returns no model, and the
// findings, when the model breaks the schema.
func readModel(fsys fs.FS, name string) (*model.Model, []finding.Finding, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, nil, fmt.Errorf("read the model: %w", err)
	}
	m, findings, err := model.Parse(data, name)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	return m, findings, nil
}

// writeFindings writes the escaped findings and their number. The exit status
// of the caller reports a failed write, because every finding gives status 1.
func writeFindings(w io.Writer, findings []finding.Finding) {
	for _, f := range findings {
		if err := writeComplete(w, []byte(safeFinding(f)+"\n")); err != nil {
			return
		}
	}
	_, _ = fmt.Fprintf(w, "starchart: %d %s\n", len(findings), plural(len(findings), "finding", "findings"))
}

// plural returns one when n is 1, and many otherwise.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// writeComplete delivers output once and detects writers that silently truncate it.
func writeComplete(w io.Writer, data []byte) error {
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}

// validatedModel applies the complete schema and semantic boundary for both commands.
func validatedModel(fsys fs.FS, name string) (*model.Model, []finding.Finding, error) {
	m, findings, err := readModel(fsys, name)
	if err == nil && m != nil {
		findings = append(findings, model.Validate(m, name)...)
	}
	return m, finding.Sort(findings), err
}
