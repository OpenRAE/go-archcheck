package code

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/autarchy-ai/starchart/internal/model"
)

const (
	shopRevision  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	stockRevision = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	shopModule    = "example.org/shop"
	stockModule   = "example.org/stock"
	stockAPI      = stockModule + "/api"
	vendorStock   = "# " + stockModule + " v1.2.0\n## explicit; go 1.27.0\n" + stockAPI + "\n"
)

// importFixture writes the shop module, which imports stock/api at main.go:3:10, and gives its directory.
func importFixture(t *testing.T, requirements string, files map[string]string) string {
	t.Helper()
	all := map[string]string{
		"shop/go.mod":  "module " + shopModule + "\n\ngo 1.27.0\n\n" + requirements,
		"shop/main.go": "package main\n\nimport _ \"" + stockAPI + "\"\n\nfunc main() {}\n",
	}
	maps.Copy(all, files)
	dir := filepath.Join(inspectFixture(t, all), "shop")
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	return dir
}

func vendoredStock(t *testing.T) string {
	t.Helper()
	return importFixture(t, "require "+stockModule+" v1.2.0\n", map[string]string{
		"shop/vendor/modules.txt":                 vendorStock,
		"shop/vendor/" + stockAPI + "/api.go":     "package api\n",
		"shop/vendor/" + stockModule + "/LICENSE": "",
	})
}

func stockFiles(module string) map[string]string {
	return map[string]string{"stock/go.mod": "module " + module + "\n\ngo 1.27.0\n", "stock/api/api.go": "package api\n"}
}

func goSelection(module, version string, replacement *model.Replacement) model.Resolution {
	return model.Resolution{Kind: "go", Module: module, Version: version, Replacement: replacement}
}

func bindStock(selection model.Resolution) map[string]model.Binding {
	selection.Revision = stockRevision
	return map[string]model.Binding{selection.Module: {Consumer: "shop", Provider: "stock", Resolution: selection}}
}

func reportHeader() model.ImportReport {
	return model.ImportReport{Producer: model.Producer{Name: "starchart", Version: "devel"}, Unit: "shop", Revision: shopRevision}
}

func inspectImports(t *testing.T, dir string, tests bool, bindings map[string]model.Binding) (*model.ImportReport, string) {
	t.Helper()
	data, err := InspectImports(t.Context(), dir, tests, reportHeader(), bindings)
	if err != nil {
		t.Fatal(err)
	}
	report, err := model.ParseImportReport(data)
	if err != nil {
		t.Fatalf("the system check rejects the report: %v", err)
	}
	return report, string(data)
}

func stockImport(resolution model.Resolution) []model.ImportEvidence {
	return []model.ImportEvidence{{Source: shopModule, Target: stockAPI, Site: model.Site{Path: "main.go", Line: 3, Column: 10}, Resolution: resolution}}
}

func checkImports(t *testing.T, dir string, bindings map[string]model.Binding, want []model.ImportEvidence) {
	t.Helper()
	report, _ := inspectImports(t, dir, false, bindings)
	if diff := cmp.Diff(want, report.Imports); diff != "" {
		t.Errorf("imports (-want +got):\n%s", diff)
	}
}

func TestInspectImportsProviderAndSite(t *testing.T) {
	dir := vendoredStock(t)
	t.Setenv("GOFLAGS", "-tags=b,a")
	report, data := inspectImports(t, dir, false, bindStock(goSelection(stockModule, "v1.2.0", nil)))
	resolution := goSelection(stockModule, "v1.2.0", nil)
	resolution.Revision = stockRevision
	want := reportHeader()
	want.Version = "1"
	want.Scope = model.BuildScope{Language: "go", GOOS: "linux", GOARCH: "amd64", Tags: []string{"a", "b"}, Cgo: new(false)}
	want.Coverage = model.Coverage{Status: "complete", Gaps: []string{}}
	want.Imports = stockImport(resolution)
	if diff := cmp.Diff(&want, report); diff != "" {
		t.Errorf("report (-want +got):\n%s", diff)
	}
	if strings.Count(data, "\n") != 1 || !strings.HasSuffix(data, "}\n") {
		t.Errorf("report is not one line: %q", data)
	}
}

func TestInspectImportsLocalPackages(t *testing.T) {
	dir := importFixture(t, "", map[string]string{
		"shop/main.go": "package main\n\nimport (\n\t_ \"example.org/shop/z\"\n\t_ \"fmt\"\n)\n\nfunc main() {}\n",
		"shop/z/z.go":  "package z\n",
	})
	// A binding for the report module never applies.
	checkImports(t, dir, bindStock(goSelection(shopModule, "local", nil)), []model.ImportEvidence{
		{Source: shopModule, Target: shopModule + "/z", Site: model.Site{Path: "main.go", Line: 4, Column: 4}, Resolution: goSelection(shopModule, "local", nil)},
		{Source: shopModule, Target: "fmt", Site: model.Site{Path: "main.go", Line: 5, Column: 4}, Resolution: model.Resolution{Kind: "standard"}},
	})
}

