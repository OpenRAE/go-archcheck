package code

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func TestInspectAlternateModule(t *testing.T) {
	dir := inspectFixture(t, map[string]string{
		"go.mod":        "module example.com/m\n\ngo 1.27.0\n",
		"alternate.mod": "module example.com/other\n\ngo 1.27.0\n",
		"p.go":          "package m\n",
	})
	r, err := inspectWithLoader(t.Context(), dir, false, func(c *packages.Config, patterns ...string) ([]*packages.Package, error) {
		// Use the real driver's build flags: go/packages probes the Go version
		// with modules off, which rejects -modfile in inherited GOFLAGS.
		c.BuildFlags = []string{"-modfile=" + filepath.Join(dir, "alternate.mod")}
		return load(c, patterns...)
	})
	if !errors.Is(err, ErrInspectionIncomplete) || !cmp.Equal(r, Inspection{}) {
		t.Fatalf("inventory = %+v, error = %v", r, err)
	}
}

func TestInspectTestOnlyDirectories(t *testing.T) {
	for _, tests := range []bool{false, true} {
		t.Run(map[bool]string{false: "production", true: "tests"}[tests], func(t *testing.T) {
			dir := inspectFixture(t, map[string]string{
				"go.mod":                 "module example.com/m\n\ngo 1.27.0\n",
				"p.go":                   "package m\n",
				"internalonly/p_test.go": "package internalonly\nimport _ \"example.com/m\"\n",
				"externalonly/p_test.go": "package externalonly_test\nimport _ \"example.com/m\"\n",
			})
			r, err := Inspect(t.Context(), dir, tests)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"example.com/m": "production"}
			if tests {
				want["example.com/m/internalonly"] = "internal"
				want["example.com/m/externalonly_test"] = "external"
			}
			got := make(map[string]string)
			for _, p := range r.Packages {
				got[p.Path] = p.Variant
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Fatal(diff)
			}
		})
	}
}

func TestInspectOverlay(t *testing.T) {
	overlayRegression(t, func(t *testing.T, dir string) {
		t.Helper()
		checkSemanticBoundary(t, dir, ErrInspectionLoad)
		r, err := Inspect(t.Context(), dir, false)
		if !errors.Is(err, ErrInspectionLoad) || !cmp.Equal(r, Inspection{}) {
			t.Fatalf("inventory=%+v error=%v", r, err)
		}
	})
}

// overlayRegression supplies an overlay that adds an import to import-free source.
func overlayRegression(t *testing.T, check func(*testing.T, string)) {
	t.Helper()
	for _, saved := range []bool{false, true} {
		for _, spelling := range []string{"-overlay", "--overlay"} {
			for _, quote := range []string{"", "'", "\"", "bare", "adjacent"} {
				t.Run(map[bool]string{false: "environment", true: "saved"}[saved]+"/"+spelling+"/"+quote, func(t *testing.T) {
					dir := overlayFixture(t, saved, spelling, quote)
					check(t, dir)
				})
			}
		}
	}
}

func overlayFixture(t *testing.T, saved bool, spelling, quote string) string {
	t.Helper()
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\n",
		"z/z.go": "package z\n",
	})
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"replacement.go": "package m\nimport _ \"example.com/m/z\"\n"})
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(dir, "p.go"): filepath.Join(outside, "replacement.go")}})
	if err != nil {
		t.Fatal(err)
	}
	name := "overlay.json"
	if quote == "'" || quote == "\"" {
		name = "overlay file.json"
	}
	writeFiles(t, outside, map[string]string{name: string(overlay)})
	flags := spelling + "=" + filepath.Join(outside, name)
	switch quote {
	case "bare":
		flags = spelling
	case "adjacent":
		flags = "'-tags=safe'" + flags
	default:
		flags = quote + flags + quote
	}
	if saved {
		writeFiles(t, outside, map[string]string{"goenv": "GOFLAGS=" + flags + "\n"})
		t.Setenv("GOENV", filepath.Join(outside, "goenv"))
		if err := os.Unsetenv("GOFLAGS"); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Setenv("GOENV", "off")
		t.Setenv("GOFLAGS", flags)
	}
	return dir
}

func TestInspectRejectsOutsideSource(t *testing.T) {
	dir := outsideSourceFixture(t)
	checkSemanticBoundary(t, dir, ErrInspectionIncomplete)
	r, err := Inspect(t.Context(), dir, false)
	if !errors.Is(err, ErrInspectionIncomplete) || !cmp.Equal(r, Inspection{}) {
		t.Fatalf("inventory=%+v error=%v", r, err)
	}
}

func outsideSourceFixture(t *testing.T) string {
	t.Helper()
	dir := inspectFixture(t, map[string]string{
		"go.mod": "module example.com/m\n\ngo 1.27.0\n",
		"p.go":   "package m\n",
		"z/z.go": "package z\n",
	})
	outside := t.TempDir()
	writeFiles(t, outside, map[string]string{"private.go": "package m\nimport _ \"example.com/m/z\"\n"})
	if err := os.Symlink(filepath.Join(outside, "private.go"), filepath.Join(dir, "linked.go")); err != nil {
		t.Fatal(err)
	}
	return dir
}
