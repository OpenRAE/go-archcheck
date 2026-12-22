package main

import (
	"os"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/code"
	"github.com/autarchy-ai/starchart/internal/model"
)

func TestConfinedSystemInputs(t *testing.T) {
	dir := systemDir(t)
	if err := os.Symlink("consumer.json", dir+"/link.json"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir+"/folder", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link.json", "../consumer.json", "/consumer.json", "C:/consumer.json", `\\host\file`, "folder", "missing.json"} {
		args := []string{"system", "-model", name, "-format", "json"}
		status, out, stderr := invokeSystem(t, args, dir)
		if status != 1 {
			t.Errorf("unsafe input %q returned %d", name, status)
		}
		if name != "folder" && name != "missing.json" && name != "link.json" {
			if containsRaw(out+stderr, name) {
				t.Errorf("unsafe path exposed: %s %s", out, stderr)
			}
		}
	}
}
func containsRaw(s, fragment string) bool {
	for i := 0; i+len(fragment) <= len(s); i++ {
		if s[i:i+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func TestBoundedSystemReader(t *testing.T) {
	dir := systemDir(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, n := range []int{32, 33} {
		writeFile(t, dir+"/sized.json", strings.Repeat(" ", n))
		reader := systemReader{root: root}
		data, err := reader.read(t.Context(), "sized.json", 32)
		if n == 32 && (err != nil || len(data) != 32) || n == 33 && (err == nil || data != nil) {
			t.Fatalf("bounded read %d: %d %v", n, len(data), err)
		}
	}
	reader := systemReader{root: root, total: model.AggregateLimit - 31}
	if _, err := reader.read(t.Context(), "sized.json", 32); err == nil || err.Error() != "resource-limit" {
		t.Fatalf("aggregate bound: %v", err)
	}
	if err := os.Mkdir(dir+"/nested", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../consumer.json", dir+"/nested/report.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.read(t.Context(), "nested/report.json", 32); err == nil {
		t.Fatal("nested symlink accepted")
	}
}

func TestSystemAggregateBoundary(t *testing.T) {
	dir := systemDir(t)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	writeFile(t, dir+"/chunk.json", strings.Repeat(" ", model.ReportLimit))
	writeFile(t, dir+"/one.json", " ")
	reader := systemReader{root: root}
	for range 4 {
		if _, err := reader.read(t.Context(), "chunk.json", model.ReportLimit); err != nil {
			t.Fatal(err)
		}
	}
	if reader.total != model.AggregateLimit {
		t.Fatal(reader.total)
	}
	if data, err := reader.read(t.Context(), "one.json", 1); data != nil || err == nil || err.Error() != "resource-limit" {
		t.Fatalf("aggregate +1: %v", err)
	}
	for _, extra := range []int{0, 1} {
		reader.total = model.AggregateLimit - len(systemBinding) + extra
		result := code.NewSystemResult()
		bindings := systemBindings([]string{systemBinding}, &reader, &result)
		if extra == 0 && (len(bindings) != 1 || !result.OK()) || extra == 1 && (len(bindings) != 0 || len(result.Gaps) != 1 || result.Gaps[0].Rule != "resource-limit") {
			t.Fatalf("binding aggregate +%d: %+v", extra, result)
		}
	}
}
