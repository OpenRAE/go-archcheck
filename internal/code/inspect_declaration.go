package code

import (
	"cmp"
	"context"
	"encoding/json"
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/packages"
)

// These names are declaration kinds and use names of the snapshot.
const (
	declarationFunc            = "func"
	declarationMethod          = "method"
	declarationInterfaceMethod = "interface-method"

	callUse        = "call"
	dynamicCallUse = "dynamic-call"
	valueUse       = "value"
	referenceUse   = "reference"
)

// SnapshotDeclaration is an exported function, type or method of a production package.
type SnapshotDeclaration struct {
	Package  string  `json:"package"`
	Kind     string  `json:"kind"`
	Receiver *string `json:"receiver"`
	Name     string  `json:"name"`
	// Signature has the parameter names. The three lists have only types. Nil means a type.
	Signature      *string  `json:"signature"`
	TypeParameters []string `json:"typeParameters"`
	Parameters     []string `json:"parameters"`
	Results        []string `json:"results"`
	// Site is nil when the source file imports C.
	Site *InspectionSite `json:"site"`
	Uses SnapshotUses    `json:"uses"`
}

// SnapshotUse is one typed use. The file identifies its package.
type SnapshotUse struct {
	InspectionSite

	Use string
}

// SnapshotUses is in site order. The JSON text groups the uses, because a
// large module has too many uses to repeat the file and the field names.
type SnapshotUses []SnapshotUse

// useGroup has the line and column pairs of one use name in one file.
type useGroup struct {
	File  string   `json:"file"`
	Use   string   `json:"use"`
	Sites [][2]int `json:"sites"`
}

// MarshalJSON gives the groups in order of file and use name.
func (uses SnapshotUses) MarshalJSON() ([]byte, error) {
	sorted := slices.Clone(uses)
	slices.SortStableFunc(sorted, func(a, b SnapshotUse) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Use, b.Use))
	})
	groups := []useGroup{}
	for _, u := range sorted {
		if n := len(groups); n == 0 || groups[n-1].File != u.File || groups[n-1].Use != u.Use {
			groups = append(groups, useGroup{File: u.File, Use: u.Use})
		}
		g := &groups[len(groups)-1]
		g.Sites = append(g.Sites, [2]int{u.Line, u.Column})
	}
	return json.Marshal(groups)
}

// UnmarshalJSON gives the site order. The byte comparison of the snapshot rejects each other text.
func (uses *SnapshotUses) UnmarshalJSON(data []byte) error {
	var groups []useGroup
	if err := json.Unmarshal(data, &groups); err != nil {
		return err
	}
	*uses = SnapshotUses{}
	for _, g := range groups {
		for _, site := range g.Sites {
			*uses = append(*uses, SnapshotUse{File: g.File, Line: site[0], Column: site[1], Use: g.Use})
		}
	}
	slices.SortStableFunc(*uses, compareSnapshotUses)
	return nil
}

// SnapshotInterfaceUse has the uses of interface methods with one name and one number of parameters and results.
type SnapshotInterfaceUse struct {
	Name       string       `json:"name"`
	Parameters int          `json:"parameters"`
	Results    int          `json:"results"`
	Uses       SnapshotUses `json:"uses"`
}

type declarationKey struct{ pkg, receiver, name string }

// methodShape is necessary, but not sufficient, for a method to implement an interface method.
type methodShape struct {
	name                string
	parameters, results int
}

func (d *SnapshotDeclaration) key() declarationKey {
	key := declarationKey{pkg: d.Package, name: d.Name}
	if d.Receiver != nil {
		key.receiver = *d.Receiver
	}
	return key
}

func (d *SnapshotDeclaration) shape() methodShape {
	return methodShape{d.Name, len(d.Parameters), len(d.Results)}
}

func (g *SnapshotInterfaceUse) shape() methodShape {
	return methodShape{g.Name, g.Parameters, g.Results}
}

func compareDeclarationKeys(a, b declarationKey) int {
	return cmp.Or(cmp.Compare(a.pkg, b.pkg), cmp.Compare(a.receiver, b.receiver), cmp.Compare(a.name, b.name))
}

