package code

import (
	"context"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/autarchy-ai/starchart/internal/model"
)

const (
	gapRevisionMismatch   = "revision-mismatch"
	gapUnresolvedProvider = "unresolved-provider"
	gapInsufficientDetail = "insufficient-detail"
)

// SystemResult keeps observed imports separate from declared service intent.
type SystemResult struct {
	Version  string        `json:"version"`
	Reports  []ReportInfo  `json:"reports"`
	Imports  []Observation `json:"imports"`
	Services []Declaration `json:"services"`
	Findings []Denial      `json:"findings"`
	Gaps     []Gap         `json:"gaps"`
}

// ReportInfo preserves the scope and provenance of valid evidence.
type ReportInfo struct {
	Unit     string           `json:"unit"`
	Revision string           `json:"revision"`
	Producer model.Producer   `json:"producer"`
	Scope    model.BuildScope `json:"scope"`
	Coverage model.Coverage   `json:"coverage"`
}

// Observation is a verified cross-unit import with its authorization decision.
type Observation struct {
	Consumer         string           `json:"consumer"`
	Provider         string           `json:"provider"`
	ConsumerRevision string           `json:"consumerRevision"`
	ProviderRevision string           `json:"providerRevision"`
	Source           string           `json:"source"`
	Target           string           `json:"target"`
	Site             model.Site       `json:"site"`
	Resolution       model.Resolution `json:"resolution"`
	Interface        string           `json:"interface,omitempty"`
	Decision         string           `json:"decision"`
}

// Declaration records policy intent only.
type Declaration struct {
	Consumer  string `json:"consumer"`
	Provider  string `json:"provider"`
	Interface string `json:"interface"`
	Service   string `json:"service"`
}

// Denial includes the full evidence and actionable repair.
type Denial struct {
	Observation Observation `json:"observation"`
	Rule        string      `json:"rule"`
	Message     string      `json:"message"`
	Fix         string      `json:"fix"`
}

// Gap prevents success when evidence is incomplete or invalid.
type Gap struct {
	Rule     string      `json:"rule"`
	Unit     string      `json:"unit,omitempty"`
	Provider string      `json:"provider,omitempty"`
	Site     *model.Site `json:"site,omitempty"`
	Message  string      `json:"message"`
	Fix      string      `json:"fix"`
}

// NewSystemResult returns a versioned result with all arrays present.
func NewSystemResult() SystemResult {
	return SystemResult{Version: "1", Reports: []ReportInfo{}, Imports: []Observation{}, Services: []Declaration{}, Findings: []Denial{}, Gaps: []Gap{}}
}

// OK requires complete evidence without denials.
func (r *SystemResult) OK() bool { return len(r.Findings) == 0 && len(r.Gaps) == 0 }

// AddGap adds a fixed diagnostic without copying raw error strings.
func (r *SystemResult) AddGap(rule, unit string) {
	r.Gaps = append(r.Gaps, systemGap(rule, unit))
}

func systemGap(rule, unit string) Gap {
	fix := "Supply valid, complete inputs."
	switch rule {
	case "missing-report":
		fix = "Supply -report " + unit + "=FILE."
	case "missing-expectation":
		fix = "Supply -expect " + unit + "=REV."
	case "missing-binding", model.RuleInvalidBinding:
		fix = "Supply an independent CI binding for the exact selection."
	case gapUnresolvedProvider:
		fix = "Give the exact provider selection and revision in the report. For a Go report, use starchart inspect -bind."
	case gapRevisionMismatch:
		fix = "Regenerate the report at the expected checkout revision."
	case gapInsufficientDetail:
		fix = "Supply a report with exact import targets for the provider."
	case model.RuleResourceLimit:
		fix = "Reduce the input size or split the comparison."
	}
	return Gap{Rule: rule, Unit: unit, Message: "The comparison lacks valid evidence.", Fix: fix}
}

