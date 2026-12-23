package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestInspectCommandsRejectOutsideSource(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", "off")
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\n")
	writeFile(t, filepath.Join(dir, "p.go"), "package m\n")
	if err := os.Mkdir(filepath.Join(dir, "private_marker"), 0o750); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "private_marker", "p.go"), "package private_marker\n")
	outside := filepath.Join(t.TempDir(), "private.go")
	writeFile(t, outside, "package m\nimport _ \"example.com/m/private_marker\"\n")
	if err := os.Symlink(outside, filepath.Join(dir, "linked.go")); err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(fixtureModel)}}
	for _, args := range [][]string{nil, {"inspect", "-json"}} {
		var out, errOut bytes.Buffer
		status := run(t.Context(), args, fsys, dir, testEnv(""), &out, &errOut)
		if status != 1 || out.Len() != 0 || errOut.Len() == 0 || strings.Contains(errOut.String(), "private_marker") || strings.Contains(errOut.String(), outside) {
			t.Fatalf("run(%v)=%d %q %q", args, status, out.String(), errOut.String())
		}
	}
}

func TestInspectCommandsRejectOverlay(t *testing.T) {
	for _, spelling := range []string{"-overlay=", "--overlay="} {
		t.Run(spelling, func(t *testing.T) {
			t.Setenv("GOWORK", "off")
			t.Setenv("GOPROXY", "off")
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "internal", "core"), 0o750); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/m\n\ngo 1.27.0\n")
			writeFile(t, filepath.Join(dir, "internal", "core", "p.go"), "package core\n")
			outside := t.TempDir()
			replacement := filepath.Join(outside, "replacement.go")
			writeFile(t, replacement, "package core\nimport _ \"os\"\n")
			overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(dir, "internal", "core", "p.go"): replacement}})
			if err != nil {
				t.Fatal(err)
			}
			name := filepath.Join(outside, "overlay.json")
			writeFile(t, name, string(overlay))
			t.Setenv("GOFLAGS", spelling+name)
			fsys := fstest.MapFS{"architecture/model.yaml": {Data: []byte(strings.Replace(fixtureModel, "rules: []", "rules:\n  - id: no-os\n    description: No OS dependency.\n    scope:\n      layers: [core]\n      test_files: false\n    forbid_imports: [os]\n    fix: Remove the import.", 1))}}
			for _, command := range []struct {
				args       []string
				diagnostic string
			}{
				{nil, "source overlays in GOFLAGS are not supported"},
				{[]string{"inspect", "-json"}, "check the Go build and its dependencies"},
			} {
				var out, errOut bytes.Buffer
				status := run(t.Context(), command.args, fsys, dir, testEnv(""), &out, &errOut)
				if status != 1 || out.Len() != 0 || !strings.Contains(errOut.String(), command.diagnostic) {
					t.Fatalf("run(%v)=%d %q %q", command.args, status, out.String(), errOut.String())
				}
			}
		})
	}
}
