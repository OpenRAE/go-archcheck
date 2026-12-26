package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

const (
	baseID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	headID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func TestParseInspectImpact(t *testing.T) {
	proposal := "-impact -base b.json -package example.com/m/a"
	declaration := "-impact -base b.json -symbol example.com/m/a.T.M"
	comparison := "-impact -base b.json -head h.json -changes c -revisions " + baseID + ":" + headID
	for args, valid := range map[string]bool{
		"-snapshot " + baseID:                                 true,
		"-snapshot " + strings.Repeat("a", 64) + " -json":     true,
		"-snapshot " + baseID + " -model architecture/m.yaml": true,
		proposal:               true,
		proposal + " -json":    true,
		declaration + " -json": true,
		"-impact -base b.json -symbol example.com/m/a.F": true,
		comparison: true,
		comparison + " -tests=false -components=false": true,

		"-snapshot abc":                                                         false,
		"-snapshot " + strings.ToUpper(baseID):                                  false,
		"-snapshot " + strings.Repeat("0", 40):                                  false,
		"-snapshot " + baseID + " -tests":                                       false,
		"-snapshot " + baseID + " -suggest":                                     false,
		"-snapshot " + baseID + " -impact":                                      false,
		"-snapshot " + baseID + " -base b.json":                                 false,
		"-snapshot " + baseID + " -package m/a":                                 false,
		"-snapshot " + baseID + " operand":                                      false,
		"-snapshot " + baseID + " -model ../m.yaml":                             false,
		declaration + " -package m/a":                                           false,
		declaration + " -head h.json":                                           false,
		declaration + " -tests":                                                 false,
		declaration + " -suggest":                                               false,
		declaration + " -type m/a.T -interface m/a.I":                           false,
		declaration + " -snapshot " + baseID:                                    false,
		declaration + " -report shop -revision " + baseID:                       false,
		comparison + " -symbol m/a.F":                                           false,
		"-impact -symbol m/a.F":                                                 false,
		"-impact -base b.json -symbol m/a":                                      false,
		"-impact -base b.json -symbol (*m/a.T).M":                               false,
		"-snapshot " + baseID + " -symbol m/a.F":                                false,
		"-impact":                                                               false,
		"-impact -base b.json":                                                  false,
		"-impact -package m/a":                                                  false,
		"-impact -base b.json -package m/...":                                   false,
		"-impact -base b.json -package -m":                                      false,
		"-impact -base b.json -package ../m":                                    false,
		"-impact -base= -package m/a":                                           false,
		proposal + " -tests":                                                    false,
		proposal + " -components":                                               false,
		proposal + " -component a":                                              false,
		proposal + " -edge a:b":                                                 false,
		proposal + " -model m.yaml":                                             false,
		proposal + " -head h.json":                                              false,
		proposal + " -changes c":                                                false,
		proposal + " -revisions " + baseID + ":" + headID:                       false,
		comparison + " -package m/a":                                            false,
		comparison + " -path m m":                                               false,
		"-impact -base b.json -head h.json -changes c":                          false,
		"-impact -base b.json -head h.json -revisions " + baseID + ":" + headID: false,
		"-impact -base b.json -changes c -revisions " + baseID + ":" + headID:   false,
		"-impact -head h.json -changes c -revisions " + baseID + ":" + headID:   false,
		comparison + " -revisions " + baseID:                                    false,
		comparison + " -revisions " + baseID + ":" + baseID:                     false,
		comparison + " -revisions abc:" + headID:                                false,
		comparison + " -revisions " + baseID + ":" + headID + ":" + headID:      false,
		comparison + " -head=":                                                  false,
		comparison + " -changes=":                                               false,
		"-package m/a":                                                          false,
		"-head h.json":                                                          false,
		"-changes c":                                                            false,
		"-components -base b.json -head h.json":                                 false,
		"-components -package m/a":                                              false,
		"-revisions " + baseID + ":" + headID:                                   false,
	} {
		_, err := parseInspect(strings.Fields(args))
		if valid && err != nil || !valid && !errors.Is(err, errInspectArguments) {
			t.Errorf("parse(%q) = %v", args, err)
		}
	}
}

// comparisonArgs gives the four input flags of a comparison.
func comparisonArgs(base, head, changes string) []string {
	return []string{"inspect", "-impact", "-base", base, "-head", head, "-changes", changes, "-revisions", baseID + ":" + headID}
}

// checkImpact runs a comparison in a directory without a module.
func checkImpact(t *testing.T, dir string, args []string, want string) {
	t.Helper()
	var out, errOut bytes.Buffer
	status := run(t.Context(), args, componentFS(), dir, testEnv(""), &out, &errOut)
	if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: "+want+"\n" {
		t.Errorf("%q = %d, %q, %q; want %q", args, status, out.String(), errOut.String(), want)
	}
}