func compareShapes(a, b methodShape) int {
	return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.parameters, b.parameters), cmp.Compare(a.results, b.results))
}

// declarationUses collects the uses of each declaration and of each method shape.
type declarationUses struct {
	build        inspectionBuild
	declarations map[declarationKey]*[]InspectionReference
	objects      map[types.Object]*[]InspectionReference
	shapes       map[methodShape]*[]InspectionReference
}

// addDeclarations records the supported declarations of the production packages with their uses in the module.
func (s *revisionSnapshot) addDeclarations(ctx context.Context, b inspectionBuild) error {
	u := declarationUses{
		build: b, declarations: map[declarationKey]*[]InspectionReference{},
		objects: map[types.Object]*[]InspectionReference{}, shapes: map[methodShape]*[]InspectionReference{},
	}
	declarations, err := u.capture(ctx)
	if err != nil {
		return err
	}
	if err := u.scan(ctx); err != nil {
		return err
	}
	for i := range declarations {
		declarations[i].Uses = snapshotUses(*u.declarations[declarations[i].key()])
	}
	slices.SortFunc(declarations, func(a, b SnapshotDeclaration) int { return compareDeclarationKeys(a.key(), b.key()) })
	groups := []SnapshotInterfaceUse{}
	for shape, uses := range u.shapes {
		if len(*uses) > 0 {
			groups = append(groups, SnapshotInterfaceUse{Name: shape.name, Parameters: shape.parameters, Results: shape.results, Uses: snapshotUses(*uses)})
		}
	}
	slices.SortFunc(groups, func(a, b SnapshotInterfaceUse) int { return compareShapes(a.shape(), b.shape()) })
	s.Declarations, s.InterfaceUses = declarations, groups
	return nil
}

func snapshotUses(references []InspectionReference) SnapshotUses {
	uses := make(SnapshotUses, 0, len(references))
	for _, r := range references {
		uses = append(uses, SnapshotUse{InspectionSite: r.Site, Use: r.Use})
	}
	slices.SortFunc(uses, compareSnapshotUses)
	return uses
}

func compareSnapshotUses(a, b SnapshotUse) int {
	return compareSemanticSite(&a.InspectionSite, &b.InspectionSite)
}

// capture reads the scopes of the production packages.
func (u *declarationUses) capture(ctx context.Context) ([]SnapshotDeclaration, error) {
	declarations := []SnapshotDeclaration{}
	for _, entry := range u.build.entries {
		if err := cmp.Or(ctx.Err(), semanticPackage(entry.pkg)); err != nil {
			return nil, err
		}
		if entry.report.Variant != productionVariant {
			continue
		}
		found, err := u.capturePackage(entry.pkg)
		if err != nil {
			return nil, err
		}
		declarations = append(declarations, found...)
	}
	for _, entry := range u.build.entries {
		if entry.report.Variant != externalVariant {
			u.addObjects(entry.pkg)
		}
	}
	return declarations, nil
}

func (u *declarationUses) capturePackage(p *packages.Package) ([]SnapshotDeclaration, error) {
	var declarations []SnapshotDeclaration
	for _, c := range supportedDeclarations(p.Types) {
		obj, kind := semanticObject(p.Types, c)
		d := newSnapshotDeclaration(p.PkgPath, kind, c.receiver, obj)
		var err error
		if d.Site, err = u.build.declarationSite(p, obj); err != nil {
			return nil, err
		}
		declarations = append(declarations, d)
		u.declarations[d.key()] = &[]InspectionReference{}
		if kind == declarationMethod {
			u.shapes[d.shape()] = &[]InspectionReference{}
		}
	}
	return declarations, nil
}

// addObjects leads the type objects of a package variant to the production declarations.
func (u *declarationUses) addObjects(p *packages.Package) {
	for _, c := range supportedDeclarations(p.Types) {
		if uses, ok := u.declarations[declarationKey{p.PkgPath, c.receiver, c.name}]; ok {
			obj, _ := semanticObject(p.Types, c)
			u.objects[semanticOrigin(obj)] = uses
		}
	}
}

