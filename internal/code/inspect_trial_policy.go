package code

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/autarchy-ai/starchart/internal/model"
)

// A PolicyEntry is one value of a model field that permits or forbids a dependency.
type PolicyEntry struct {
	// Field is the path of the field in the model format.
	Field string `json:"field"`
	// ID is the layer, component or rule. It is empty for a field of the model.
	ID    string `json:"id"`
	Value string `json:"value"`
}

type policyList []PolicyEntry

func (l *policyList) add(field, id string, values ...string) {
	for _, value := range values {
		*l = append(*l, PolicyEntry{Field: field, ID: id, Value: value})
	}
}

func (l *policyList) sorted() []PolicyEntry {
	slices.SortFunc(*l, func(a, b PolicyEntry) int {
		return cmp.Or(cmp.Compare(a.Field, b.Field), cmp.Compare(a.ID, b.ID), cmp.Compare(a.Value, b.Value))
	})
	return *l
}

func hasRule(m *model.Model, id string) bool {
	return slices.ContainsFunc(m.Rules, func(r model.Rule) bool { return r.ID == id })
}

// permissions gives the sorted entries of m that permit a dependency. An
// exception is a permission only when both models have its rule.
func permissions(m, other *model.Model) []PolicyEntry {
	var l policyList
	for _, layer := range m.Layers {
		l.add("layers.directory", layer.ID, layer.Directory)
		l.add("layers.uses", layer.ID, layer.Uses...)
		for _, external := range layer.External {
			l.add("layers.external", layer.ID, external.Path)
		}
	}
	for _, component := range m.Components {
		l.add("components.depends_on", component.ID, component.DependsOn...)
		l.add("components.modules", component.ID, component.Modules...)
	}
	l.add("test_modules", "", m.TestModules...)
	for _, rule := range m.Rules {
		if hasRule(other, rule.ID) {
			l.add("rules.except_components", rule.ID, rule.ExceptComponents...)
		}
	}
	return l.sorted()
}

// restrictions gives the sorted entries of m that forbid a dependency or
// apply a rule to more code. A false value restricts nothing and has no entry.
// A rule that other does not have is complete here, with its exceptions.
func restrictions(m, other *model.Model) []PolicyEntry {
	var l policyList
	for _, layer := range m.Layers {
		if layer.Isolated {
			l.add("layers.isolated", layer.ID, strconv.FormatBool(true))
		}
	}
	for _, rule := range m.Rules {
		if !hasRule(other, rule.ID) {
			l.add("rules.except_components", rule.ID, rule.ExceptComponents...)
		}
		l.add("rules.scope.layers", rule.ID, rule.Scope.Layers...)
		if rule.Scope.TestFiles {
			l.add("rules.scope.test_files", rule.ID, strconv.FormatBool(true))
		}
		l.add("rules.forbid_imports", rule.ID, rule.ForbidImports...)
		l.add("rules.forbid_symbols", rule.ID, rule.ForbidSymbols...)
		l.add("rules.forbid_reachable", rule.ID, rule.ForbidReachable...)
		for _, method := range rule.ForbidMethods {
			l.add("rules.forbid_methods", rule.ID, method.String())
		}
	}
	return l.sorted()
}

func policyChanges(current, proposed []PolicyEntry) PolicyChanges {
	entry := func(e PolicyEntry) PolicyEntry { return e }
	return PolicyChanges{Added: missing(proposed, current, entry), Removed: missing(current, proposed, entry)}
}
