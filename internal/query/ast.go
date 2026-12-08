package query

import "strings"

// Node is one part of a parsed query: an Or, an And or an Eq.
type Node interface{ node() }

// Or matches when any of its children matches.
type Or struct{ Children []Node }

// And matches when all of its children match.
type And struct{ Children []Node }

// Eq matches a record whose field has exactly this value (compared with
// the field's canonical text, so age=34 matches 34, 34.0 and "34").
type Eq struct{ Field, Value string }

func (Or) node()  {}
func (And) node() {}
func (Eq) node()  {}

// Print writes a query back as text that parses to the same tree. It adds
// parentheses only where they're needed: around an Or inside an And.
func Print(n Node) string {
	switch n := n.(type) {
	case Eq:
		return n.Field + "=" + n.Value
	case Or:
		parts := make([]string, len(n.Children))
		for i, c := range n.Children {
			parts[i] = Print(c)
		}
		return strings.Join(parts, "|")
	case And:
		parts := make([]string, len(n.Children))
		for i, c := range n.Children {
			parts[i] = Print(c)
			if _, isOr := c.(Or); isOr {
				parts[i] = "(" + parts[i] + ")"
			}
		}
		return strings.Join(parts, "&")
	}
	return ""
}

// flatten pulls children of the same kind up into their parent:
// (a=1|b=2)|c=3 becomes one Or with three children. The meaning stays the
// same, and every way of writing the same query gives the same tree.
func flatten(n Node) Node {
	switch n := n.(type) {
	case Or:
		var out []Node
		for _, c := range n.Children {
			c = flatten(c)
			if inner, ok := c.(Or); ok {
				out = append(out, inner.Children...)
			} else {
				out = append(out, c)
			}
		}
		return Or{out}
	case And:
		var out []Node
		for _, c := range n.Children {
			c = flatten(c)
			if inner, ok := c.(And); ok {
				out = append(out, inner.Children...)
			} else {
				out = append(out, c)
			}
		}
		return And{out}
	}
	return n
}
