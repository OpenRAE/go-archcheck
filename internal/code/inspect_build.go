package code

import (
	"context"
	"go/version"
	"path/filepath"
	"slices"
	"strings"
)

// inspectBuild loads the current build with its toolchain and build tags.
func inspectBuild(ctx context.Context, dir string, tests bool) (Inspection, error) {
	r, err := Inspect(ctx, dir, tests)
	if err != nil {
		return Inspection{}, err
	}
	if err := addBuildSettings(ctx, dir, &r, load); err != nil {
		return Inspection{}, err
	}
	return r, nil
}

// addBuildSettings records the toolchain and the build tags of a loaded build.
// A setting without evidence stays unknown and keeps its gap.
func addBuildSettings(ctx context.Context, dir string, r *Inspection, query inspectionLoader) error {
	config, _, err := inspectionConfig(ctx, dir, false)
	if err != nil {
		return err
	}
	installation, err := goInstallation(&config, query)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		r.addInstallationSettings(config.Env, installation)
	}
	return nil
}

func (r *Inspection) addInstallationSettings(env []string, installation string) {
	if tags, tagErr := buildTags(env, installation); tagErr == nil && tags != nil {
		r.Scope.Tags = tags
		r.closeGap(tagsSetting)
	}
	if v := toolchainVersion(installation); v != "" {
		r.Scope.GoVersion = &v
		r.closeGap("goVersion")
	}
}

func (r *Inspection) closeGap(name string) {
	r.Gaps = slices.DeleteFunc(r.Gaps, func(gap string) bool { return gap == name })
}

// buildTags gives the sorted -tags list of the effective GOFLAGS.
// A nil list means that another setting can add build tags.
func buildTags(env []string, installation string) ([]string, error) {
	// These settings add build tags outside a -tags list.
	for _, key := range []string{
		"GOEXPERIMENT", "GOFIPS140", "GO386", "GOAMD64", "GOARM", "GOARM64",
		"GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM",
	} {
		if value, err := effectiveGoSetting(env, installation, key); err != nil || value != "" {
			return nil, err
		}
	}
	flags, err := effectiveGoSetting(env, installation, goFlags)
	if err != nil {
		return nil, err
	}
	words, err := splitGoFlags(flags)
	if err != nil {
		return nil, err
	}
	tags := []string{}
	for _, word := range words {
		name, value, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(word, "-"), "-"), "=")
		switch name {
		case "race", "msan", "asan", "compiler":
			return nil, nil
		case tagsSetting:
			if tags, err = splitTags(value); err != nil {
				return nil, err
			}
		}
	}
	return tags, nil
}

// splitTags follows the go command: a space or a single quote selects the word rules.
func splitTags(value string) ([]string, error) {
	tags := strings.Split(value, ",")
	if strings.ContainsAny(value, " '") {
		var err error
		if tags, err = splitGoFlags(value); err != nil {
			return nil, err
		}
	}
	return canonicalTags(tags), nil
}

// canonicalTags sorts the tags and removes empty and repeated tags.
func canonicalTags(tags []string) []string {
	tags = slices.DeleteFunc(slices.Clone(tags), func(tag string) bool { return tag == "" })
	slices.Sort(tags)
	return append([]string{}, slices.Compact(tags)...)
}

// toolchainVersion reads the release of the Go installation.
func toolchainVersion(installation string) string {
	data, err := readGoFile(filepath.Join(installation, "VERSION"))
	if err != nil {
		return ""
	}
	name, _, _ := strings.Cut(string(data), "\n")
	if !version.IsValid(name) {
		return ""
	}
	return name
}
