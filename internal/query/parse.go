package query

import (
	"fmt"

	"github.com/edva-code/TrafiK/internal/util"
)

// The grammar, one function below for each line:
//
//	query      = orExpr
//	orExpr     = andExpr ( "|" andExpr )*
//	andExpr    = term ( "&" term )*
//	term       = "(" orExpr ")" | comparison
//	comparison = field "=" value
//	field      = 1 to 255 of A-Z a-z 0-9 _
//	value      = any characters except & | ( ) = \ (may be empty)
//
// So & binds tighter than |: a=1&b=2|c=3 means (a=1&b=2)|c=3. Spaces are
// never skipped: "name = John" is an error, "name=John Smith" is fine.

// maxField is the longest field name allowed.
const maxField = 255

// parser walks the query text one byte at a time. pos is where it is now,
// counted in bytes from 0, and is what error messages report.
type parser struct {
	s   string
	pos int
}

// Parse reads a query. Any mistake gives 400 QUERY_SYNTAX with the
// position of the byte where it went wrong.
func Parse(s string) (Node, error) {
	p := &parser{s: s}
	n, err := p.orExpr()
	if err != nil {
		return nil, err
	}
	if p.pos < len(s) {
		return nil, p.fail(fmt.Sprintf("unexpected %q", s[p.pos]))
	}
	return flatten(n), nil
}

func (p *parser) fail(msg string) error {
	return util.ErrQuerySyntax(p.pos, msg)
}

// next is the byte at pos, or 0 at the end of the text.
func (p *parser) next() byte {
	if p.pos < len(p.s) {
		return p.s[p.pos]
	}
	return 0
}

func (p *parser) orExpr() (Node, error) {
	first, err := p.andExpr()
	if err != nil {
		return nil, err
	}
	children := []Node{first}
	for p.next() == '|' {
		p.pos++
		n, err := p.andExpr()
		if err != nil {
			return nil, err
		}
		children = append(children, n)
	}
	if len(children) == 1 {
		return first, nil
	}
	return Or{children}, nil
}

func (p *parser) andExpr() (Node, error) {
	first, err := p.term()
	if err != nil {
		return nil, err
	}
	children := []Node{first}
	for p.next() == '&' {
		p.pos++
		n, err := p.term()
		if err != nil {
			return nil, err
		}
		children = append(children, n)
	}
	if len(children) == 1 {
		return first, nil
	}
	return And{children}, nil
}

func (p *parser) term() (Node, error) {
	if p.next() != '(' {
		return p.comparison()
	}
	p.pos++
	n, err := p.orExpr()
	if err != nil {
		return nil, err
	}
	if p.next() != ')' {
		return nil, p.fail("expected ')'")
	}
	p.pos++
	return n, nil
}

func (p *parser) comparison() (Node, error) {
	start := p.pos
	for isFieldByte(p.next()) {
		p.pos++
	}
	field := p.s[start:p.pos]
	if field == "" {
		return nil, p.fail("expected a field name")
	}
	if len(field) > maxField {
		p.pos = start
		return nil, p.fail(fmt.Sprintf("field name is longer than %d bytes", maxField))
	}
	if p.next() != '=' {
		return nil, p.fail("expected '=' after the field name")
	}
	p.pos++

	start = p.pos
	for p.pos < len(p.s) && !isSpecial(p.s[p.pos]) {
		p.pos++
	}
	return Eq{Field: field, Value: p.s[start:p.pos]}, nil
}

func isFieldByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// isSpecial says whether c ends a value.
func isSpecial(c byte) bool {
	switch c {
	case '&', '|', '(', ')', '=', '\\':
		return true
	}
	return false
}