const (
	malformedBase = "base report is malformed; write it again with starchart inspect -snapshot REVISION"
	malformedHead = "head report is malformed; write it again with starchart inspect -snapshot REVISION"
)

// checkImpactInput uses the name for each input. The other inputs are readable.
func checkImpactInput(t *testing.T, dir, name, problem string) {
	t.Helper()
	const good = "reports/good.json"
	checkImpact(t, dir, comparisonArgs(name, good, good), strings.Replace(problem, "INPUT", "base report", 1))
	checkImpact(t, dir, comparisonArgs(good, name, good), strings.Replace(problem, "INPUT", "head report", 1))
	checkImpact(t, dir, comparisonArgs(good, good, name), strings.Replace(problem, "INPUT", "changed file list", 1))
}

func impactInputDir(t *testing.T) (parent, dir string) {
	t.Helper()
	parent = t.TempDir()
	dir = filepath.Join(parent, "private-marker")
	if err := os.MkdirAll(filepath.Join(dir, "reports"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, "reports", "good.json"), "private-marker\x1b")
	return parent, dir
}

func TestImpactInputPaths(t *testing.T) {
	parent, dir := impactInputDir(t)
	writeFile(t, filepath.Join(parent, "outside.json"), "{}\n")
	for link, target := range map[string]string{"link.json": "reports/good.json", "outside.json": "../outside.json", "linked": "reports"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"../outside.json", filepath.Join(parent, "outside.json"), "outside.json", "link.json", "linked/good.json", "reports", "absent.json"} {
		checkImpactInput(t, dir, name, "cannot read INPUT")
	}
	checkImpact(t, filepath.Join(parent, "absent"), comparisonArgs("a", "b", "c"), "cannot read base report")
	// The reader accepts regular files, and then the validation rejects their content.
	checkImpact(t, dir, comparisonArgs("reports/good.json", "reports/good.json", "reports/good.json"), malformedBase)
	checkImpact(t, dir, []string{"inspect", "-impact", "-base", "reports/good.json", "-package", "m"}, malformedBase)
}

func TestImpactInputLimit(t *testing.T) {
	_, dir := impactInputDir(t)
	const good = "reports/good.json"
	writeFile(t, filepath.Join(dir, "snapshot"), strings.Repeat(" ", code.SnapshotLimit))
	writeFile(t, filepath.Join(dir, "list"), strings.Repeat(" ", model.ReportLimit))
	// The three inputs together are larger than one reader permits.
	checkImpact(t, dir, comparisonArgs("snapshot", "snapshot", "list"), malformedBase)
	writeFile(t, filepath.Join(dir, "snapshot"), strings.Repeat(" ", code.SnapshotLimit+1))
	writeFile(t, filepath.Join(dir, "list"), strings.Repeat(" ", model.ReportLimit+1))
	checkImpact(t, dir, comparisonArgs("snapshot", good, good), "base report exceeds 32 MiB")
	checkImpact(t, dir, comparisonArgs(good, "snapshot", good), "head report exceeds 32 MiB")
	checkImpact(t, dir, comparisonArgs(good, good, "list"), "changed file list exceeds 8 MiB")
}

func emptySnapshot(revision string) string {
	return `{"query":"snapshot","version":"2","revision":"` + revision + `","scope":{"module":"m","goVersion":"go1.27.5","goos":"linux","goarch":"amd64","tags":[],"cgo":false,"tests":true},"gaps":[],"model":false,"assignments":[],"packages":[],"declarations":[],"interfaceUses":[]}` + "\n"
}

