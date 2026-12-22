package code

import (
	"errors"
	"go/token"
	"strings"
)

// Selector holds possible declaration identities for a declaration or type query.
type Selector struct{ candidates [2]selectorCandidate }

type selectorCandidate struct{ path, receiver, name string }

var errSelector = errors.New("invalid selector")

// ParseSelector parses a package member and, when methods is true, a method candidate.
func ParseSelector(input string, methods bool) (Selector, error) {
	var s Selector
	if strings.ContainsAny(input, "*[]") {
		return s, errSelector
	}
	slash, dot := strings.LastIndexByte(input, '/'), strings.LastIndexByte(input, '.')
	if dot <= slash {
		return s, errSelector
	}
	path, name := input[:dot], input[dot+1:]
	if !selectorName(name) {
		return s, errSelector
	}
	if inspectionPath(path) && name != "init" {
		s.candidates[0] = selectorCandidate{path: path, name: name}
	}
	if methods {
		dot = strings.LastIndexByte(path, '.')
		if dot > slash && inspectionPath(path[:dot]) && selectorName(path[dot+1:]) {
			s.candidates[1] = selectorCandidate{path: path[:dot], receiver: path[dot+1:], name: name}
		}
	}
	if s == (Selector{}) {
		return s, errSelector
	}
	return s, nil
}

func selectorName(name string) bool { return name != "_" && token.IsIdentifier(name) }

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

func declarationIdentity(selector InspectionSelector) InspectionIdentity {
	identity := InspectionIdentity{Path: selector.Path, Variant: selector.Variant}
	if selector.ForTest != "" {
		identity.ForTest = new(selector.ForTest)
	}
	return identity
}
