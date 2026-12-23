package code

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// These tests must also compile on the base revision, so they use only Load, Inspect and local helpers.

func goFlagsFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"go.mod": "module example.com/m\n", "m.go": "package m\n", "overlay.json": "{}\n"})
	t.Setenv("GOENV", "off")
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOTOOLCHAIN", "local")
	return dir
}

func overlayFlags(dir string) string {
	return "GOFLAGS=-overlay=" + filepath.Join(dir, "overlay.json") + "\n"
}

func checkOverlayRefused(t *testing.T, dir string) {
	t.Helper()
	if _, err := Load(t.Context(), dir); err == nil || !strings.Contains(err.Error(), "source overlays") {
		t.Errorf("check with an overlay: %v", err)
	}
	if _, err := Inspect(t.Context(), dir, false); !errors.Is(err, ErrInspectionLoad) {
		t.Errorf("inspection with an overlay: %v", err)
	}
}

func checkLoadAccepted(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := Load(t.Context(), dir); err != nil {
		t.Errorf("%s: %v", name, err)
	}
}

// installGo selects a Go installation that has the given go.env file.
// It links to the files of the installation that runs the test.
func installGo(t *testing.T, defaults string) {
	t.Helper()
	roots, err := packages.Load(&packages.Config{Context: t.Context(), Mode: packages.NeedName | packages.NeedFiles}, "runtime")
	if err != nil || len(roots) != 1 || roots[0].Dir == "" {
		t.Fatalf("find the Go installation: %v", err)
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
}

// TestRegressionEmptyGoFlagsUsesSavedOverlay covers an empty process value.
// The go command then uses the saved flags, so a saved overlay must stop the check.
func TestRegressionEmptyGoFlagsUsesSavedOverlay(t *testing.T) {
	dir := goFlagsFixture(t)
	t.Setenv("GOENV", filepath.Join(dir, "goenv"))
	writeFiles(t, dir, map[string]string{"goenv": overlayFlags(dir)})
	checkOverlayRefused(t, dir)
	writeFiles(t, dir, map[string]string{"goenv": "GOFLAGS=-tags=safe\n"})
	checkLoadAccepted(t, dir, "saved tags")
}

// TestRegressionInstallationOverlay covers an overlay in the go.env file of the Go installation.
// The go command uses that file last, also with GOENV=off.
func TestRegressionInstallationOverlay(t *testing.T) {
	dir := goFlagsFixture(t)
	installGo(t, overlayFlags(dir))
	checkOverlayRefused(t, dir)

	// A process value or a saved value replaces the default, also an empty saved value.
	t.Setenv("GOFLAGS", "-tags=safe")
	checkLoadAccepted(t, dir, "process value")
	writeFiles(t, dir, map[string]string{"goenv": "GOFLAGS=\n"})
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOENV", filepath.Join(dir, "goenv"))
	checkLoadAccepted(t, dir, "empty saved value")
}
