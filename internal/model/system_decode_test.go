package model

import (
	"strconv"
	"strings"
	"testing"
)

func TestStrictSystemDecode(t *testing.T) {
	for _, data := range []string{
		strings.Replace(systemFixture, `"version":"1"`, `"version":"1","\u0076ersion":"1"`, 1),
		systemFixture + " {}", "version: &v '1'\nunits: *v\n", "version: !!str '1'\n", "version: '1'\nversion: '1'\n", "? [a,b]\n: x", "---\n" + systemFixture + "\n---\n", strings.Repeat("[", 17) + strings.Repeat("]", 17), strings.Repeat(" ", ModelLimit+1),
		strings.Replace(systemFixture, "team/shop", strings.Repeat("x", 513), 1), strings.Replace(systemFixture, "team/shop", "team/\\u001bshop", 1), string([]byte{0xff}),
	} {
		if m, err := ParseSystem([]byte(data)); err == nil || m != nil {
			t.Errorf("unsafe document accepted: %.60q", data)
		}
	}
	for _, p := range []string{"../x", "/x", "C:/x", `\\host\x`, "a//b", "a/./b", "a/../b", "a b", "a\nb"} {
		if SafePath(p) {
			t.Errorf("unsafe path accepted: %q", p)
		}
	}
	if !SafePath("src/main.py") {
		t.Fatal("safe path rejected")
	}
}

func TestResourceLimits(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  []byte
		parse func([]byte) error
	}{
		{"model", []byte(strings.Repeat(" ", ModelLimit+1)), func(b []byte) error { _, err := ParseSystem(b); return err }},
		{"report", []byte(strings.Repeat(" ", ReportLimit+1)), func(b []byte) error { _, err := ParseImportReport(b); return err }},
		{"binding bytes", []byte(strings.Repeat(" ", BindingLimit+1)), func(b []byte) error { _, err := ParseBinding(b); return err }},
		{"binding depth", []byte(strings.Repeat("[", 17) + strings.Repeat("]", 17)), func(b []byte) error { _, err := ParseBinding(b); return err }},
		{"binding string", []byte(`"` + strings.Repeat("a", 513) + `"`), func(b []byte) error { _, err := ParseBinding(b); return err }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.parse(tc.data)
			if err == nil || err.Error() != "resource-limit" {
				t.Fatalf("limit returned %v", err)
			}
		})
	}
	for _, tc := range []struct {
		data  string
		limit int
		parse func([]byte) error
	}{
		{systemFixture, ModelLimit, func(b []byte) error { _, err := ParseSystem(b); return err }},
		{reportFixture, ReportLimit, func(b []byte) error { _, err := ParseImportReport(b); return err }},
		{bindingFixture, BindingLimit, func(b []byte) error { _, err := ParseBinding(b); return err }},
	} {
		data := []byte(tc.data + strings.Repeat(" ", tc.limit-len(tc.data)))
		if err := tc.parse(data); err != nil {
			t.Fatalf("exact byte limit rejected: %v", err)
		}
	}
}

func TestStrictStringAndUnitLimits(t *testing.T) {
	if _, err := strictJSON([]byte(`"`+strings.Repeat("a", 513)+`"`), ReportLimit, nil); err == nil || err.Error() != "resource-limit" {
		t.Fatalf("string bound: %v", err)
	}
	units := make([]string, 257)
	for i := range units {
		units[i] = `{"id":"unit` + strconv.Itoa(i) + `","repo":"team/unit","language":"go","root":"example.org/unit` + strconv.Itoa(i) + `"}`
	}
	raw := `{"version":"1","units":[` + strings.Join(units, ",") + `],"interfaces":[],"permissions":[],"services":[]}`
	if _, err := ParseSystem([]byte(raw)); err == nil || err.Error() != "resource-limit" {
		t.Fatalf("unit bound: %v", err)
	}
}

func TestAcceptedDecodeBoundaries(t *testing.T) {
	for _, depth := range []int{16, 17} {
		raw := []byte(strings.Repeat("[", depth) + strings.Repeat("]", depth))
		_, err := strictJSON(raw, ReportLimit, nil)
		if depth == 16 && err != nil || depth == 17 && (err == nil || err.Error() != "resource-limit") {
			t.Fatalf("JSON depth %d: %v", depth, err)
		}
		_, err = strictSystem(raw)
		if depth == 16 && err != nil || depth == 17 && (err == nil || err.Error() != "resource-limit") {
			t.Fatalf("YAML depth %d: %v", depth, err)
		}
	}
}

func TestAcceptedStringAndUnitBoundaries(t *testing.T) {
	raw := []byte(`"` + strings.Repeat("a", 512) + `"`)
	if _, err := strictJSON(raw, ReportLimit, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := strictSystem(raw); err != nil {
		t.Fatal(err)
	}
	units := make([]string, 256)
	for i := range units {
		units[i] = `{"id":"unit` + strconv.Itoa(i) + `","repo":"team/unit","language":"go","root":"example.org/unit` + strconv.Itoa(i) + `"}`
	}
	raw = []byte(`{"version":"1","units":[` + strings.Join(units, ",") + `],"interfaces":[],"permissions":[],"services":[]}`)
	if _, err := ParseSystem(raw); err != nil {
		t.Fatal("256 units rejected", err)
	}
}

func TestRepresentativeNearLimitReport(t *testing.T) {
	start := strings.Index(reportFixture, `{"source":`)
	entry := reportFixture[start : len(reportFixture)-2]
	header := reportFixture[:start]
	var data strings.Builder
	data.Grow(ReportLimit)
	data.WriteString(header)
	count := 0
	for {
		next := strings.Replace(entry, `"line":8`, `"line":`+strconv.Itoa(count+1), 1)
		next = strings.Replace(next, `"path":"main.go"`, `"path":"file`+strconv.Itoa(count)+`.go"`, 1)
		comma := ""
		if count > 0 {
			comma = ","
		}
		if data.Len()+len(comma)+len(next)+2 > ReportLimit {
			break
		}
		data.WriteString(comma)
		data.WriteString(next)
		count++
	}
	data.WriteString("]}")
	raw := []byte(data.String())
	if len(raw) < ReportLimit*99/100 {
		t.Fatal("report is not near the byte limit")
	}
	report, err := ParseImportReport(raw)
	if err != nil || report == nil || len(report.Imports) != count {
		t.Fatalf("near-limit report (%d bytes, %d imports): %v", len(raw), count, err)
	}
}
