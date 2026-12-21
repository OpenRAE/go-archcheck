package code

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// checkBuildFlags rejects source views that the package loader cannot reproduce.
// It inspects GOFLAGS from the process environment or the saved Go environment file.
func checkBuildFlags(ctx context.Context, env []string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if env == nil {
		env = os.Environ()
	}
	flags, err := effectiveGoFlags(env)
	if err != nil {
		return err
	}
	words, err := splitGoFlags(flags)
	if err != nil {
		return err
	}
	for _, word := range words {
		name, _, _ := strings.Cut(strings.TrimPrefix(word, "-"), "=")
		name = strings.TrimPrefix(name, "-")
		if name == "overlay" {
			return errors.New("source overlays in GOFLAGS are not supported")
		}
	}
	return nil
}

func effectiveGoFlags(env []string) (string, error) {
	if flags, ok := envLookup(env, "GOFLAGS"); ok {
		return flags, nil
	}
	path := goEnvPath(env)
	if path == "" {
		return "", nil
	}
	data, err := readGoEnvFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", errors.New("cannot read effective Go build flags")
	}
	return parseGoEnvFlags(string(data)), nil
}

func readGoEnvFile(path string) ([]byte, error) {
	clean := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(clean))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(filepath.Base(clean))
}

func goEnvPath(env []string) string {
	if path, ok := envLookup(env, "GOENV"); ok && path != "" {
		if path == "off" {
			return ""
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "go", "env")
}

func envLookup(env []string, key string) (string, bool) {
	prefix := key + "="
	var val string
	var found bool
	for _, entry := range env {
		if after, ok := strings.CutPrefix(entry, prefix); ok {
			val, found = after, true
		}
	}
	return val, found
}

func parseGoEnvFlags(data string) string {
	var flags string
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if after, ok := strings.CutPrefix(line, "GOFLAGS="); ok {
			flags = after
		}
	}
	return flags
}

// splitGoFlags matches cmd/internal/quoted.Split: only a quote at the start
// of a word groups text, and neither escapes nor inner quotes are processed.
// The Go helper is internal, so it cannot be imported here.
func splitGoFlags(s string) ([]string, error) {
	var words []string
	for {
		s = strings.TrimLeft(s, " \t\r\n")
		if s == "" {
			return words, nil
		}
		if s[0] == '\'' || s[0] == '"' {
			end := strings.IndexByte(s[1:], s[0])
			if end < 0 {
				return nil, errors.New("unterminated quote in GOFLAGS")
			}
			words = append(words, s[1:end+1])
			s = s[end+2:]
			continue
		}
		end := strings.IndexAny(s, " \t\r\n")
		if end < 0 {
			end = len(s)
		}
		words = append(words, s[:end])
		s = s[end:]
	}
}
