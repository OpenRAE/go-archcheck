package code

import "errors"

// Semantic selection errors are safe public diagnostic categories.
var (
	ErrInspectionNoMatch   = errors.New("no matching declaration in the active build")
	ErrInspectionAmbiguous = errors.New("ambiguous declaration")
	ErrInspectionInterface = errors.New("interface selector names no interface")
)

// InspectionIdentity distinguishes package variants in one build.
type InspectionIdentity struct {
	Path    string  `json:"path"`
	Variant string  `json:"variant"`
	ForTest *string `json:"forTest"`
}

// InspectionSite is a physical identifier position in the selected module.
type InspectionSite struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// InspectionDeclaration identifies a declaration without rendering its type or body.
type InspectionDeclaration struct {
	Package  InspectionIdentity `json:"package"`
	Kind     string             `json:"kind"`
	Receiver *string            `json:"receiver"`
	Name     string             `json:"name"`
	Site     *InspectionSite    `json:"site"`
}

// InspectionFrom is the enclosing declaration, or the package initializer context.
type InspectionFrom struct {
	Kind     string  `json:"kind"`
	Receiver *string `json:"receiver"`
	Name     *string `json:"name"`
	Line     *int    `json:"line"`
	Column   *int    `json:"column"`
}

// InspectionReference records a typed use, not a predicted runtime target.
type InspectionReference struct {
	Package InspectionIdentity `json:"package"`
	Site    InspectionSite     `json:"site"`
	Use     string             `json:"use"`
	From    InspectionFrom     `json:"from"`
}

// InspectionSymbolResult retains the object and references of one package variant.
type InspectionSymbolResult struct {
	Declaration InspectionDeclaration `json:"declaration"`
	References  []InspectionReference `json:"references"`
}

// SymbolInspection is the version 1 symbol query report.
type SymbolInspection struct {
	Version string                   `json:"version"`
	Query   string                   `json:"query"`
	Scope   InspectionScope          `json:"scope"`
	Gaps    []string                 `json:"gaps"`
	Results []InspectionSymbolResult `json:"results"`
}

// ImplementsInspection compares value and pointer satisfaction independently.
type ImplementsInspection struct {
	Version   string                `json:"version"`
	Query     string                `json:"query"`
	Scope     InspectionScope       `json:"scope"`
	Gaps      []string              `json:"gaps"`
	Type      InspectionDeclaration `json:"type"`
	Interface InspectionDeclaration `json:"interface"`
	Value     *bool                 `json:"value"`
	Pointer   *bool                 `json:"pointer"`
}