func TestInspectImportsNestedModule(t *testing.T) {
	dir := importFixture(t, "require (\n\t"+stockModule+" v1.2.0\n\t"+stockAPI+" v0.3.0\n)\n", map[string]string{
		"shop/other.go":                                "package main\n\nimport _ \"" + stockModule + "/base\"\n",
		"shop/vendor/modules.txt":                      "# " + stockModule + " v1.2.0\n## explicit; go 1.27.0\n" + stockModule + "/base\n# " + stockAPI + " v0.3.0\n## explicit; go 1.27.0\n" + stockAPI + "\n",
		"shop/vendor/" + stockAPI + "/api.go":          "package api\n",
		"shop/vendor/" + stockModule + "/base/base.go": "package base\n",
	})
	nested := goSelection(stockAPI, "v0.3.0", nil)
	bindings := bindStock(nested)
	nested.Revision = stockRevision
	want := append(stockImport(nested), model.ImportEvidence{Source: shopModule, Target: stockModule + "/base", Site: model.Site{Path: "other.go", Line: 3, Column: 10}, Resolution: goSelection(stockModule, "v1.2.0", nil)})
	checkImports(t, dir, bindings, want)
}

func TestInspectImportsReplacement(t *testing.T) {
	t.Run("local", func(t *testing.T) {
		dir := importFixture(t, "require "+stockModule+" v1.2.0\n\nreplace "+stockModule+" => ../stock\n", stockFiles(stockModule))
		want := goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "stock"})
		bindings := bindStock(want)
		want.Revision = stockRevision
		checkImports(t, dir, bindings, stockImport(want))
		checkImports(t, dir, nil, stockImport(model.Resolution{Kind: "unknown"}))
	})
	t.Run("versioned", func(t *testing.T) {
		dir := importFixture(t, "require "+stockModule+" v1.2.0\n\nreplace "+stockModule+" => example.net/fork v1.4.0\n", map[string]string{
			"shop/vendor/modules.txt":             "# " + stockModule + " v1.2.0 => example.net/fork v1.4.0\n## explicit; go 1.27.0\n" + stockAPI + "\n# " + stockModule + " => example.net/fork v1.4.0\n",
			"shop/vendor/" + stockAPI + "/api.go": "package api\n",
		})
		want := goSelection(stockModule, "v1.2.0", &model.Replacement{Module: "example.net/fork", Version: "v1.4.0"})
		checkImports(t, dir, nil, stockImport(want))
		bindings := bindStock(want)
		want.Revision = stockRevision
		checkImports(t, dir, bindings, stockImport(want))
	})
}

func TestInspectImportsWithoutBinding(t *testing.T) {
	checkImports(t, vendoredStock(t), nil, stockImport(goSelection(stockModule, "v1.2.0", nil)))
}

func TestInspectImportsReplacementDeclaresOtherModule(t *testing.T) {
	requirements := "require " + stockModule + " v1.2.0\n\nreplace " + stockModule + " => ../stock\n"
	bindings := bindStock(goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "stock"}))
	dir := importFixture(t, requirements, stockFiles("example.net/other"))
	checkImports(t, dir, bindings, stockImport(model.Resolution{Kind: "unknown"}))
}

func TestInspectImportsVendoredLocalReplacement(t *testing.T) {
	files := stockFiles(stockModule)
	files["shop/vendor/modules.txt"] = "# " + stockModule + " v1.2.0 => ../stock\n## explicit; go 1.27.0\n" + stockAPI + "\n# " + stockModule + " => ../stock\n"
	files["shop/vendor/"+stockAPI+"/api.go"] = "package api\n"
	dir := importFixture(t, "require "+stockModule+" v1.2.0\n\nreplace "+stockModule+" => ../stock\n", files)
	bindings := bindStock(goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "stock"}))
	checkImports(t, dir, bindings, stockImport(model.Resolution{Kind: "unknown"}))
}

func TestInspectImportsBindingMismatch(t *testing.T) {
	dir := vendoredStock(t)
	for name, selection := range map[string]model.Resolution{
		"version":     goSelection(stockModule, "v1.3.0", nil),
		"replacement": goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "stock"}),
		"module":      goSelection(stockAPI, "v1.2.0", nil),
	} {
		t.Run(name, func(t *testing.T) {
			checkImports(t, dir, bindStock(selection), stockImport(goSelection(stockModule, "v1.2.0", nil)))
		})
	}
	t.Run("local ID", func(t *testing.T) {
		dir := importFixture(t, "require "+stockModule+" v1.2.0\n\nreplace "+stockModule+" => ../stock\n", stockFiles(stockModule))
		bindings := bindStock(goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "other"}))
		checkImports(t, dir, bindings, stockImport(model.Resolution{Kind: "unknown"}))
	})
}