// supportedDeclarations gives the exported functions, types and declared methods of a package scope.
func supportedDeclarations(pkg *types.Package) []selectorCandidate {
	var found []selectorCandidate
	for _, name := range pkg.Scope().Names() {
		c := selectorCandidate{path: pkg.Path(), name: name}
		obj, kind := semanticObject(pkg, c)
		if !token.IsExported(name) || kind != declarationFunc && kind != declarationType {
			continue
		}
		found = append(found, c)
		for _, method := range methodNames(obj) {
			c := selectorCandidate{path: pkg.Path(), receiver: name, name: method}
			if declared, _ := semanticObject(pkg, c); declared != nil && token.IsExported(method) {
				found = append(found, c)
			}
		}
	}
	return found
}

func methodNames(obj types.Object) []string {
	named, ok := obj.Type().(*types.Named)
	if !ok {
		return nil
	}
	var names []string
	if iface, ok := named.Underlying().(*types.Interface); ok {
		for m := range iface.ExplicitMethods() {
			names = append(names, m.Name())
		}
		return names
	}
	for m := range named.Methods() {
		names = append(names, m.Name())
	}
	return names
}

func newSnapshotDeclaration(pkg, kind, receiver string, obj types.Object) SnapshotDeclaration {
	d := SnapshotDeclaration{Package: pkg, Kind: kind, Name: obj.Name(), TypeParameters: []string{}, Parameters: []string{}, Results: []string{}}
	if receiver != "" {
		d.Receiver = &receiver
	}
	fn, ok := obj.(*types.Func)
	if !ok {
		return d
	}
	sig := fn.Signature()
	d.Signature = new(types.TypeString(sig, (*types.Package).Path))
	for p := range sig.TypeParams().TypeParams() {
		d.TypeParameters = append(d.TypeParameters, p.Obj().Name()+" "+types.TypeString(p.Constraint(), (*types.Package).Path))
	}
	d.Parameters = append(d.Parameters, typeTexts(sig.Params())...)
	d.Results = append(d.Results, typeTexts(sig.Results())...)
	if sig.Variadic() {
		last := sig.Params().At(sig.Params().Len() - 1).Type()
		if slice, ok := last.(*types.Slice); ok {
			d.Parameters[len(d.Parameters)-1] = "..." + types.TypeString(slice.Elem(), (*types.Package).Path)
		}
	}
	return d
}

func typeTexts(vars *types.Tuple) []string {
	var texts []string
	for v := range vars.Variables() {
		texts = append(texts, types.TypeString(v.Type(), (*types.Package).Path))
	}
	return texts
}

// scan reads each source file one time. The production variants come first,
// and only a test variant can then have a file that remains.
func (u *declarationUses) scan(ctx context.Context) error {
	entries := slices.Clone(u.build.entries)
	slices.SortStableFunc(entries, func(a, b inspectedPackage) int {
		return cmp.Compare(variantOrder(a.report), variantOrder(b.report))
	})
	seen := map[string]bool{}
	for _, entry := range entries {
		scanner := newReferenceScanner(u.build, entry, u.lists)
		for _, name := range entry.pkg.GoFiles {
			if seen[name] {
				continue
			}
			seen[name] = true
			if _, err := scanner.scanFile(ctx, name); err != nil {
				return err
			}
		}
	}
	return nil
}

func variantOrder(p InspectionPackage) int {
	if p.Variant == productionVariant {
		return 0
	}
	return 1
}

// lists gives the declaration of an object and, for a method of any interface, its shape.
func (u *declarationUses) lists(obj types.Object) []*[]InspectionReference {
	var lists []*[]InspectionReference
	if uses, ok := u.objects[obj]; ok {
		lists = append(lists, uses)
	}
	fn, ok := obj.(*types.Func)
	if !ok {
		return lists
	}
	if receiver := methodReceiver(fn); receiver != nil && types.IsInterface(receiver) {
		sig := fn.Signature()
		if uses, ok := u.shapes[methodShape{fn.Name(), sig.Params().Len(), sig.Results().Len()}]; ok {
			lists = append(lists, uses)
		}
	}
	return lists
}

// snapshotFiles gives the package variant of each source file. The production variant comes first.
func (s *revisionSnapshot) snapshotFiles() map[string]InspectionPackage {
	files := map[string]InspectionPackage{}
	for _, p := range s.Packages {
		for _, f := range p.Files {
			if _, found := files[*f.Path]; !found || p.Variant == productionVariant {
				files[*f.Path] = p
			}
		}
	}
	return files
}

