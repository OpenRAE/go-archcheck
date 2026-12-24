package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
)

// fixtureModel is a valid model with no rules and no code to check.
const fixtureModel = `version: 1
module: example.com/m
system:
  id: m
  name: M
  description: A system.
people: []
external_systems: []
relationships: []
containers:
  - id: app
    name: App
    technology: Go
    description: The application.
layers:
  - id: core
    directory: internal/core
    description: The core.
    uses: []
    external: []
components: []
test_modules: []
rules: []
`

const fixtureRecord = "---\ndesign: 1\nissue: 1\ntitle: Start\n---\n"

func runCommand(t *testing.T, args []string, fsys fstest.MapFS) (status int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	status = run(context.Background(), args, fsys, ".", testEnv("http://unused.invalid"), &out, &errOut)
	return status, out.String(), errOut.String()
}

func TestRunNoFindings(t *testing.T) {
	fsys := fstest.MapFS{
		"architecture/model.yaml":              {Data: []byte(fixtureModel)},
		"architecture/designs/0001-start.md":   {Data: []byte(fixtureRecord)},
		"architecture/designs/notes/README.md": {Data: []byte("not a record")},
	}
	status, stdout, stderr := runCommand(t, []string{"-code=false"}, fsys)
	if status != 0 || stdout != "starchart: no findings\n" || stderr != "" {
		t.Errorf("run() = %d, %q, %q, want 0 and no findings", status, stdout, stderr)
	}
}

func TestRunFindings(t *testing.T) {
	fsys := fstest.MapFS{
		"architecture/model.yaml":          {Data: []byte(strings.Replace(fixtureModel, "version: 1", "version: 9", 1))},
		"architecture/designs/bad name.md": {Data: []byte(fixtureRecord)},
	}
	status, _, stderr := runCommand(t, nil, fsys)
	if status != 1 {
		t.Errorf("run() status = %d, want 1", status)
	}
	for _, want := range []string{`the value at "/version" breaks the schema`, "the file name is not NNNN-slug.md", "starchart: 2 findings"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

func TestRunErrors(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		fsys   fstest.MapFS
		status int
		stderr string
	}{
		{name: "unknown flag", args: []string{"-unknown"}, status: 2, stderr: "flag provided but not defined"},
		{name: "argument", args: []string{"extra"}, status: 2, stderr: "usage: starchart"},
		{name: "base model alone", args: []string{"-base-model", "x"}, status: 2, stderr: "usage: starchart"},
		{name: "missing model", fsys: fstest.MapFS{}, status: 1, stderr: "read the model"},
		{name: "bad model", fsys: fstest.MapFS{"architecture/model.yaml": {Data: []byte("version: [1\n")}}, status: 1, stderr: "decode the model"},
		{name: "unreadable designs", fsys: fstest.MapFS{
			"architecture/model.yaml": {Data: []byte(fixtureModel)},
			"architecture/designs":    {Data: []byte("a file, not a directory")},
		}, args: []string{"-code=false"}, status: 1, stderr: "list the design records"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, _, stderr := runCommand(t, tc.args, tc.fsys)
			if status != tc.status || !strings.Contains(stderr, tc.stderr) {
				t.Errorf("run() = %d, %q, want %d and %q", status, stderr, tc.status, tc.stderr)
			}
		})
	}
}

func TestRunBaseChange(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
	}{
		{name: "ordinary listing", listing: "architecture/designs/0001-start.md\n\n"},
		{name: "long line before existing record", listing: strings.Repeat("x", 70<<10) + "\narchitecture/designs/0001-start.md\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testRunBaseChange(t, tc.listing)
		})
	}
}

