package code

import (
	"errors"
	"go/token"
	"strings"
)

// Selector holds the possible declaration names in a semantic query.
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
