package code

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestSplitGoFlags(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
		bad   bool
	}{
		{" \t\r\n", nil, false},
		{"-tags=a\t--overlay=x", []string{"-tags=a", "--overlay=x"}, false},
		{`'-overlay=a b' "--overlay=c d"`, []string{"-overlay=a b", "--overlay=c d"}, false},
		{`'-tags=a'--overlay=x`, []string{"-tags=a", "--overlay=x"}, false},
		{`-ldflags='a b'`, []string{"-ldflags='a", "b'"}, false},
		{`'' ""`, []string{"", ""}, false},
		{`'-ldflags=back\slash "quoted"'`, []string{`-ldflags=back\slash "quoted"`}, false},
		{"-tags=a\v--overlay=x", []string{"-tags=a\v--overlay=x"}, false},
		{`'-overlay=x`, nil, true},
		{`-tags=a "unterminated`, nil, true},
	} {
		got, err := splitGoFlags(tc.input)
		if (err != nil) != tc.bad || !cmp.Equal(got, tc.want) {
			t.Errorf("split(%q)=%q, %v; want %q bad=%t", tc.input, got, err, tc.want, tc.bad)
		}
	}
}

func TestBuildFlags(t *testing.T) {
	t.Setenv("GOENV", "off")
	for _, flags := range []string{"", `'-ldflags=-X main.message= --overlay=literal'`, "-tags=safe"} {
		t.Setenv("GOFLAGS", flags)
		if err := checkBuildFlags(t.Context(), t.TempDir(), nil); err != nil {
			t.Fatalf("flags %q: %v", flags, err)
		}
	}
	for _, flags := range []string{`'-tags=unterminated`, `"--overlay=unterminated`} {
		t.Setenv("GOFLAGS", flags)
		if err := checkBuildFlags(t.Context(), t.TempDir(), nil); err == nil || !strings.Contains(err.Error(), "unterminated") {
			t.Fatalf("flags %q: %v", flags, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := checkBuildFlags(ctx, t.TempDir(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	if err := checkBuildFlags(t.Context(), t.TempDir(), []string{"GOENV=" + t.TempDir()}); err == nil {
		t.Fatal("accepted unreadable GOENV path")
	}
	if err := checkBuildFlags(t.Context(), t.TempDir(), []string{"GOENV=" + filepath.Join(t.TempDir(), "missing")}); err != nil {
		t.Fatalf("missing GOENV file: %v", err)
	}
}

func TestBuildFlagsProcessOverridesSaved(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"goenv": "GOFLAGS=--overlay=private-marker\n"})
	t.Setenv("GOENV", filepath.Join(dir, "goenv"))
	t.Setenv("GOFLAGS", "-tags=safe")
	if err := checkBuildFlags(t.Context(), t.TempDir(), os.Environ()); err != nil {
		t.Fatal(err)
	}
}

func TestBuildFlagsSavedCRLF(t *testing.T) {
	for _, tc := range []struct {
		name    string
		flags   string
		rejects bool
	}{
		{"valid", "-tags=safe", false},
		{"overlay", "-overlay=private-marker", true},
		{"double-hyphen-overlay", "--overlay=private-marker", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFiles(t, dir, map[string]string{"goenv": "GOPROXY=off\r\nGOFLAGS=-tags=old\r\nGOFLAGS=" + tc.flags + "\r\nGOSUMDB=off\r\n"})
			env := []string{"GOENV=" + filepath.Join(dir, "goenv")}
			flags, err := effectiveGoSetting(env, t.TempDir(), goFlags)
			if err != nil || flags != tc.flags {
				t.Fatalf("saved flags = %q, %v; want %q", flags, err, tc.flags)
			}
			err = checkBuildFlags(t.Context(), t.TempDir(), env)
			if (err != nil) != tc.rejects || err != nil && !strings.Contains(err.Error(), "source overlays") {
				t.Fatalf("CRLF flags %q: %v; rejects=%t", flags, err, tc.rejects)
			}
		})
	}
}

func FuzzSplitGoFlags(f *testing.F) {
	for _, seed := range []string{"", "--overlay=x", `'-overlay=a b'`, `'-tags=a'--overlay=x`, `"unterminated`, "\x00\xff", `-ldflags='a b'`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		a, errA := splitGoFlags(input)
		b, errB := splitGoFlags(input)
		if !cmp.Equal(a, b) || (errA == nil) != (errB == nil) {
			t.Fatal("nondeterministic parser")
		}
		if errA != nil && a != nil {
			t.Fatal("partial result after malformed quote")
		}
		checkQuotedBoundary(t, input)
	})
}

func checkQuotedBoundary(t *testing.T, input string) {
	t.Helper()
	for _, quote := range []string{"'", `"`} {
		if strings.Contains(input, quote) {
			continue
		}
		got, err := splitGoFlags(quote + input + quote + "--overlay=x")
		if err != nil || !cmp.Equal(got, []string{input, "--overlay=x"}) {
			t.Fatalf("quoted boundary: %q, %v", got, err)
		}
	}
}
