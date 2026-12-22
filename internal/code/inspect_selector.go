package code

import "strings"

// InspectionSelector selects one exact package identity in the active build.
// Production has an empty ForTest; test variants name the package under test.
type InspectionSelector struct {
	Path    string
	Variant string
	ForTest string
}

// InspectionSelectorPath reports whether value is an exact selector path.
// It accepts neither Go patterns nor filesystem paths or command flags.
func InspectionSelectorPath(value string) bool {
	if !inspectionPath(value) || strings.HasPrefix(value, "-") || strings.Contains(value, "...") {
		return false
	}
	for element := range strings.SplitSeq(value, "/") {
		if element == "" || strings.HasSuffix(element, ".") {
			return false
		}
		for _, c := range element {
			if !selectorCharacter(c) {
				return false
			}
		}
	}
	return true
}

func selectorCharacter(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._~-", c)
}