func TestInspectImportsWorkspacePeer(t *testing.T) {
	files := stockFiles(stockModule)
	files["go.work"] = "go 1.27.0\n\nuse (\n\t./shop\n\t./stock\n)\n"
	dir := importFixture(t, "", files)
	t.Setenv("GOWORK", filepath.Join(filepath.Dir(dir), "go.work"))
	want := goSelection(stockModule, "local", nil)
	checkImports(t, dir, nil, stockImport(want))
	bindings := bindStock(want)
	want.Revision = stockRevision
	checkImports(t, dir, bindings, stockImport(want))
}

func TestInspectImportsTestVariants(t *testing.T) {
	dir := importFixture(t, "", map[string]string{
		"shop/main.go":   "package shop\n\nimport _ \"fmt\"\n",
		"shop/x_test.go": "package shop_test\n\nimport _ \"example.org/shop\"\n",
		"shop/i_test.go": "package shop\n",
		"shop/c.go":      "package shop\n\nimport _ \"example.org/shop/z\"\n",
		"shop/z/z.go":    "package z\n",
	})
	report, _ := inspectImports(t, dir, true, nil)
	if !report.Scope.Tests {
		t.Error("the scope omits the tests")
	}
	local := goSelection(shopModule, "local", nil)
	want := []model.ImportEvidence{
		{Source: shopModule, Target: shopModule, Site: model.Site{Path: "x_test.go", Line: 3, Column: 10}, Resolution: local},
		{Source: shopModule, Target: shopModule + "/z", Site: model.Site{Path: "c.go", Line: 3, Column: 10}, Resolution: local},
		{Source: shopModule, Target: "fmt", Site: model.Site{Path: "main.go", Line: 3, Column: 10}, Resolution: model.Resolution{Kind: "standard"}},
	}
	if diff := cmp.Diff(want, report.Imports); diff != "" {
		t.Errorf("imports (-want +got):\n%s", diff)
	}
}

func TestInspectImportsOmitsC(t *testing.T) {
	dir := importFixture(t, "", map[string]string{"shop/main.go": "package main\n\nimport \"C\"\n\nfunc main() {}\n"})
	t.Setenv("CGO_ENABLED", "1")
	report, _ := inspectImports(t, dir, false, nil)
	for _, im := range report.Imports {
		if im.Target == "C" {
			t.Errorf("report names the pseudo-import: %+v", im)
		}
	}
	if report.Scope.Cgo == nil || !*report.Scope.Cgo {
		t.Error("the scope omits cgo")
	}
}

func TestInspectImportsHidesDirectories(t *testing.T) {
	files := stockFiles(stockModule)
	dir := importFixture(t, "", files)
	base := filepath.Dir(dir)
	writeFiles(t, dir, map[string]string{"go.mod": "module " + shopModule + "\n\ngo 1.27.0\n\nrequire " + stockModule + " v1.2.0\n\nreplace " + stockModule + " => " + filepath.Join(base, "stock") + "\n"})
	bound := bindStock(goSelection(stockModule, "v1.2.0", &model.Replacement{Local: "stock"}))
	for name, bindings := range map[string]map[string]model.Binding{"bound": bound, "unbound": nil} {
		if _, data := inspectImports(t, dir, false, bindings); strings.Contains(data, base) || strings.Contains(data, "..") {
			t.Errorf("%s report gives a directory: %s", name, data)
		}
	}
}

func TestInspectImportsRejectsUnsafeName(t *testing.T) {
	dir := importFixture(t, "", map[string]string{"shop/main.go": "package main\n\nfunc main() {}\n", "shop/private marker.go": "package main\n\nimport _ \"fmt\"\n"})
	data, err := InspectImports(t.Context(), dir, false, reportHeader(), nil)
	if !errors.Is(err, ErrImportReport) || data != nil {
		t.Fatalf("report = %q, %v", data, err)
	}
}

func TestInspectImportsUnknownScope(t *testing.T) {
	for name, value := range map[string]string{"GOOS": "", "GOARCH": "", "CGO_ENABLED": "", "GOAMD64": "v3", "GOFLAGS": "-race=false"} {
		t.Run(name, func(t *testing.T) {
			dir := importFixture(t, "", map[string]string{"shop/main.go": "package main\n\nfunc main() {}\n"})
			t.Setenv(name, value)
			data, err := InspectImports(t.Context(), dir, false, reportHeader(), nil)
			if !errors.Is(err, ErrImportScope) || data != nil {
				t.Fatalf("report = %q, %v", data, err)
			}
		})
	}
}

func TestInspectImportsErrors(t *testing.T) {
	if _, err := InspectImports(t.Context(), t.TempDir(), false, reportHeader(), nil); !errors.Is(err, ErrInspectionRoot) {
		t.Errorf("root error = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if data, err := InspectImports(ctx, vendoredStock(t), false, reportHeader(), nil); !errors.Is(err, context.Canceled) || data != nil {
		t.Errorf("canceled report = %q, %v", data, err)
	}
}
