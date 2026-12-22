package main

import (
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/autarchy-ai/starchart/internal/model"
)

func TestRegressionSystemOversizedReadBudget(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	reader := systemReader{root: root}
	for i := range 4 {
		name := "oversized" + strconv.Itoa(i) + ".json"
		writeFile(t, dir+"/"+name, strings.Repeat(" ", model.ReportLimit+1))
		data, readErr := reader.read(t.Context(), name, model.ReportLimit)
		if data != nil || readErr == nil || readErr.Error() != "resource-limit" {
			t.Fatalf("read %d: %v", i, readErr)
		}
		want := min((i+1)*(model.ReportLimit+1), model.AggregateLimit+1)
		if reader.total != want {
			t.Fatalf("read %d charged %d, want %d", i, reader.total, want)
		}
	}
	total := reader.total
	// An exhausted reader must stop before it examines or opens another file.
	data, err := reader.read(t.Context(), "missing.json", model.ReportLimit)
	if data != nil || err == nil || err.Error() != "resource-limit" || reader.total != total {
		t.Fatalf("exhausted read: total=%d err=%v", reader.total, err)
	}
}
