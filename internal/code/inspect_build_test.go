package code

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/tools/go/packages"
)

func TestBuildTags(t *testing.T) {
	for _, tc := range []struct {
		env   []string
		want  []string
		fails bool
	}{
		{env: nil, want: []string{}},
		{env: []string{"GOFLAGS=-mod=mod -trimpath"}, want: []string{}},
		{env: []string{"GOFLAGS=-tags=b,a,,b"}, want: []string{"a", "b"}},
		{env: []string{"GOFLAGS=-tags=a --tags=b"}, want: []string{"b"}},
		{env: []string{"GOFLAGS=-tags=a -tags="}, want: []string{}},
		{env: []string{`GOFLAGS='-tags=b a'`}, want: []string{"a", "b"}},
		{env: []string{`GOFLAGS="-tags='a,b'"`}, want: []string{"a,b"}},
		{env: []string{`GOFLAGS="-tags='a b"`}, fails: true},
		{env: []string{`GOFLAGS='-tags=a`}, fails: true},
		// These settings add build tags that no -tags list shows.
		{env: []string{"GOFLAGS=-tags=a -race"}},
		{env: []string{"GOFLAGS=--race=false"}},
		{env: []string{"GOFLAGS=-msan"}},
		{env: []string{"GOFLAGS=-asan"}},
		{env: []string{"GOFLAGS=-compiler=gccgo"}},
		{env: []string{"GOEXPERIMENT=private-marker"}},
		{env: []string{"GOFIPS140=latest"}},
		{env: []string{"GOAMD64=v3"}},
		{env: []string{"GOARM64=v9.0"}},
		{env: []string{"GOAMD64=", "GOEXPERIMENT="}, want: []string{}},
	} {
		got, err := buildTags(append([]string{"GOENV=off"}, tc.env...), t.TempDir())
		if (err != nil) != tc.fails || !cmp.Equal(got, tc.want) {
			t.Errorf("buildTags(%q) = %#v, %v; want %#v", tc.env, got, err, tc.want)
		}
	}
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"goenv": "GOAMD64=v3\n"})
	saved := "GOENV=" + filepath.Join(dir, "goenv")
	if got, err := buildTags([]string{saved}, t.TempDir()); err != nil || got != nil {
		t.Errorf("saved level = %#v, %v; want unknown tags", got, err)
	}
	if got, err := buildTags([]string{"GOENV=" + dir}, t.TempDir()); err == nil || got != nil {
		t.Errorf("unreadable settings = %#v, %v", got, err)
	}
}

func TestToolchainVersion(t *testing.T) {
	for content, want := range map[string]string{
		"go1.27.5\ntime 2026-12-04T21:51:27Z\n": "go1.27.5",
		"go1.28rc1":                             "go1.28rc1",
		"devel private-marker\n":                "",
		"\ngo1.27.5\n":                          "",
		"":                                      "",
	} {
		root := t.TempDir()
		writeFiles(t, root, map[string]string{"VERSION": content})
		if got := toolchainVersion(root); got != want {
			t.Errorf("VERSION %q = %q, want %q", content, got, want)
		}
	}
	if got := toolchainVersion(t.TempDir()); got != "" {
		t.Errorf("absent VERSION = %q", got)
	}
}

func TestBuildSettings(t *testing.T) {
	dir := componentFixture(t)
	t.Setenv("GOFLAGS", "-tags=b,a")
	r, err := Inspect(t.Context(), dir, false)
	if err != nil {
		t.Fatal(err)
	}
	gaps := append([]string{}, r.Gaps...)
	if err := addBuildSettings(t.Context(), dir, &r, load); err != nil {
		t.Fatal(err)
	}
	if r.Scope.GoVersion == nil || *r.Scope.GoVersion != runtime.Version() || !cmp.Equal(r.Scope.Tags, []string{"a", "b"}) {
		t.Errorf("settings = %+v", r.Scope)
	}
	if diff := cmp.Diff([]string{"goarch", "goos"}, r.Gaps); diff != "" {
		t.Error(diff)
	}

	// Failed evidence leaves both settings unknown.
	t.Setenv("GOFLAGS", "-tags=a -race")
	r.Scope.GoVersion, r.Scope.Tags, r.Gaps = nil, nil, append([]string{}, gaps...)
	failed := func(*packages.Config, ...string) ([]*packages.Package, error) {
		return nil, errors.New("private-marker")
	}
	if err := addBuildSettings(t.Context(), dir, &r, failed); err != nil || r.Scope.GoVersion != nil || r.Scope.Tags != nil || !cmp.Equal(r.Gaps, gaps) {
		t.Errorf("failed evidence = %+v, %v", r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	canceled := func(*packages.Config, ...string) ([]*packages.Package, error) { cancel(); return nil, nil }
	if err := addBuildSettings(ctx, dir, &r, canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled query = %v", err)
	}
}

// TestInstallationTags covers build tags in the go.env file of the Go installation.
func TestInstallationTags(t *testing.T) {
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
