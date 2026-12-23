package model

import (
	"encoding/json/v2"
	"regexp"
	"strings"

	"golang.org/x/mod/module"

	"github.com/autarchy-ai/starchart/schema"
)

// ImportReport contains observations for exactly one build configuration.
type ImportReport struct {
	Version  string           `json:"version"`
	Producer Producer         `json:"producer"`
	Unit     string           `json:"unit"`
	Revision string           `json:"revision"`
	Scope    BuildScope       `json:"scope"`
	Coverage Coverage         `json:"coverage"`
	Imports  []ImportEvidence `json:"imports"`
}

// Producer names the independent report producer.
type Producer struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// BuildScope records the producer configuration, never the comparison host.
type BuildScope struct {
	Language    string   `json:"language"`
	GOOS        string   `json:"goos,omitempty"`
	GOARCH      string   `json:"goarch,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Cgo         *bool    `json:"cgo,omitempty"`
	Tests       bool     `json:"tests"`
	Interpreter string   `json:"interpreter,omitempty"`
	Platform    string   `json:"platform,omitempty"`
}

// Coverage distinguishes complete empty evidence from inspection gaps.
type Coverage struct {
	Status string   `json:"status"`
	Gaps   []string `json:"gaps"`
}

// Site is a physical unit-relative source position, never a file to open.
type Site struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// ImportEvidence records one native source and target selection.
type ImportEvidence struct {
	Source     string     `json:"source"`
	Target     string     `json:"target"`
	Site       Site       `json:"site"`
	Resolution Resolution `json:"resolution"`
}

// Resolution preserves the entire dependency selection for CI binding.
type Resolution struct {
	Kind        string       `json:"kind"`
	Module      string       `json:"module,omitempty"`
	Version     string       `json:"version,omitempty"`
	Replacement *Replacement `json:"replacement,omitempty"`
	Package     string       `json:"package,omitempty"`
	Detail      string       `json:"detail,omitempty"`
	Revision    string       `json:"revision,omitempty"`
}

// Replacement identifies a build input without exposing a host path.
type Replacement struct {
	Local   string `json:"local,omitempty"`
	Module  string `json:"module,omitempty"`
	Version string `json:"version,omitempty"`
}

// Binding independently binds one ordered unit pair to its full selection.
type Binding struct {
	Consumer   string     `json:"consumer"`
	Provider   string     `json:"provider"`
	Resolution Resolution `json:"resolution"`
}

var revisionPattern = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)
var identityPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)

// ValidRevision rejects abbreviated and null Git object IDs.
func ValidRevision(s string) bool {
	return revisionPattern.MatchString(s) && strings.Trim(s, "0") != ""
}

// ValidUnitID checks a command input unit identifier.
func ValidUnitID(s string) bool { return identityPattern.MatchString(s) }

func validSelection(r Resolution) bool {
	if r.Revision != "" && !ValidRevision(r.Revision) {
		return false
	}
	switch r.Kind {
	case "go":
		if module.CheckPath(r.Module) != nil || r.Version != "local" && !remoteSelection(r.Module, r.Version) {
			return false
		}
		if p := r.Replacement; p != nil {
			if p.Local != "" {
				return ValidUnitID(p.Local)
			}
			return remoteSelection(p.Module, p.Version)
		}
		return true
	case Python:
		return NativeName(Python, r.Package)
	case "standard", "unknown":
		return true
	default:
		return false
	}
}

// ParseImportReport validates strict JSON, shape and native evidence fields.
func ParseImportReport(data []byte) (*ImportReport, error) {
	doc, err := strictJSON(data, ReportLimit, nil)
	if err != nil {
		return nil, err
	}
	if d, ok := doc.(map[string]any); ok && d["version"] != "1" {
		return nil, invalid("unsupported-version")
	}
	v, err := schema.ValidateImportReport(doc)
	if err != nil || len(v) > 0 {
		return nil, invalid(RuleInvalidReport)
	}
	var r ImportReport
	if err := json.Unmarshal(data, &r, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalid(RuleInvalidReport)
	}
	if !ValidRevision(r.Revision) {
		return nil, invalid(RuleInvalidReport)
	}
	for _, im := range r.Imports {
		if !validEvidence(r.Scope.Language, im) {
			return nil, invalid(RuleInvalidReport)
		}
	}
	return &r, nil
}

func validEvidence(language string, im ImportEvidence) bool {
	if !SafePath(im.Site.Path) || !NativeName(language, im.Source) || !NativeName(language, im.Target) || !validSelection(im.Resolution) {
		return false
	}
	kind := im.Resolution.Kind
	return kind == "unknown" || language == Python && kind == Python || language == "go" && (kind == "go" || kind == "standard")
}

// ParseBinding accepts only a full Go or exact Python selection with revision.
func ParseBinding(data []byte) (*Binding, error) {
	var b Binding
	doc, err := strictJSON(data, BindingLimit, &b)
	if err != nil {
		if err.Error() == RuleResourceLimit {
			return nil, err
		}
		return nil, invalid(RuleInvalidBinding)
	}
	if !ValidUnitID(b.Consumer) || !ValidUnitID(b.Provider) || b.Consumer == b.Provider || !ValidRevision(b.Resolution.Revision) {
		return nil, invalid(RuleInvalidBinding)
	}
	fields, ok := doc.(map[string]any)
	if !ok {
		return nil, invalid(RuleInvalidBinding)
	}
	v, err := schema.ValidateResolution(fields["resolution"])
	if err != nil || len(v) > 0 || !validSelection(b.Resolution) || b.Resolution.Kind != "go" && (b.Resolution.Kind != Python || b.Resolution.Detail != "exact") {
		return nil, invalid(RuleInvalidBinding)
	}
	return &b, nil
}

// MarshalJSON preserves the exact language-specific scope, including empty Go tags.
func (s BuildScope) MarshalJSON() ([]byte, error) {
	if s.Language == "go" {
		tags := s.Tags
		if tags == nil {
			tags = []string{}
		}
		return json.Marshal(struct {
			Language string   `json:"language"`
			GOOS     string   `json:"goos"`
			GOARCH   string   `json:"goarch"`
			Tags     []string `json:"tags"`
			Cgo      *bool    `json:"cgo"`
			Tests    bool     `json:"tests"`
		}{s.Language, s.GOOS, s.GOARCH, tags, s.Cgo, s.Tests})
	}
	return json.Marshal(struct {
		Language    string `json:"language"`
		Interpreter string `json:"interpreter"`
		Platform    string `json:"platform"`
		Tests       bool   `json:"tests"`
	}{s.Language, s.Interpreter, s.Platform, s.Tests})
}

func remoteSelection(path, version string) bool {
	return module.CanonicalVersion(version) == version && module.Check(path, version) == nil
}
