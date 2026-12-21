package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// TestRegressionRunCanceledDuringLoad waits until a package driver starts,
// then cancels the command. Cancellation must stop the load and fail the check.
func TestRegressionRunCanceledDuringLoad(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\n")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "started")
	t.Setenv("GOPACKAGESDRIVER", exe)
	t.Setenv("STARCHART_LOAD_MARKER", marker)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
	var out, errOut bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- run(ctx, nil, fsys, dir, testEnv("http://unused.invalid"), &out, &errOut)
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