// TestImpactReadsReportsOnly runs in a directory without a module or a model.
func TestImpactReadsReportsOnly(t *testing.T) {
	_, dir := impactInputDir(t)
	writeFile(t, filepath.Join(dir, "base.json"), emptySnapshot(baseID))
	writeFile(t, filepath.Join(dir, "head.json"), emptySnapshot(headID))
	writeFile(t, filepath.Join(dir, "list"), "a\"\n\x1b.go\x00")
	var out, errOut bytes.Buffer
	status := run(t.Context(), comparisonArgs("base.json", "head.json", "list"), nil, dir, testEnv(""), &out, &errOut)
	if status != 0 || errOut.Len() != 0 || !strings.HasSuffix(out.String(), "\nunknown null \"file\" \"a\\\"\\n\\u001b.go\" \"outside-inventory\"\n") {
		t.Errorf("report = %d, %q, %q", status, out.String(), errOut.String())
	}
	checkImpact(t, dir, comparisonArgs("base.json", "reports/good.json", "list"), malformedHead)
	checkImpact(t, dir, []string{"inspect", "-impact", "-base", "base.json", "-symbol", "m.Private"}, "exported function, method or type not in base report")
}

func TestImpactCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, args := range [][]string{comparisonArgs("a", "b", "c"), {"inspect", "-snapshot", baseID}} {
		var out, errOut bytes.Buffer
		status := run(ctx, args, componentFS(), t.TempDir(), testEnv(""), &out, &errOut)
		if status != 1 || out.Len() != 0 || errOut.String() != "starchart inspect: inspection canceled\n" {
			t.Errorf("canceled %q = %d, %q, %q", args, status, out.String(), errOut.String())
		}
	}
}

func TestSnapshotModelErrors(t *testing.T) {
	_, dir := impactInputDir(t)
	for _, name := range []string{"absent.yaml", "reports", "reports/good.json"} {
		checkImpact(t, dir, []string{"inspect", "-snapshot", baseID, "-model", name}, "check the architecture model")
	}
}

func TestImpactOutput(t *testing.T) {
	owner, side := "app", "head"
	importer := code.ImpactImporter{Path: "m/b", Variant: "production", Owner: &owner, Evidence: "possible", Reason: "direct-import", Steps: []code.InspectionStep{
		{To: code.InspectionEndpoint{Path: "m/a", Variant: "production", Kind: "main"}, File: "a\"\n\x1b.go", Line: 3, Column: 8},
	}}
	evidence := code.ImpactSide{
		Revision: baseID, Affected: []code.ImpactPackage{{Package: "m/a", Evidence: "known", Reasons: []string{"changed-file"}, Files: []string{"a.go"}}},
		Declarations: []code.ImpactDeclaration{{Package: "m/a", Kind: "func", Name: "F", Evidence: "known", Reasons: []string{"signature"}, Signature: new("func(a\"\n\x1b)"), Uses: []code.ImpactUse{
			{Path: "m/b", Variant: "production", Owner: &owner, Evidence: "known", Use: "call", File: "b\n.go", Line: 4, Column: 2},
		}}},
		Consumers: []code.ImpactImporter{importer}, Tests: []code.ImpactImporter{importer},
	}
	report := code.ImpactReport{
		Query: "impact", Version: "2", Base: evidence, Head: &evidence,
		Unknown: []code.ImpactUnknown{{Side: &side, Kind: "owner", Name: "m/a", Reason: "no-component"}},
	}
	for _, format := range []bool{false, true} {
		checkRenderer(t, "impact", func(w io.Writer) error { return renderImpact(w, report, format) })
	}
	var text, encoded bytes.Buffer
	if err := errors.Join(renderImpact(&text, report, false), renderImpact(&encoded, report, true)); err != nil {
		t.Fatal(err)
	}
	if lines := strings.Count(text.String(), "\n"); lines != 23 {
		t.Errorf("text has %d lines: %s", lines, text.String())
	}
	if !json.Valid(encoded.Bytes()) || strings.Count(encoded.String(), "\n") != 1 {
		t.Errorf("JSON = %q", encoded.String())
	}
}
