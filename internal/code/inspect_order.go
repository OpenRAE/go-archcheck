package code

import (
	"bytes"
	"cmp"
	"encoding/json"
	"slices"
	"strings"
)

// These names are output values. moduleSetting is a scope field, a gap and a replacement kind.
// tagsSetting is a scope field, a gap and a Go flag.
const (
	moduleSetting = "module"
	tagsSetting   = "tags"
)

func inspectionScope(mod string, tests bool, env []string) InspectionScope {
	s := InspectionScope{Module: mod, Tests: tests}
	settings := make(map[string]string)
	for _, entry := range env {
		key, value, _ := strings.Cut(entry, "=")
		settings[key] = value
	}
	for _, p := range ports() {
		if settings["GOOS"] == p.goos {
			v := p.goos
			s.GOOS = &v
		}
		if settings["GOARCH"] == p.goarch {
			v := p.goarch
			s.GOARCH = &v
		}
	}
	if value := settings["CGO_ENABLED"]; value == "0" || value == "1" {
		v := value == "1"
		s.Cgo = &v
	}
	return s
}

func finishInspection(r *Inspection) error {
	gaps := map[string]bool{}
	if r.Scope.GoVersion == nil {
		gaps["goVersion"] = true
	}
	if r.Scope.Tags == nil {
		gaps[tagsSetting] = true
	}
	if r.Scope.GOOS == nil {
		gaps["goos"] = true
	}
	if r.Scope.GOARCH == nil {
		gaps["goarch"] = true
	}

	for i := range r.Packages {
		p := &r.Packages[i]
		fileGaps(p.Files, &r.Scope, gaps)
		if err := sortInspectionFiles(p.Files); err != nil {
			return err
		}
	}
	if r.Scope.Cgo == nil {
		gaps["cgo"] = true
	}
	for gap := range gaps {
		r.Gaps = append(r.Gaps, gap)
	}
	slices.Sort(r.Gaps)
	slices.SortFunc(r.Packages, func(a, b InspectionPackage) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Variant, b.Variant), compareNullable(a.ForTest, b.ForTest))
	})
	return nil
}

func compareNullable[T cmp.Ordered](a, b *T) int {
	if a == nil {
		if b == nil {
			return 0
		}
		return -1
	}
	if b == nil {
		return 1
	}
	return cmp.Compare(*a, *b)
}

func compareInspectionImports(a, b InspectionImport) int {
	return cmp.Or(cmp.Compare(a.Path, b.Path), compareNullable(a.Line, b.Line), compareNullable(a.Column, b.Column), cmp.Compare(a.Kind, b.Kind), compareNullable(a.Module, b.Module), compareNullable(a.Replacement, b.Replacement))
}

func fileGaps(files []InspectionFile, scope *InspectionScope, gaps map[string]bool) {
	for _, f := range files {
		if f.Path == nil {
			gaps["site"] = true
		}
		for _, imp := range f.Imports {
			if imp.Kind == cgoImportKind {
				scope.Cgo = new(true)
			}
			if imp.Kind == unknownImportKind {
				gaps[moduleSetting] = true
			}
		}
	}
}

func sortInspectionFiles(files []InspectionFile) error {
	type orderedFile struct {
		file    InspectionFile
		imports []byte
	}
	ordered := make([]orderedFile, len(files))
	for i, f := range files {
		slices.SortFunc(f.Imports, compareInspectionImports)
		data, err := json.Marshal(f.Imports)
		if err != nil {
			return ErrInspectionIncomplete
		}
		ordered[i] = orderedFile{file: f, imports: data}
	}
	slices.SortFunc(ordered, func(a, b orderedFile) int {
		return cmp.Or(compareNullable(a.file.Path, b.file.Path), bytes.Compare(a.imports, b.imports))
	})
	for i, entry := range ordered {
		files[i] = entry.file
	}
	return nil
}

func compareInspectionSteps(a, b InspectionStep) int {
	return cmp.Or(cmp.Compare(a.To.Path, b.To.Path), cmp.Compare(a.To.Variant, b.To.Variant), compareNullable(a.To.ForTest, b.To.ForTest), cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
}
