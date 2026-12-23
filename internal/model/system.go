package model

import (
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/mod/module"

	"github.com/autarchy-ai/starchart/schema"
)

// System is the versioned policy for independently checked units.
type System struct {
	Version     string      `json:"version"`
	Units       []Unit      `json:"units"`
	Interfaces  []Interface `json:"interfaces"`
	Permissions []Grant     `json:"permissions"`
	Services    []Grant     `json:"services"`
}

// Unit identifies one native import root in a repository.
type Unit struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	Language string `json:"language"`
	Root     string `json:"root"`
}

// Interface exposes exact imports or an opaque service reference.
type Interface struct {
	Owner   string   `json:"owner"`
	ID      string   `json:"id"`
	Imports []string `json:"imports,omitempty"`
	Service string   `json:"service,omitempty"`
}

// Grant names a consumer and an owner-local interface.
type Grant struct {
	Consumer  string `json:"consumer"`
	Provider  string `json:"provider"`
	Interface string `json:"interface"`
}

// Python is the language identifier for Python import packages.
const Python = "python"

var pythonPart = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

const pythonKeywords = " False None True and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield "

// NativeName validates an absolute import name in its language.
func NativeName(language, name string) bool {
	if language == "go" {
		return module.CheckImportPath(name) == nil
	}
	if language != Python {
		return false
	}
	for p := range strings.SplitSeq(name, ".") {
		if !pythonPart.MatchString(p) || strings.Contains(pythonKeywords, " "+p+" ") {
			return false
		}
	}
	return true
}

// NativeWithin compares names only at a language's namespace boundary.
func NativeWithin(language, name, root string) bool {
	if language == Python {
		return name == root || strings.HasPrefix(name, root+".")
	}
	return Within(name, root)
}

// Owner returns the deepest declared owner of a native import.
func (s *System) Owner(language, name string) *Unit {
	var owner *Unit
	for i := range s.Units {
		u := &s.Units[i]
		if u.Language == language && NativeWithin(language, name, u.Root) && (owner == nil || len(u.Root) > len(owner.Root)) {
			owner = u
		}
	}
	return owner
}

// ParseSystem validates the shape and ownership before returning policy.
func ParseSystem(data []byte) (*System, error) {
	doc, err := strictSystem(data)
	if err != nil {
		return nil, err
	}
	if fields, ok := doc.(map[string]any); ok {
		if units, ok := fields["units"].([]any); ok && len(units) > 256 {
			return nil, invalid(RuleResourceLimit)
		}
	}
	v, err := schema.ValidateSystem(doc)
	if err != nil || len(v) > 0 {
		return nil, invalid(RuleInvalidModel)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, invalid(RuleInvalidModel)
	}
	var s System
	if err := json.Unmarshal(raw, &s, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalid(RuleInvalidModel)
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Validate checks ownership and references that JSON Schema cannot express.
func (s *System) Validate() error {
	units, err := s.unitIndex()
	if err != nil {
		return err
	}
	interfaces, err := s.interfaceIndex(units)
	if err != nil {
		return err
	}
	if err := validateGrants(s.Permissions, false, units, interfaces); err != nil {
		return err
	}
	return validateGrants(s.Services, true, units, interfaces)
}
func (s *System) unitIndex() (map[string]Unit, error) {
	units := map[string]Unit{}
	for _, u := range s.Units {
		if _, ok := units[u.ID]; ok || !NativeName(u.Language, u.Root) {
			return nil, invalid(RuleInvalidModel)
		}
		if u.Language == "go" && module.CheckPath(u.Root) != nil {
			return nil, invalid(RuleInvalidModel)
		}
		for _, p := range units {
			if rootsConflict(u, p) {
				return nil, invalid(RuleInvalidModel)
			}
		}
		units[u.ID] = u
	}
	return units, nil
}
func rootsConflict(a, b Unit) bool {
	if a.Language != b.Language {
		return false
	}
	return a.Root == b.Root || a.Language == Python && (NativeWithin(Python, a.Root, b.Root) || NativeWithin(Python, b.Root, a.Root))
}
func (s *System) interfaceIndex(units map[string]Unit) (map[string]Interface, error) {
	interfaces := map[string]Interface{}
	public := map[string]bool{}
	services := map[string]bool{}
	for _, in := range s.Interfaces {
		u, ok := units[in.Owner]
		key := in.Owner + "/" + in.ID
		if _, exists := interfaces[key]; !ok || exists {
			return nil, invalid(RuleInvalidModel)
		}
		if in.Service != "" {
			if services[in.Service] {
				return nil, invalid(RuleInvalidModel)
			}
			services[in.Service] = true
		}
		if err := s.checkPublic(in, u, public); err != nil {
			return nil, err
		}
		interfaces[key] = in
	}
	return interfaces, nil
}
func (s *System) checkPublic(in Interface, u Unit, public map[string]bool) error {
	for _, name := range in.Imports {
		owner := s.Owner(u.Language, name)
		key := u.Language + ":" + name
		if !NativeName(u.Language, name) || owner == nil || owner.ID != u.ID || public[key] {
			return invalid(RuleInvalidModel)
		}
		if u.Language == "go" && slices.Contains(strings.Split(name, "/"), "internal") {
			return invalid(RuleInvalidModel)
		}
		public[key] = true
	}
	return nil
}
func validateGrants(grants []Grant, service bool, units map[string]Unit, interfaces map[string]Interface) error {
	seen := map[Grant]bool{}
	for _, g := range grants {
		consumer, cok := units[g.Consumer]
		provider, pok := units[g.Provider]
		in, iok := interfaces[g.Provider+"/"+g.Interface]
		if !cok || !pok || !iok || g.Consumer == g.Provider || seen[g] {
			return invalid(RuleInvalidModel)
		}
		if service != (in.Service != "") || !service && consumer.Language != provider.Language {
			return invalid(RuleInvalidModel)
		}
		seen[g] = true
	}
	return nil
}
