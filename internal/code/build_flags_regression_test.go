package code

import (
	"path/filepath"
	"testing"
)

// TestRegressionEmptyGoFlagsUsesSavedOverlay covers an empty process value.
// The go command then uses the saved flags, so a saved overlay must stop the check.
func TestRegressionEmptyGoFlagsUsesSavedOverlay(t *testing.T) {
	for saved, rejects := range map[string]bool{"-overlay=private-marker": true, "-tags=safe": false} {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{"goenv": "GOFLAGS=" + saved + "\n"})
		env := []string{"GOENV=" + filepath.Join(dir, "goenv"), "GOFLAGS="}
		if flags, err := effectiveGoSetting(env, dir, goFlags); err != nil || flags != saved {
			t.Errorf("effective flags = %q, %v; want %q", flags, err, saved)
		}
		if err := checkBuildFlags(t.Context(), dir, env); (err != nil) != rejects {
			t.Errorf("saved flags %q: %v; rejects=%t", saved, err, rejects)
		}
	}
}