// Normalize orders and deduplicates results, reserving one slot for overflow.
func (r *SystemResult) Normalize() {
	r.Reports = ordered(r.Reports)
	r.Imports = ordered(r.Imports)
	r.Services = ordered(r.Services)
	r.Findings = ordered(r.Findings)
	r.Gaps = ordered(r.Gaps)
	overflow := systemGap(model.RuleResourceLimit, "")
	if i := slices.Index(r.Gaps, overflow); i >= 0 {
		r.Gaps = append(slices.Delete(r.Gaps, i, i+1), overflow)
	}
	count := len(r.Reports) + len(r.Imports) + len(r.Services) + len(r.Findings) + len(r.Gaps)
	if count <= model.ResultLimit {
		return
	}
	r.Gaps = slices.DeleteFunc(r.Gaps, func(g Gap) bool { return g == overflow })
	left := model.ResultLimit - 1
	r.Reports = take(r.Reports, &left)
	r.Imports = take(r.Imports, &left)
	r.Services = take(r.Services, &left)
	r.Findings = take(r.Findings, &left)
	r.Gaps = take(r.Gaps, &left)
	r.Gaps = append(r.Gaps, overflow)
}
func take[T any](items []T, left *int) []T { n := min(len(items), *left); *left -= n; return items[:n] }
func ordered[T any](items []T) []T {
	type entry struct {
		key   string
		value T
	}
	entries := make([]entry, len(items))
	for i, v := range items {
		b, _ := json.Marshal(v, json.Deterministic(true))
		entries[i] = entry{string(b), v}
	}
	slices.SortFunc(entries, func(a, b entry) int { return strings.Compare(a.key, b.key) })
	result := make([]T, 0, len(entries))
	last := ""
	for i, e := range entries {
		if i == 0 || e.key != last {
			result = append(result, e.value)
		}
		last = e.key
	}
	return result
}

type systemChecker struct {
	policy          *model.System
	result          SystemResult
	units           map[string]model.Unit
	reports         map[string]model.ImportReport
	bindings        map[string]model.Binding
	used            map[string]bool
	blocked         map[string]bool
	invalidBindings map[string]bool
	seen            map[resultKey]bool
	public          map[string]model.Interface
	grants          map[model.Grant]bool
	owners          map[string]model.Unit
	pythonParents   map[string]bool
}

// CheckSystem compares already validated local evidence. It never loads code.
func CheckSystem(ctx context.Context, s *model.System, reports []model.ImportReport, expected map[string]string, bindings []model.Binding, inputGaps ...Gap) SystemResult {
	c := systemChecker{policy: s, result: NewSystemResult(), units: map[string]model.Unit{}, reports: map[string]model.ImportReport{}, bindings: map[string]model.Binding{}, used: map[string]bool{}, blocked: map[string]bool{}, invalidBindings: map[string]bool{}, seen: map[resultKey]bool{}, public: map[string]model.Interface{}, grants: map[model.Grant]bool{}}
	if s == nil || s.Validate() != nil {
		c.addGap(model.RuleInvalidModel, "")
		return c.result
	}
	count := 0
	for _, r := range reports {
		if len(r.Imports) > model.ImportLimit-count {
			c.addGap(model.RuleResourceLimit, "")
			return c.result
		}
		count += len(r.Imports)
	}
	if len(inputGaps)+len(s.Services) > model.ResultLimit-1 || len(reports) > model.ResultLimit || len(bindings) > model.ResultLimit || len(expected) > model.ResultLimit {
		c.addGap(model.RuleResourceLimit, "")
		return c.result
	}
	for _, g := range inputGaps {
		addResult(&c, "gap", &c.result.Gaps, g)
		if g.Unit != "" {
			c.blocked[g.Unit] = true
		}
	}
	c.indexPolicy()
	c.indexReports(reports, expected)
	c.indexBindings(bindings)
	c.compareReports(ctx)
	for _, key := range slices.Sorted(maps.Keys(c.bindings)) {
		b := c.bindings[key]
		if !c.used[key] && !c.invalidBindings[key] {
			g := systemGap(model.RuleInvalidBinding, b.Consumer)
			g.Provider = b.Provider
			addResult(&c, "gap", &c.result.Gaps, g)
		}
	}
	if ctx.Err() != nil {
		c.addGap("input-error", "")
	}
	c.result.Normalize()
	return c.result
}

// Keep at most one excess distinct entry to signal overflow at finalization.
// Serialization touches only the new entry; ordering happens in Normalize.
type resultKey struct{ kind, value string }

func addResult[T any](c *systemChecker, kind string, entries *[]T, entry T) {
	if c.entries() > model.ResultLimit {
		return
	}
	data, _ := json.Marshal(entry, json.Deterministic(true))
	key := resultKey{kind: kind, value: string(data)}
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	*entries = append(*entries, entry)
}

func (c *systemChecker) addGap(rule, unit string) {
	addResult(c, "gap", &c.result.Gaps, systemGap(rule, unit))
}

