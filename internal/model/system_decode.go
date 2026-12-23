package model

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Input validation rules are shared by parsers and system comparison diagnostics.
const (
	RuleResourceLimit  = "resource-limit"
	RuleInvalidReport  = "invalid-report"
	RuleInvalidModel   = "invalid-model"
	RuleInvalidBinding = "invalid-binding"
)

// Limits bound input processing before evidence comparison.
const (
	ModelLimit     = 1 << 20
	ReportLimit    = 8 << 20
	BindingLimit   = 4 << 10
	AggregateLimit = 32 << 20
	ImportLimit    = 100000
	ResultLimit    = 1000
)

// InputError gives a safe rule without including untrusted input.
type InputError struct{ Rule string }

func (e *InputError) Error() string { return e.Rule }
func invalid(rule string) error     { return &InputError{Rule: rule} }

var pathSegment = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// SafePath accepts only relative forward-slash paths with ordinary segments.
func SafePath(p string) bool {
	if p == "" {
		return false
	}
	for s := range strings.SplitSeq(p, "/") {
		if s == "." || s == ".." || !pathSegment.MatchString(s) {
			return false
		}
	}
	return true
}

func safeString(s string) bool {
	return len(s) <= 512 && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

func strictJSON(data []byte, limit int, dst any) (any, error) {
	if len(data) > limit {
		return nil, invalid(RuleResourceLimit)
	}
	if err := checkJSONTokens(data); err != nil {
		return nil, err
	}
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, invalid(RuleInvalidReport)
	}
	if dst != nil {
		if err := json.Unmarshal(data, dst, json.RejectUnknownMembers(true)); err != nil {
			return nil, invalid(RuleInvalidReport)
		}
	}
	return doc, nil
}

func strictSystem(data []byte) (any, error) {
	if len(data) > ModelLimit {
		return nil, invalid(RuleResourceLimit)
	}
	if !utf8.Valid(data) {
		return nil, invalid(RuleInvalidModel)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root, extra yaml.Node
	if err := dec.Decode(&root); err != nil {
		return nil, invalid(RuleInvalidModel)
	}
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, invalid(RuleInvalidModel)
	}
	if err := checkNode(&root, 0); err != nil {
		return nil, err
	}
	var doc any
	if err := root.Decode(&doc); err != nil {
		return nil, invalid(RuleInvalidModel)
	}
	return doc, nil
}

func checkNode(n *yaml.Node, depth int) error {
	if n.Kind == yaml.MappingNode || n.Kind == yaml.SequenceNode {
		depth++
	}
	if depth > 16 {
		return invalid(RuleResourceLimit)
	}
	if err := checkNodeValue(n); err != nil {
		return err
	}
	if n.Kind == yaml.MappingNode {
		if err := checkKeys(n); err != nil {
			return err
		}
	}

	for _, c := range n.Content {
		if err := checkNode(c, depth); err != nil {
			return err
		}
	}
	return nil
}

func checkKeys(n *yaml.Node) error {
	keys := map[string]bool{}
	for i := 0; i < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind != yaml.ScalarNode || k.Tag != "!!str" || k.Value == "<<" || keys[k.Value] {
			return invalid(RuleInvalidModel)
		}
		keys[k.Value] = true
	}
	return nil
}

func checkJSONTokens(data []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		token, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return invalid(RuleInvalidReport)
		}
		if dec.StackDepth() > 16 {
			return invalid(RuleResourceLimit)
		}
		if token.Kind() == '"' {
			if err := checkScalar(token.String(), RuleInvalidReport); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkScalar(value, rule string) error {
	if len(value) > 512 {
		return invalid(RuleResourceLimit)
	}
	if !safeString(value) {
		return invalid(rule)
	}
	return nil
}

func checkNodeValue(n *yaml.Node) error {
	if n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return invalid(RuleInvalidModel)
	}
	if n.Kind == yaml.ScalarNode {
		if n.Tag != "!!str" {
			return invalid(RuleInvalidModel)
		}
		if err := checkScalar(n.Value, RuleInvalidModel); err != nil {
			return err
		}
	}

	return nil
}
