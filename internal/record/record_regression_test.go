package record

import (
	"testing"
	"testing/fstest"

	"github.com/google/go-cmp/cmp"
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

// TestRegressionFieldTypes checks that each front matter field has its
// documented type, without a conversion, and that a finding names each wrong
// field.
func TestRegressionFieldTypes(t *testing.T) {
	const (
		design = "the front matter needs an integer in the design field"
		issue  = "the front matter needs a positive integer in the issue field"
		title  = "the front matter needs a string that is not blank in the title field"
	)
	tests := []struct {
		name   string
		file   string
		fields string
		want   []string
	}{
		{name: "valid", file: "0001-start.md", fields: "design: 1\nissue: 3\ntitle: Start"},
		{name: "valid quoted title", file: "0001-start.md", fields: "design: 1\nissue: 3\ntitle: \"7\""},
		{name: "explicit zero design", file: "0000-start.md", fields: "design: 0\nissue: 3\ntitle: Start"},
		{name: "missing design", file: "0000-start.md", fields: "issue: 3\ntitle: Start", want: []string{design}},
		{name: "null design", file: "0000-start.md", fields: "design:\nissue: 3\ntitle: Start", want: []string{design}},
		{name: "fractional design", file: "0001-start.md", fields: "design: 1.9\nissue: 3\ntitle: Start", want: []string{design}},
		{name: "integral float design", file: "0001-start.md", fields: "design: 1.0\nissue: 3\ntitle: Start", want: []string{design}},
		{name: "string design", file: "0001-start.md", fields: "design: \"1\"\nissue: 3\ntitle: Start", want: []string{design}},
		{name: "fractional issue", file: "0001-start.md", fields: "design: 1\nissue: 7.5\ntitle: Start", want: []string{issue}},
		{name: "missing issue", file: "0001-start.md", fields: "design: 1\ntitle: Start", want: []string{issue}},
		{name: "negative issue", file: "0001-start.md", fields: "design: 1\nissue: -3\ntitle: Start", want: []string{issue}},
		{name: "Boolean title", file: "0001-start.md", fields: "design: 1\nissue: 3\ntitle: true", want: []string{title}},
		{name: "integer title", file: "0001-start.md", fields: "design: 1\nissue: 3\ntitle: 7", want: []string{title}},
		{name: "missing title", file: "0001-start.md", fields: "design: 1\nissue: 3", want: []string{title}},
		{name: "all fields wrong", file: "0001-start.md", fields: "design: 1.9\nissue: 7.5\ntitle: true", want: []string{issue, title, design}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := checkFile(t, tc.file, "---\n"+tc.fields+"\n---\n")
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("Check() messages mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// checkContent returns the messages of Check for one record with content.
func checkContent(t *testing.T, content string) []string {
	t.Helper()
	return checkFile(t, "0001-start.md", content)
}

// checkFile returns the messages of Check for one record with a file name and
// content.
func checkFile(t *testing.T, name, content string) []string {
	t.Helper()
	got, err := Check(fstest.MapFS{"d/" + name: &fstest.MapFile{Data: []byte(content)}}, "d", nil)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	var messages []string
	for _, f := range got {
		messages = append(messages, f.Message)
	}
	return messages
}
