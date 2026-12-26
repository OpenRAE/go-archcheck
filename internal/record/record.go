// Package record checks the design records of a model: their names and
// front matter, and a new record for each structural change of the model.
package record

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// namePattern matches the file name of a design record: a four-digit number,
// a slug of lowercase words joined by hyphens, and the .md extension.
var namePattern = regexp.MustCompile(`^([0-9]{4})-[a-z0-9]+(?:-[a-z0-9]+)*\.md$`)

// frontMatterPattern matches the front matter at the start of a design record:
// a block between two "---" lines. Each line ends with LF or CRLF, and the
// closing line can also end the file.
var frontMatterPattern = regexp.MustCompile(`(?s)\A---\r?\n(.*?)\r?\n---(?:\r?\n|\z)`)

// frontMatter is the metadata block at the start of a design record.
type frontMatter struct {
	Design int
	Issue  int
	Title  string
}

// Fixes of the record findings.
const (
	recordFix      = "Name the record NNNN-slug.md, and start it with front matter that states its design number, its issue and its title."
	reservationFix = "Use the issue number as the design number. If the project reserves numbers, use starchart reserve and fetch the tags before the check."
)

// Check returns the defects of the design records in dir of fsys. Each
// record is a Markdown file that starts with front matter between two "---"
// lines, with its number, its issue and its title. With reservations that
// are not nil, each record with valid front matter also needs the number of
// its issue or a reservation of its number for its issue; ParseReservations
// reads them.
func Check(fsys fs.FS, dir string, reservations map[int]int) ([]finding.Finding, error) {
	names, err := Names(fsys, dir)
	if err != nil {
		return nil, err
	}
	var findings []finding.Finding
	numbers := map[int]string{}
	for _, name := range names {
		location := path.Join(dir, name)
		add := func(message, fix string) {
			findings = append(findings, finding.Finding{
				Location: location,
				Rule:     finding.Record,
				Message:  message,
				Fix:      fix,
			})
		}
		number, ok := Number(name)
		if !ok {
			add("the file name is not NNNN-slug.md", recordFix)
			continue
		}
		content, err := fs.ReadFile(fsys, location)
		if err != nil {
			return nil, err
		}
		meta, defects := parseFrontMatter(content)
		for _, defect := range defects {
			add(defect, recordFix)
		}
		switch {
		case len(defects) > 0:
		case meta.Design != number:
			add(fmt.Sprintf("the front matter states design %d, but the file name states %d", meta.Design, number), recordFix)
		default:
			if defect := reservationDefect(reservations, number, meta.Issue); defect != "" {
				add(defect, reservationFix)
			}
		}
		if prior, used := numbers[number]; used {
			add(fmt.Sprintf("design number %d is also used by %s", number, prior), recordFix)
		}
		numbers[number] = name
	}
	return finding.Sort(findings), nil
}

// Names returns the names of the Markdown files in dir of fsys, in order. A
// missing directory has no records.
func Names(fsys fs.FS, dir string) ([]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list the design records: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	return names, nil
}

// parseFrontMatter decodes the front matter at the start of content. It
// returns the defects of the front matter, or the front matter if it has none.
func parseFrontMatter(content []byte) (frontMatter, []string) {
	invalid := []string{"the record has no valid front matter"}
	match := frontMatterPattern.FindSubmatch(content)
	if match == nil {
		return frontMatter{}, invalid
	}
	// The fields have the type any because a decode into an int or a string
	// converts other YAML types, and gives a missing field the zero value.
	var raw struct {
		Design any `yaml:"design"`
		Issue  any `yaml:"issue"`
		Title  any `yaml:"title"`
	}
	if err := model.DecodeYAML(match[1], &raw); err != nil {
		return frontMatter{}, invalid
	}
	var defects []string
	design, ok := raw.Design.(int)
	if !ok {
		defects = append(defects, "the front matter needs an integer in the design field")
	}
	issue, ok := raw.Issue.(int)
	if !ok || issue <= 0 {
		defects = append(defects, "the front matter needs a positive integer in the issue field")
	}
	title, ok := raw.Title.(string)
	if !ok || strings.TrimSpace(title) == "" {
		defects = append(defects, "the front matter needs a string that is not blank in the title field")
	}
	if len(defects) > 0 {
		return frontMatter{}, defects
	}
	return frontMatter{Design: design, Issue: issue, Title: title}, nil
}

// CheckChange returns a finding when the structure of the model changed
// between base and head, and no design number is new in head. base and head
// are the models at the base revision and in the change; baseNames and
// headNames are the record file names at the same revisions. A name that
// states no design number does not count.
func CheckChange(base, head *model.Model, baseNames, headNames []string, location string) ([]finding.Finding, error) {
	same, err := sameStructure(base, head)
	if err != nil {
		return nil, err
	}
	if same || addsNumber(baseNames, headNames) {
		return nil, nil
	}
	return []finding.Finding{{
		Location: location,
		Rule:     finding.Record,
		Message:  "the change alters the structure of the model, but it adds no design record with a new number",
		Fix:      "Add a design record with a new design number that states the reasons for the structural change, in the same change.",
	}}, nil
}

// addsNumber reports whether headNames has a design number that baseNames does
// not have.
func addsNumber(baseNames, headNames []string) bool {
	used := make(map[int]bool, len(baseNames))
	for _, name := range baseNames {
		if number, ok := Number(name); ok {
			used[number] = true
		}
	}
	return slices.ContainsFunc(headNames, func(name string) bool {
		number, ok := Number(name)
		return ok && !used[number]
	})
}

// sameStructure reports whether two models have the same structure. It
// compares the YAML encodings of their structures, which follow the field
// order of the types, so descriptive text and formatting do not matter.
func sameStructure(a, b *model.Model) (bool, error) {
	ya, err := yaml.Marshal(a.Structure())
	if err != nil {
		return false, fmt.Errorf("encode the base model: %w", err)
	}
	yb, err := yaml.Marshal(b.Structure())
	if err != nil {
		return false, fmt.Errorf("encode the model: %w", err)
	}
	return bytes.Equal(ya, yb), nil
}