func (c *systemChecker) entries() int {
	r := c.result
	return len(r.Reports) + len(r.Imports) + len(r.Services) + len(r.Findings) + len(r.Gaps)
}
func (c *systemChecker) block(rule, unit string) { c.addGap(rule, unit); c.blocked[unit] = true }
func (c *systemChecker) indexReports(reports []model.ImportReport, expected map[string]string) {
	for id := range expected {
		if _, ok := c.units[id]; !ok {
			c.addGap("unknown-unit", "")
		}
	}
	for _, r := range reports {
		c.indexReport(r, expected)
	}
	for _, u := range c.policy.Units {
		if _, ok := expected[u.ID]; !ok {
			c.block("missing-expectation", u.ID)
		}
		if _, ok := c.reports[u.ID]; !ok {
			c.block("missing-report", u.ID)
		}
	}
	for _, u := range c.policy.Units {
		if !c.blocked[u.ID] {
			r := c.reports[u.ID]
			addResult(c, "report", &c.result.Reports, ReportInfo{Unit: r.Unit, Revision: r.Revision, Producer: r.Producer, Scope: r.Scope, Coverage: r.Coverage})
		}
	}
}
func (c *systemChecker) indexBindings(bindings []model.Binding) {
	for _, b := range bindings {
		_, consumer := c.units[b.Consumer]
		_, provider := c.units[b.Provider]
		key := b.Consumer + "/" + b.Provider
		if _, exists := c.bindings[key]; exists || !consumer || !provider || b.Consumer == b.Provider {
			c.invalidBindings[key] = true
			g := systemGap(model.RuleInvalidBinding, b.Consumer)
			g.Provider = b.Provider
			addResult(c, "gap", &c.result.Gaps, g)
			continue
		}
		c.bindings[key] = b
	}
}
func (c *systemChecker) gap(rule string, r model.ImportReport, im model.ImportEvidence, provider string) {
	g := systemGap(rule, r.Unit)
	g.Provider = provider
	site := im.Site
	g.Site = &site
	addResult(c, "gap", &c.result.Gaps, g)
}
func (c *systemChecker) compare(r model.ImportReport, im model.ImportEvidence) {
	language := r.Scope.Language
	selection := im.Resolution
	provider := c.owner(language, im.Target)
	providerID := ""
	if provider != nil {
		providerID = provider.ID
	}
	if selection.Kind == unknownImportKind {
		c.gap(gapUnresolvedProvider, r, im, providerID)
		return
	}
	needsSubmodule := c.pythonParents[im.Target] || provider != nil && providerID != r.Unit
	if language == model.Python && selection.Detail == "collapsed" && needsSubmodule {
		c.gap(gapInsufficientDetail, r, im, providerID)
		return
	}
	if !c.consistent(language, im, provider) {
		c.gap(gapUnresolvedProvider, r, im, providerID)
		return
	}
	if provider == nil {
		return
	}
	if provider.ID == r.Unit {
		if selection.Revision != "" && selection.Revision != r.Revision {
			c.gap(gapRevisionMismatch, r, im, provider.ID)
		}
		return
	}
	if c.blocked[provider.ID] {
		return
	}
	if selection.Revision == "" {
		c.gap(gapUnresolvedProvider, r, im, provider.ID)
		return
	}
	if selection.Revision != c.reports[provider.ID].Revision {
		c.gap(gapRevisionMismatch, r, im, provider.ID)
		return
	}
	c.compareBinding(r, im, provider)
}

func (c *systemChecker) compareBinding(r model.ImportReport, im model.ImportEvidence, provider *model.Unit) {
	selection := im.Resolution
	key := r.Unit + "/" + provider.ID
	if c.invalidBindings[key] {
		c.gap(model.RuleInvalidBinding, r, im, provider.ID)
		return
	}
	b, ok := c.bindings[key]
	if !ok {
		c.gap("missing-binding", r, im, provider.ID)
		return
	}
	c.used[key] = true
	if !sameResolution(selection, b.Resolution) {
		c.gap(model.RuleInvalidBinding, r, im, provider.ID)
		return
	}
	c.authorize(r, im, provider)
}

// sameResolution compares the full selections and revisions by value.
func sameResolution(a, b model.Resolution) bool {
	left, _ := json.Marshal(a, json.Deterministic(true))
	right, _ := json.Marshal(b, json.Deterministic(true))
	return string(left) == string(right)
}

func (c *systemChecker) consistent(language string, im model.ImportEvidence, provider *model.Unit) bool {
	r := im.Resolution
	if language == "go" {
		return c.consistentGo(im, provider)
	}

	if r.Kind != model.Python || !model.NativeWithin(model.Python, im.Target, r.Package) {
		return false
	}
	if c.pythonParents[r.Package] {
		return false
	}
	return provider == nil || r.Package == provider.Root
}

// owner resolves the deepest native root through segment lookups.
func (c *systemChecker) owner(language, name string) *model.Unit {
	separator := "/"
	if language == model.Python {
		separator = "."
	}
	for {
		if u, ok := c.owners[language+":"+name]; ok {
			return &u
		}
		i := strings.LastIndex(name, separator)
		if i < 0 {
			return nil
		}
		name = name[:i]
	}
}

