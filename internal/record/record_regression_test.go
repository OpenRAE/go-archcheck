package record

import (
	"testing"
	"testing/fstest"
)

// TestRegressionDelimiterLineEndings checks that a delimiter line can end with
// CRLF, and that the closing delimiter can end the file.
func TestRegressionDelimiterLineEndings(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "CRLF", content: "---\r\ndesign: 1\r\nissue: 3\r\ntitle: Start\r\n---\r\n\r\n# Body\r\n"},
		{name: "LF at the end of the file", content: "---\ndesign: 1\nissue: 3\ntitle: Start\n---"},
		{name: "CRLF at the end of the file", content: "---\r\ndesign: 1\r\nissue: 3\r\ntitle: Start\r\n---"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := checkContent(t, tc.content); len(got) != 0 {
				t.Errorf("Check() = %q, want no findings", got)
			}
		})
	}
}

// checkContent returns the messages of Check for one record with content.
func checkContent(t *testing.T, content string) []string {
	t.Helper()
	got, err := Check(fstest.MapFS{"d/0001-start.md": &fstest.MapFile{Data: []byte(content)}}, "d", nil)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	var messages []string
	for _, f := range got {
		messages = append(messages, f.Message)
	}
	return messages
}
