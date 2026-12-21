package main

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestRegressionBaseNamesReadsWholeListing checks that long lines do not
// truncate the base design record names before the model comparison.
func TestRegressionBaseNamesReadsWholeListing(t *testing.T) {
	for _, tc := range []struct {
		name, listing string
	}{
		{
			name:    "long line before existing record",
			listing: "0001-a.md\n" + strings.Repeat("x", 70<<10) + "\narchitecture/designs/0002-b.md\n",
		},
		{
			name:    "long record path",
			listing: strings.Repeat("x", 70<<10) + "/0001-a.md\n0002-b.md\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := baseNames([]byte(tc.listing))
			if diff := cmp.Diff([]string{"0001-a.md", "0002-b.md"}, got); diff != "" {
				t.Errorf("baseNames() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