func (c *systemChecker) indexPolicy() {
	c.owners = make(map[string]model.Unit, len(c.policy.Units))
	c.pythonParents = map[string]bool{}
	for _, u := range c.policy.Units {
		c.units[u.ID] = u
		c.owners[u.Language+":"+u.Root] = u
		c.indexPythonParents(u)
	}
	for _, in := range c.policy.Interfaces {
		for _, name := range in.Imports {
			c.public[c.units[in.Owner].Language+":"+name] = in
		}
	}
	for _, g := range c.policy.Permissions {
		c.grants[g] = true
	}
	for _, g := range c.policy.Services {
		for _, in := range c.policy.Interfaces {
			if in.Owner == g.Provider && in.ID == g.Interface {
				addResult(c, "service", &c.result.Services, Declaration{Consumer: g.Consumer, Provider: g.Provider, Interface: g.Interface, Service: in.Service})
			}
		}
	}
}

func (c *systemChecker) compareReports(ctx context.Context) {
	for _, u := range c.policy.Units {
		if c.blocked[u.ID] {
			continue
		}
		r := c.reports[u.ID]
		for _, im := range r.Imports {
			if ctx.Err() != nil {
				c.addGap("input-error", "")
				return
			}
			c.compare(r, im)
			if c.entries() > model.ResultLimit {
				return
			}
		}
	}
}

func (c *systemChecker) indexReport(r model.ImportReport, expected map[string]string) {
	u, ok := c.units[r.Unit]
	if !ok {
		c.addGap("unknown-unit", "")
		return
	}
	if _, ok := c.reports[r.Unit]; ok {
		c.block("duplicate-input", r.Unit)
		return
	}
	c.reports[r.Unit] = r
	if r.Scope.Language != u.Language {
		c.block(model.RuleInvalidReport, r.Unit)
	}
	if revision, exists := expected[r.Unit]; exists && (r.Revision != revision || !model.ValidRevision(r.Revision)) {
		c.block(gapRevisionMismatch, r.Unit)
	}
	if r.Coverage.Status != "complete" || len(r.Coverage.Gaps) > 0 {
		c.block("incomplete-coverage", r.Unit)
	}
	if !c.validSources(r, u.Language) {
		c.block(model.RuleInvalidReport, r.Unit)
	}
}

func (c *systemChecker) validSources(r model.ImportReport, language string) bool {
	for _, im := range r.Imports {
		owner := c.owner(language, im.Source)
		if owner == nil || owner.ID != r.Unit {
			return false
		}
	}
	return true
}

func (c *systemChecker) consistentGo(im model.ImportEvidence, provider *model.Unit) bool {
	r := im.Resolution

	if r.Kind == standardImportKind {
		return provider == nil && model.IsStandard(im.Target)
	}
	if r.Kind != "go" || !model.Within(im.Target, r.Module) {
		return false
	}
	if provider != nil && r.Module != provider.Root {
		return false
	}
	return c.consistentReplacement(r.Replacement, provider)
}

func (c *systemChecker) consistentReplacement(rep *model.Replacement, provider *model.Unit) bool {
	if rep == nil {
		return true
	}
	if rep.Local != "" {
		return provider != nil && rep.Local == provider.ID
	}
	other := c.owner("go", rep.Module)
	return other == nil || provider != nil && other.ID == provider.ID
}

func (c *systemChecker) authorize(r model.ImportReport, im model.ImportEvidence, provider *model.Unit) {
	observation := Observation{Consumer: r.Unit, Provider: provider.ID, ConsumerRevision: r.Revision, ProviderRevision: im.Resolution.Revision, Source: im.Source, Target: im.Target, Site: im.Site, Resolution: im.Resolution, Decision: "allow"}
	in, public := c.public[r.Scope.Language+":"+im.Target]
	rule, message, fix := "", "", ""
	if !public {
		rule = "private-import"
		message = "The target is not a public interface."
		fix = "Import an exact public name from the provider."
	} else {
		observation.Interface = in.ID
		if !c.grants[model.Grant{Consumer: r.Unit, Provider: provider.ID, Interface: in.ID}] {
			rule = "missing-permission"
			message = "The consumer has no permission for this interface."
			fix = "Add permission for " + r.Unit + " to use " + provider.ID + "/" + in.ID + "."
		}
	}
	if rule != "" {
		observation.Decision = "deny"
		addResult(c, "finding", &c.result.Findings, Denial{Observation: observation, Rule: rule, Message: message, Fix: fix})
	}
	addResult(c, "import", &c.result.Imports, observation)
}

func (c *systemChecker) indexPythonParents(u model.Unit) {
	if u.Language != model.Python {
		return
	}
	parent := u.Root
	for {
		i := strings.LastIndex(parent, ".")
		if i < 0 {
			return
		}
		parent = parent[:i]
		c.pythonParents[parent] = true
	}
}
