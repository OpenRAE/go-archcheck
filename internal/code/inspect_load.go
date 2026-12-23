package code

import (
	"context"
	"os"
	"path/filepath"

	"golang.org/x/tools/go/packages"
)

type inspectionBuild struct {
	root    string
	graph   []*packages.Package
	entries []inspectedPackage
	report  Inspection
}

type inspectedPackage struct {
	pkg    *packages.Package
	report InspectionPackage
}

func loadInspection(ctx context.Context, dir string, tests, inventory bool, query inspectionLoader, evidence *inspectionEvidence) (inspectionBuild, error) {
	config, mod, err := inspectionConfig(ctx, dir, tests)
	if err != nil {
		return inspectionBuild{}, err
	}
	root := config.Dir
	roots, err := query(&config, "./...")
	if ctx.Err() != nil {
		return inspectionBuild{}, ctx.Err()
	}
	if err != nil {
		return inspectionBuild{}, ErrInspectionLoad
	}
	if err = inspectionRoots(roots); err != nil {
		return inspectionBuild{}, err
	}
	r := Inspection{Version: "1", Scope: inspectionScope(mod, tests, config.Env), Gaps: []string{}, Packages: []InspectionPackage{}}
	graph, err := inspectionGraph(ctx, roots)
	if err != nil {
		return inspectionBuild{}, err
	}
	standard := map[string]string{}
	if inventory {
		standard, err = standardPackages(ctx, config, graph, query)
		if err != nil {
			return inspectionBuild{}, err
		}
	}
	entries, err := inspectionEntries(ctx, graph, root, mod, tests, standard, evidence)
	if err != nil {
		return inspectionBuild{}, err
	}
	for _, entry := range entries {
		r.Packages = append(r.Packages, entry.report)
	}
	if err = finishInspection(&r); err != nil {
		return inspectionBuild{}, err
	}
	return inspectionBuild{root: root, graph: graph, entries: entries, report: r}, nil
}

func inspectionConfig(ctx context.Context, dir string, tests bool) (packages.Config, string, error) {
	if err := ctx.Err(); err != nil {
		return packages.Config{}, "", err
	}
	mod, err := modulePath(dir)
	if err != nil || !inspectionPath(mod) {
		return packages.Config{}, "", ErrInspectionRoot
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return packages.Config{}, "", ErrInspectionRoot
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return packages.Config{}, "", ErrInspectionRoot
	}
	env := append(os.Environ(), "GOPACKAGESDRIVER=off")
	if err = checkBuildFlags(ctx, root, env); err != nil {
		if ctx.Err() != nil {
			return packages.Config{}, "", ctx.Err()
		}
		return packages.Config{}, "", ErrInspectionLoad
	}
	return packages.Config{Context: ctx, Dir: root, Env: env, Tests: tests, Mode: packages.LoadAllSyntax | packages.NeedModule | packages.NeedForTest}, mod, nil
}
