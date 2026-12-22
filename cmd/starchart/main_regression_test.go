package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestRegressionRunCanceledDuringLoad waits until a package driver starts,
// then cancels the command. Cancellation must stop the load and fail the check.
func TestRegressionRunCanceledDuringLoad(t *testing.T) {
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Skip("package driver uses a POSIX shell")
	}
	driver := filepath.Join(dir, "driver.sh")
	script := `#!/bin/sh
cat >/dev/null
: > "$STARCHART_LOAD_MARKER"
sleep 1
printf '{"Compiler":"gc","Arch":"%s"}' "$STARCHART_LOAD_ARCH"
`
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m\n\ngo 1.27.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// The local package driver must be executable by the test user.
	if err := os.WriteFile(driver, []byte(script), 0o700); err != nil { // #nosec G306 -- executable test fixture in t.TempDir.
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "started")
	t.Setenv("GOPACKAGESDRIVER", driver)
	t.Setenv("STARCHART_LOAD_MARKER", marker)
	t.Setenv("STARCHART_LOAD_ARCH", runtime.GOARCH)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(regressionModuleModel)}}
	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, nil, fsys, dir, environment{}, &out, &errOut)
	}()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case status := <-done:
			t.Fatalf("run returned %d before the driver started: %s", status, errOut.String())
		case <-deadline.C:
			t.Fatal("package driver did not start")
		case <-tick.C:
		}
	}
	cancel()
	select {
	case status := <-done:
		if status != 1 || !strings.Contains(errOut.String(), "context canceled") || out.Len() != 0 {
			t.Errorf("run() = %d, %q, %q, want 1, empty stdout, and context canceled", status, out.String(), errOut.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("command did not stop after cancellation")
	}
}

// TestRegressionBaseNamesReadsWholeListing checks that long lines do not
// truncate the base design record names before the model comparison.
func TestRegressionBaseNamesReadsWholeListing(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
	}{
		{
			name:    "long line before existing record",
			listing: "0001-a.md\n" + strings.Repeat("x", 70<<10) + "\narchitecture/designs/0002-b.md\n",
		},
		{
			name:    "long record path",
			listing: strings.Repeat("x", 70<<10) + "/0001-a.md\n0002-b.md\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := baseNames([]byte(tc.listing))
			if diff := cmp.Diff([]string{"0001-a.md", "0002-b.md"}, got); diff != "" {
				t.Errorf("baseNames() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

const regressionModuleModel = `version: 1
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

type regressionModuleErrorWriter struct{}

func (regressionModuleErrorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

type shortSuccessWriter struct{}

func (shortSuccessWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestRegressionModuleSuccessWrite(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  io.Writer
		want int
	}{
		{name: "successful write", out: io.Discard, want: 0},
		{name: "write error", out: regressionModuleErrorWriter{}, want: 1},
		{name: "short write", out: shortSuccessWriter{}, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer
			fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(regressionModuleModel)}, "architecture/designs/0001-start.md": {Data: []byte("---\ndesign: 1\nissue: 1\ntitle: Start\n---\n")}}
			if got := run(t.Context(), []string{"-code=false"}, fsys, ".", environment{}, tc.out, &stderr); got != tc.want {
				t.Errorf("run() = %d, want %d", got, tc.want)
			}
			if stderr.Len() != 0 {
				t.Errorf("unexpected diagnostic: %s", stderr.String())
			}
		})
	}
}