func importsC(f InspectionFile) bool {
	return slices.ContainsFunc(f.Imports, func(i InspectionImport) bool { return i.Kind == cgoImportKind })
}

// validDeclarations checks the values that the byte comparison cannot check. The files must be valid.
func (s *revisionSnapshot) validDeclarations() bool {
	files := s.snapshotFiles()
	production, untyped := map[string]bool{}, map[string]bool{}
	for _, p := range s.Packages {
		if p.Variant == productionVariant {
			production[p.Path] = true
			untyped[p.Path] = slices.ContainsFunc(p.Files, importsC)
		}
	}
	kinds, shapes := map[declarationKey]string{}, map[methodShape]bool{}
	previous := declarationKey{}
	for i := range s.Declarations {
		d := &s.Declarations[i]
		if compareDeclarationKeys(previous, d.key()) >= 0 || !production[d.Package] || !d.valid(kinds) || !validUses(d.Uses, d.Kind, files) {
			return false
		}
		if d.Site == nil && !untyped[d.Package] || d.Site != nil && !validDeclarationSite(*d.Site, d.Package, files) {
			return false
		}
		previous = d.key()
		kinds[previous] = d.Kind
		if d.Kind == declarationMethod {
			shapes[d.shape()] = true
		}
	}
	return s.validInterfaceUses(shapes, files)
}

func (s *revisionSnapshot) validInterfaceUses(shapes map[methodShape]bool, files map[string]InspectionPackage) bool {
	previous := methodShape{}
	for _, g := range s.InterfaceUses {
		if compareShapes(previous, g.shape()) >= 0 || !shapes[g.shape()] || len(g.Uses) == 0 || !validUses(g.Uses, declarationInterfaceMethod, files) {
			return false
		}
		previous = g.shape()
	}
	return true
}

// valid checks the identity and the signature. The types of a package come before their methods.
func (d *SnapshotDeclaration) valid(kinds map[declarationKey]string) bool {
	if !token.IsIdentifier(d.Name) || !token.IsExported(d.Name) {
		return false
	}
	switch d.Kind {
	case declarationType:
		return d.Receiver == nil && d.Signature == nil && len(d.TypeParameters)+len(d.Parameters)+len(d.Results) == 0
	case declarationFunc:
		return d.Receiver == nil && d.Signature != nil
	case declarationMethod, declarationInterfaceMethod:
		return d.Receiver != nil && d.Signature != nil && kinds[declarationKey{pkg: d.Package, name: *d.Receiver}] == declarationType
	}
	return false
}

func validDeclarationSite(site InspectionSite, pkg string, files map[string]InspectionPackage) bool {
	p := files[site.File]
	return p.Path == pkg && p.Variant == productionVariant && site.Line > 0 && site.Column > 0
}

// validUses requires known files, ordered sites and the use names of the declaration kind.
func validUses(uses []SnapshotUse, kind string, files map[string]InspectionPackage) bool {
	names := map[string][]string{
		declarationType: {referenceUse}, declarationFunc: {callUse, valueUse},
		declarationMethod: {callUse, valueUse}, declarationInterfaceMethod: {dynamicCallUse, valueUse},
	}[kind]
	previous := SnapshotUse{}
	for _, u := range uses {
		if _, found := files[u.File]; !found || u.Line < 1 || u.Column < 1 || !slices.Contains(names, u.Use) || compareSnapshotUses(previous, u) >= 0 {
			return false
		}
		previous = u
	}
	return true
}

// completeDeclarations changes each null list to an empty list.
func (s *revisionSnapshot) completeDeclarations() {
	s.Declarations = append([]SnapshotDeclaration{}, s.Declarations...)
	for i := range s.Declarations {
		d := &s.Declarations[i]
		for _, list := range []*[]string{&d.TypeParameters, &d.Parameters, &d.Results} {
			*list = append([]string{}, *list...)
		}
	}
	s.InterfaceUses = append([]SnapshotInterfaceUse{}, s.InterfaceUses...)
}
