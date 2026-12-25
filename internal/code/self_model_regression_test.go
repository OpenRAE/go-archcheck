package code

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/autarchy-ai/starchart/internal/model"
)

// TestRegressionSelfModelProcessRules checks that the process rules of the
// repository model apply to the schema layer and that the command layer keeps
// its permitted operations.
func TestRegressionSelfModelProcessRules(t *testing.T) {
	const modelPath = "architecture/model.yaml"
	data, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(modelPath)))
	if err != nil {
		t.Fatal(err)
	}
	m, findings, err := model.Parse(data, modelPath)
	if err != nil || len(findings) != 0 {
		t.Fatalf("Parse() = %v, %v", findings, err)
	}
	globals := File{Symbols: []Symbol{
		{Name: "context.Background", Line: 1},
		{Name: "context.TODO", Line: 2},
		{Name: "os.Exit", Line: 3},
		{Name: "os.Args", Line: 4},
	}}
	execution := File{Imports: []Import{{Path: "os/exec", Line: 1}}, Symbols: []Symbol{{Name: "os.StartProcess", Line: 2}}}
	allGlobals := []string{"process-globals", "process-globals", "process-globals", "process-globals"}
	allExecution := []string{"no-process-execution", "no-process-execution"}
	for _, tc := range []struct {
		name, dir string
		file      File
		test      bool
		want      []string
	}{
		{"schema globals", "schema", globals, false, allGlobals},
		{"schema test globals", "schema", globals, true, nil},
		{"schema execution", "schema", execution, false, allExecution},
		{"schema test execution", "schema", execution, true, allExecution},
		{"command globals", "cmd/starchart", globals, false, nil},
		{"command execution", "cmd/starchart", execution, false, allExecution},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := tc.file
			f.Name, f.Test = tc.dir+"/file.go", tc.test
			g := Graph{Module: m.Module, Packages: []Package{{Path: m.Module + "/" + tc.dir, Files: []File{f}}}}
			var got []string
			for _, found := range Check(m, modelPath, g) {
				// The graph omits the other components, so ignore findings about the model.
				if found.Location != modelPath {
					got = append(got, found.Rule)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Check() rules = %v, want %v", got, tc.want)
			}
		})
	}
}
