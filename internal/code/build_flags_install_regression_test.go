package code

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// installGo selects a Go installation that has the given go.env file.
// It links to the files of the installation that runs the test.
func installGo(t *testing.T, defaults string) {
	t.Helper()
	config, _, err := inspectionConfig(t.Context(), inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n"}), false)
	if err != nil {
		t.Fatal(err)
	}
	roots, err := load(&config, "runtime")
	if err != nil {
		t.Fatal(err)
	}
	source, target := filepath.Dir(filepath.Dir(roots[0].Dir)), t.TempDir()
	entries, err := os.ReadDir(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() == "go.env" {
			continue
		}
		if err := os.Symlink(filepath.Join(source, entry.Name()), filepath.Join(target, entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
	writeFiles(t, target, map[string]string{"go.env": "# Defaults\n" + defaults + "\n"})
	t.Setenv("GOROOT", target)
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
}

// TestRegressionInstallationOverlay covers an overlay in the go.env file of the Go installation.
// The go command uses that file last, also with GOENV=off.
func TestRegressionInstallationOverlay(t *testing.T) {
	dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n", "m.go": "package m\n", "overlay.json": "{}\n"})
	installGo(t, "GOFLAGS=-overlay="+filepath.Join(dir, "overlay.json"))
	if _, err := Load(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "source overlays") {
		t.Errorf("check with an overlay of the Go installation: %v", err)
	}
	if _, err := Inspect(t.Context(), dir, false); !errors.Is(err, ErrInspectionLoad) {
		t.Errorf("inspection with an overlay of the Go installation: %v", err)
	}
	// A process value or a saved value replaces the default, also an empty saved value.
	t.Setenv("GOFLAGS", "-tags=safe")
	if _, err := Load(t.Context(), dir); err != nil {
		t.Errorf("process value: %v", err)
	}
	writeFiles(t, dir, map[string]string{"goenv": "GOFLAGS=\n"})
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", filepath.Join(dir, "goenv"))
	if _, err := Load(t.Context(), dir); err != nil {
		t.Errorf("empty saved value: %v", err)
	}
}

// TestRegressionInstallationTags covers build tags in the go.env file of the Go installation.
func TestRegressionInstallationTags(t *testing.T) {
	for _, tc := range []struct {
		name, defaults string
		want           []string
	}{
		{"flags", "GOFLAGS=-tags=b,a", []string{"a", "b"}},
		{"hidden tags", "GOFIPS140=latest", nil},
		{"other setting", "GOPROXY=off", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := inspectFixture(t, map[string]string{"go.mod": "module example.com/m\n"})
			installGo(t, tc.defaults)
			r := Inspection{Gaps: []string{"goVersion", tagsSetting}}
			if err := addBuildSettings(t.Context(), dir, &r, load); err != nil {
				t.Fatal(err)
			}
			if !cmp.Equal(r.Scope.Tags, tc.want) || slices.Contains(r.Gaps, tagsSetting) != (tc.want == nil) {
				t.Errorf("tags = %#v, gaps = %q; want %#v", r.Scope.Tags, r.Gaps, tc.want)
			}
			if r.Scope.GoVersion == nil || *r.Scope.GoVersion != runtime.Version() {
				t.Errorf("goVersion = %v, want %s from a linked VERSION file", r.Scope.GoVersion, runtime.Version())
			}
		})
	}
}
