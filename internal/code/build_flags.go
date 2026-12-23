package code

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"
)

const goFlags = "GOFLAGS"

// checkBuildFlags rejects source views that the package loader cannot reproduce.
// It inspects the GOFLAGS that the go command uses in the directory.
func checkBuildFlags(ctx context.Context, dir string, env []string) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if env == nil {
		env = os.Environ()
	}
	flags, found, err := callerGoSetting(env, goFlags)
	if err == nil && !found {
		// Only this case needs the installation, so an overlay of the caller never reaches the go command.
		flags, err = installedGoFlags(ctx, dir, env)
	}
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

func installedGoFlags(ctx context.Context, dir string, env []string) (string, error) {
	installation, err := goInstallation(&packages.Config{Context: ctx, Dir: dir, Env: env}, load)
	if err != nil {
		return "", err
	}
	return effectiveGoSetting(env, installation, goFlags)
}

// goInstallation finds the Go installation that the go command selects for the configuration.
// Another package driver cannot answer for the go command, so the query always uses the Go driver.
func goInstallation(config *packages.Config, query inspectionLoader) (string, error) {
	c := *config
	c.Mode, c.Tests = packages.NeedName|packages.NeedFiles, false
	c.Env = append(slices.Clone(config.Env), "GOPACKAGESDRIVER=off")
	roots, err := query(&c, "runtime")
	if err != nil {
		return "", err
	}
	if len(roots) != 1 || roots[0].Dir == "" {
		return "", errors.New("cannot find the Go installation")
	}
	return filepath.Join(roots[0].Dir, "..", ".."), nil
}

// effectiveGoSetting follows the go command: the go.env file of the installation supplies the last value.
func effectiveGoSetting(env []string, installation, key string) (string, error) {
	value, found, err := callerGoSetting(env, key)
	if err != nil || found {
		return value, err
	}
	value, _, err = savedGoSetting(filepath.Join(installation, "go.env"), key)
	return value, err
}

// callerGoSetting reads the process value and then the user file.
// An empty process value selects the file, but an empty value in the file is a value.
func callerGoSetting(env []string, key string) (value string, found bool, err error) {
	if value, _ = envLookup(env, key); value != "" {
		return value, true, nil
	}
	path := goEnvPath(env)
	if path == "" {
		return "", false, nil
	}
	return savedGoSetting(path, key)
}

func savedGoSetting(path, key string) (value string, found bool, err error) {
	data, err := readGoFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, errors.New("cannot read effective Go build flags")
	}
	value, found = parseGoEnv(string(data), key)
	return value, found, nil
}

// readGoFile follows symbolic links, as the go command does for its own files.
func readGoFile(path string) ([]byte, error) {
	physical, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(physical))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(filepath.Base(physical))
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

func parseGoEnv(data, key string) (value string, found bool) {
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if after, ok := strings.CutPrefix(line, key+"="); ok {
			value, found = after, true
		}
	}
	return value, found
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
