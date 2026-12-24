package code

import (
	"context"
	"fmt"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/autarchy-ai/starchart/internal/finding"
	"github.com/autarchy-ai/starchart/internal/model"
)

// CheckActive checks the import path and method prohibitions of the model
// against the one Go build that the environment selects. A Graph cannot
// prove a path, because it can join files from different ports. A model
// without these prohibitions needs no load. Incomplete evidence gives an
// error and no findings.
func CheckActive(ctx context.Context, dir string, m *model.Model) ([]finding.Finding, error) {
	return checkActiveWithLoader(ctx, dir, m, load)
}

func checkActiveWithLoader(ctx context.Context, dir string, m *model.Model, query inspectionLoader) ([]finding.Finding, error) {
	active := *m
	active.Rules = slices.DeleteFunc(slices.Clone(m.Rules), func(r model.Rule) bool {
		return len(r.ForbidReachable) == 0 && len(r.ForbidMethods) == 0
	})
	if len(active.Rules) == 0 {
		return nil, nil
	}
	tests := slices.ContainsFunc(active.Rules, func(r model.Rule) bool { return r.Scope.TestFiles })
	evidence := inspectionEvidence{sources: make(map[*packages.Package]InspectionSelector)}
	build, err := loadInspection(ctx, dir, tests, false, query, &evidence)
	if err != nil {
		return nil, err
	}
	graph, err := buildInspectionPathGraph(ctx, &evidence, tests)
	if err != nil {
		return nil, err
	}
	c := activeChecker{model: &active, build: build, graph: graph}
	if err = c.selectMethods(ctx); err != nil {
		return nil, err
	}
	for _, entry := range build.entries {
		source := evidence.sources[entry.pkg]
		rules := c.sourceRules(source)
		if err = c.checkReachable(ctx, source, rules); err != nil {
			return nil, err
		}
		if err = c.checkMethods(ctx, entry, rules); err != nil {
			return nil, err
		}
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	return c.findings, nil
}

// activeChecker applies the rule scopes of a checker to one Go build.
type activeChecker struct {
	checker

	build inspectionBuild
	graph inspectionPathGraph
	// methods are the different forbidden methods, and targets maps each
	// declaration of one of them to its index.
	methods []model.Method
	targets map[types.Object]int
}

// sourceRules returns the rules that apply to the files of one package
// variant. Only a production variant outside test support is production
// code. The files of an external test belong to the package that they test.
func (c *activeChecker) sourceRules(source InspectionSelector) []model.Rule {
	pkg := source.Path
	if source.Variant == externalVariant {
		pkg = source.ForTest
	}
	layer, ok := model.LayerOf(c.model, pkg)
	if !ok {
		return nil
	}
	owner, _ := componentOwner(c.model, pkg)
	return c.rules(layer, owner, !c.production(source))
}

func (c *activeChecker) production(p InspectionSelector) bool {
	return p.Variant == productionVariant && !isTestSupport(c.model, p.Path)
}

// checkReachable reports one shortest path from source to each package that
// a rule forbids. Rules with and without tests need separate searches.
func (c *activeChecker) checkReachable(ctx context.Context, source InspectionSelector, rules []model.Rule) error {
	for _, tests := range []bool{false, true} {
		scoped := slices.DeleteFunc(slices.Clone(rules), func(r model.Rule) bool {
			return len(r.ForbidReachable) == 0 || r.Scope.TestFiles != tests
		})
		if len(scoped) == 0 {
			continue
		}
		previous, reached, err := c.searchModule(ctx, source, tests)
		if err != nil {
			return err
		}
		for _, target := range reached {
			if err := c.reportPath(ctx, scoped, previous, source, target); err != nil {
				return err
			}
		}
	}
	return nil
}

// searchModule returns the packages of the module that source reaches through
// one or more imports. Without tests, only production code imports a package.
func (c *activeChecker) searchModule(ctx context.Context, source InspectionSelector, tests bool) (map[InspectionSelector]inspectionPredecessor, []InspectionSelector, error) {
	next := func(p InspectionSelector) []InspectionStep {
		if !tests && !c.production(p) {
			return nil
		}
		return c.graph.edges[p]
	}
	previous, order, err := searchInspectionPaths(ctx, source, next, func(InspectionSelector) bool { return false })
	if err != nil {
		return nil, nil, err
	}
	return previous, slices.DeleteFunc(order[1:], func(p InspectionSelector) bool { return !c.graph.sources[p] }), nil
}

// reportPath adds a finding for each rule that forbids the reached target.
func (c *activeChecker) reportPath(ctx context.Context, rules []model.Rule, previous map[InspectionSelector]inspectionPredecessor, source, target InspectionSelector) error {
	for _, r := range rules {
		if !slices.ContainsFunc(r.ForbidReachable, func(pattern string) bool { return model.MatchPattern(pattern, target.Path) }) {
			continue
		}
		steps, _, err := reconstructInspectionPath(ctx, previous, source, target)
		if err != nil {
			return err
		}
		var path strings.Builder
		path.WriteString("path " + source.Path)
		for _, s := range steps {
			_, _ = fmt.Fprintf(&path, " -> %s at %s:%d:%d", s.To.Path, s.File, s.Line, s.Column)
		}
		c.add(ruleFinding(r, File{Name: steps[0].File}, steps[0].Line, path.String()))
	}
	return nil
}

// selectMethods finds the declarations of the forbidden methods in every
// package variant of the build. A method without a declaration has no use.
func (c *activeChecker) selectMethods(ctx context.Context) error {
	for _, r := range c.model.Rules {
		c.methods = append(c.methods, r.ForbidMethods...)
	}
	slices.SortFunc(c.methods, func(a, b model.Method) int { return strings.Compare(a.String(), b.String()) })
	c.methods = slices.Compact(c.methods)
	c.targets = make(map[types.Object]int)
	for _, p := range c.build.graph {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := c.selectPackageMethods(p); err != nil {
			return err
		}
	}
	return nil
}

func (c *activeChecker) selectPackageMethods(p *packages.Package) error {
	for i, m := range c.methods {
		if p.PkgPath != m.Package {
			continue
		}
		if p.IllTyped || p.Types == nil {
			return ErrInspectionIncomplete
		}
		if obj, _ := semanticMethod(p.Types, selectorCandidate{path: m.Package, receiver: m.Receiver, name: m.Name}); obj != nil {
			c.targets[semanticOrigin(obj)] = i
		}
	}
	return nil
}

// checkMethods reports each use of a forbidden method in the files of one
// package variant.
func (c *activeChecker) checkMethods(ctx context.Context, entry inspectedPackage, rules []model.Rule) error {
	if !slices.ContainsFunc(rules, func(r model.Rule) bool { return len(r.ForbidMethods) > 0 }) {
		return nil
	}
	if err := semanticPackage(entry.pkg); err != nil {
		return err
	}
	uses := make([]InspectionSymbolResult, len(c.methods))
	typed, err := c.build.scanReferences(ctx, entry, c.targets, uses)
	if err != nil {
		return err
	}
	if !typed {
		return ErrInspectionIncomplete
	}
	for i, m := range c.methods {
		for _, r := range rules {
			if !slices.Contains(r.ForbidMethods, m) {
				continue
			}
			for _, use := range uses[i].References {
				what := fmt.Sprintf("use of %s at %s:%d:%d", m, use.Site.File, use.Site.Line, use.Site.Column)
				c.add(ruleFinding(r, File{Name: use.Site.File}, use.Site.Line, what))
			}
		}
	}
	return nil
}