func testRunBaseChange(t *testing.T, listing string) {
	t.Helper()
	dir := t.TempDir()
	baseModel := filepath.Join(dir, "base.yaml")
	baseList := filepath.Join(dir, "base.txt")
	writeFile(t, baseModel, strings.Replace(fixtureModel, "internal/core", "internal/kernel", 1))
	writeFile(t, baseList, listing)
	fsys := fstest.MapFS{
		"architecture/model.yaml":            {Data: []byte(fixtureModel)},
		"architecture/designs/0001-start.md": {Data: []byte(fixtureRecord)},
	}
	args := []string{"-code=false", "-base-model", baseModel, "-base-designs", baseList}
	status, _, stderr := runCommand(t, args, fsys)
	if status != 1 || !strings.Contains(stderr, "adds no design record") || !strings.Contains(stderr, "starchart: 1 finding\n") {
		t.Errorf("run() = %d, %q, want 1 and a design-record finding", status, stderr)
	}
	fsys["architecture/designs/0002-move.md"] = &fstest.MapFile{Data: []byte("---\ndesign: 2\nissue: 1\ntitle: Move\n---\n")}
	if status, _, stderr := runCommand(t, args, fsys); status != 0 {
		t.Errorf("run() with a new record = %d, %q, want 0", status, stderr)
	}
}

func TestRunBaseErrors(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.yaml")
	bad := filepath.Join(dir, "bad.yaml")
	writeFile(t, good, fixtureModel)
	writeFile(t, bad, "unknown: 1\n")
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
	tests := []struct {
		name, model, list, stderr string
	}{
		{name: "missing base model", model: filepath.Join(dir, "none.yaml"), list: good, stderr: "read the base model"},
		{name: "bad base model", model: bad, list: good, stderr: "the base model"},
		{name: "missing list", model: good, list: filepath.Join(dir, "none.txt"), stderr: "read the base design record list"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, _, stderr := runCommand(t, []string{"-code=false", "-base-model", tc.model, "-base-designs", tc.list}, fsys)
			if status != 1 || !strings.Contains(stderr, tc.stderr) {
				t.Errorf("run() = %d, %q, want 1 and %q", status, stderr, tc.stderr)
			}
		})
	}
}

func TestRunReservations(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "reservations.txt")
	fsys := fstest.MapFS{
		"architecture/model.yaml":            {Data: []byte(fixtureModel)},
		"architecture/designs/0001-start.md": {Data: []byte(strings.Replace(fixtureRecord, "issue: 1", "issue: 3", 1))},
	}
	args := []string{"-code=false", "-reservations", list}
	tests := []struct {
		name, listing, stderr string
		status                int
	}{
		{name: "reserved", listing: "refs/tags/design/0001\ttag\tissue: 3\n", status: 0},
		{name: "empty", listing: "", status: 1, stderr: "design number 1 has no reservation tag design/0001"},
		{name: "other issue", listing: "refs/tags/design/0001\ttag\tissue: 2\n", status: 1, stderr: "the reservation tag design/0001 names issue 2, but the front matter states issue 3"},
		{name: "lightweight", listing: "refs/tags/design/0001\tcommit\tissue: 3\n", status: 1, stderr: "has no reservation tag"},
		{name: "malformed", listing: "refs/tags/design/0001 tag\n", status: 1, stderr: "starchart: " + list + ": line 1: want the reference name"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			writeFile(t, list, tc.listing)
			status, _, stderr := runCommand(t, args, fsys)
			if status != tc.status || !strings.Contains(stderr, tc.stderr) {
				t.Errorf("run() = %d, %q, want %d and %q", status, stderr, tc.status, tc.stderr)
			}
		})
	}
	status, _, stderr := runCommand(t, []string{"-code=false", "-reservations", filepath.Join(dir, "none.txt")}, fsys)
	if status != 1 || !strings.Contains(stderr, "read the reservations") {
		t.Errorf("run() with a missing file = %d, %q, want 1 and a read error", status, stderr)
	}
}

func TestRunCode(t *testing.T) {
	if testing.Short() {
		t.Skip("loads packages with the go command")
	}
	dir := "testdata/module"
	var out, errOut bytes.Buffer
	status := run(context.Background(), nil, os.DirFS(dir), dir, testEnv("http://unused.invalid"), &out, &errOut)
	want := "internal/core/core.go:8: no-env: use of os.Getenv breaks the rule: Code does not read the environment.\n\tfix: Pass the value in.\nstarchart: 1 finding\n"
	if status != 1 {
		t.Errorf("run() status = %d, want 1", status)
	}
	if diff := cmp.Diff(want, errOut.String()); diff != "" {
		t.Errorf("stderr mismatch (-want +got):\n%s", diff)
	}
}

func TestRunCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
	var out, errOut bytes.Buffer
	if status := run(ctx, nil, fsys, ".", testEnv("http://unused.invalid"), &out, &errOut); status != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "context canceled") {
		t.Errorf("run() = %d, %q, want 1 and a canceled context", status, errOut.String())
	}
}

func TestBaseNames(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
		want          []string
	}{
		{
			name:    "ordinary listing",
			listing: "architecture/designs/0001-a.md\n\narchitecture/designs/README.txt\n0001-a.md\n0002-b.md\n",
			want:    []string{"0001-a.md", "0002-b.md"},
		},
		{name: "empty listing"},
		{name: "whitespace-only listing", listing: " \t\r\n\t \n \t"},
		{
			name:    "CRLF and whitespace without final newline",
			listing: " \tarchitecture/designs/0001-a.md \t\r\n\r\n0002-b.md",
			want:    []string{"0001-a.md", "0002-b.md"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := baseNames([]byte(tc.listing))
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("baseNames() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func writeFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil { // #nosec G703 -- Test callers supply fixture paths under t.TempDir.
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestCheckCanceledBeforeCode(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	fsys := fstest.MapFS{
		"architecture/model.yaml":            {Data: []byte(fixtureModel)},
		"architecture/designs/0001-start.md": {Data: []byte(fixtureRecord)},
	}
	opts := options{model: "architecture/model.yaml", designs: "architecture/designs", code: true}
	got, err := check(ctx, opts, fsys, t.TempDir())
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Errorf("check() = %v, %v, want nil, context.Canceled", got, err)
	}
}

func TestRunCodeLoadError(t *testing.T) {
	fsys := fstest.MapFS{
		"architecture/model.yaml":            {Data: []byte(fixtureModel)},
		"architecture/designs/0001-start.md": {Data: []byte(fixtureRecord)},
	}
	var out, errOut bytes.Buffer
	status := run(t.Context(), nil, fsys, t.TempDir(), testEnv("http://unused.invalid"), &out, &errOut)
	if status != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), "read the go.mod file") {
		t.Errorf("run() = %d, %q, %q, want a module load error", status, out.String(), errOut.String())
	}
}

func TestMainHelpListsSubcommands(t *testing.T) {
	status, _, stderr := runCommand(t, []string{"-h"}, nil)
	if status != 2 {
		t.Fatalf("main help status = %d, want 2", status)
	}
	for _, command := range []string{"inspect", "view", "system", "reserve"} {
		if !strings.Contains(stderr, "starchart "+command) {
			t.Errorf("main help omitted %s: %s", command, stderr)
		}
	}
}

func TestMainHelpIncludesReports(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"extra"}, {"-base-model", "base.yaml"}, {"-unknown"}} {
		status, out, stderr := runCommand(t, args, nil)
		if status != 2 || out != "" || !strings.Contains(stderr, viewUsage) || !strings.Contains(stderr, inspectUsage) || !strings.Contains(stderr, reserveUsage) || !strings.Contains(stderr, "usage: starchart system -model FILE") {
			t.Fatalf("%v: %d %q %q", args, status, out, stderr)
		}
	}
}

type moduleErrorWriter struct{}

func (moduleErrorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type shortSuccessWriter struct{}

func (shortSuccessWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestMainModuleSuccessWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  io.Writer
		want int
	}{
		{name: "successful write", out: io.Discard, want: 0},
		{name: "write error", out: moduleErrorWriter{}, want: 1},
		{name: "short write", out: shortSuccessWriter{}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}, "architecture/designs/0001-start.md": {Data: []byte(fixtureRecord)}}
			if got := run(t.Context(), []string{"-code=false"}, fsys, ".", environment{}, tc.out, &stderr); got != tc.want {
				t.Errorf("run() = %d, want %d", got, tc.want)
			}
			if tc.want == 0 && stderr.Len() != 0 {
				t.Errorf("unexpected diagnostic: %s", stderr.String())
			}
			if tc.want == 1 && !strings.Contains(stderr.String(), "write output") {
				t.Errorf("missing write diagnostic: %s", stderr.String())
			}
		})
	}
}
