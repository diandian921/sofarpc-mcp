package javaparser

import (
	"strconv"
	"strings"
)

// parseAnnotationArgs parses `( [elementValue | name = elementValue {, name = elementValue}] )`.
// The cursor must be at `(`. Any construct outside element-value syntax returns an
// error; the caller rolls back and skips the parentheses instead.
func parseAnnotationArgs(c *cursor) ([]AnnotationElement, error) {
	if _, err := c.expect(TokenLParen, "("); err != nil {
		return nil, err
	}
	if c.match(TokenRParen) {
		return nil, nil
	}
	if isIdentLike(c.peek()) && c.peekN(1).Kind == TokenAssign {
		var out []AnnotationElement
		for {
			nameTok, err := expectIdentLike(c, "annotation element name")
			if err != nil {
				return nil, err
			}
			if _, err := c.expect(TokenAssign, "="); err != nil {
				return nil, err
			}
			value, err := parseElementValue(c)
			if err != nil {
				return nil, err
			}
			out = append(out, AnnotationElement{Name: nameTok.Value, Value: value})
			if c.match(TokenComma) {
				continue
			}
			if _, err := c.expect(TokenRParen, ")"); err != nil {
				return nil, err
			}
			return out, nil
		}
	}
	value, err := parseElementValue(c)
	if err != nil {
		return nil, err
	}
	if _, err := c.expect(TokenRParen, ")"); err != nil {
		return nil, err
	}
	return []AnnotationElement{{Name: "value", Value: value}}, nil
}

func parseElementValue(c *cursor) (AnnotationValue, error) {
	switch c.peek().Kind {
	case TokenAt:
		nested, err := parseAnnotation(c)
		if err != nil {
			return AnnotationValue{}, err
		}
		return AnnotationValue{Kind: AnnotationValueAnnotation, Annotation: &nested}, nil
	case TokenLBrace:
		return parseElementArray(c)
	}
	return parseElementExpr(c)
}

func parseElementArray(c *cursor) (AnnotationValue, error) {
	if _, err := c.expect(TokenLBrace, "{"); err != nil {
		return AnnotationValue{}, err
	}
	out := AnnotationValue{Kind: AnnotationValueArray}
	for {
		if c.match(TokenRBrace) {
			return out, nil
		}
		item, err := parseElementValue(c)
		if err != nil {
			return AnnotationValue{}, err
		}
		out.Items = append(out.Items, item)
		if c.match(TokenComma) {
			continue
		}
		if _, err := c.expect(TokenRBrace, "}"); err != nil {
			return AnnotationValue{}, err
		}
		return out, nil
	}
}

// parseElementExpr consumes tokens up to the next top-level `,` `)` or `}` and
// classifies them. Parentheses and brackets inside the expression are balanced.
func parseElementExpr(c *cursor) (AnnotationValue, error) {
	startPos := c.pos()
	var toks []Token
	depth := 0
	for {
		tok := c.peek()
		switch tok.Kind {
		case TokenEOF:
			return AnnotationValue{}, parseError(startPos, "unterminated annotation element value")
		case TokenLParen, TokenLBracket:
			depth++
		case TokenRParen, TokenRBracket:
			if depth == 0 {
				return classifyElementExpr(toks, startPos)
			}
			depth--
		case TokenComma, TokenRBrace:
			if depth == 0 {
				return classifyElementExpr(toks, startPos)
			}
		case TokenLBrace, TokenAt, TokenSemicolon:
			return AnnotationValue{}, parseError(tokenPos(tok), "unsupported annotation element value")
		}
		toks = append(toks, c.consume())
	}
}

func classifyElementExpr(toks []Token, startPos Position) (AnnotationValue, error) {
	if len(toks) == 0 {
		return AnnotationValue{}, parseError(startPos, "empty annotation element value")
	}
	if len(toks) == 1 && toks[0].Kind == TokenStringLiteral {
		if s, ok := unquoteJavaString(toks[0].Value); ok {
			return AnnotationValue{Kind: AnnotationValueString, Text: s}, nil
		}
	}
	if name, ok := classLiteralName(toks); ok {
		return AnnotationValue{Kind: AnnotationValueClass, Text: name}, nil
	}
	parts := make([]string, len(toks))
	for i, tok := range toks {
		parts[i] = tok.Value
	}
	return AnnotationValue{Kind: AnnotationValueExpr, Text: strings.Join(parts, " ")}, nil
}

// classLiteralName recognizes `a.b.C.class`, `int.class` and `C[].class`.
func classLiteralName(toks []Token) (string, bool) {
	n := len(toks)
	if n < 3 || toks[n-1].Kind != TokenKeyword || toks[n-1].Value != "class" || toks[n-2].Kind != TokenDot {
		return "", false
	}
	head := toks[:n-2]
	suffix := ""
	for len(head) >= 2 && head[len(head)-2].Kind == TokenLBracket && head[len(head)-1].Kind == TokenRBracket {
		suffix += "[]"
		head = head[:len(head)-2]
	}
	if len(head) == 1 && head[0].Kind == TokenKeyword && isPrimitiveTypeKeyword(head[0].Value) {
		return head[0].Value + suffix, true
	}
	name, ok := dottedName(head)
	if !ok {
		return "", false
	}
	return name + suffix, true
}

func dottedName(toks []Token) (string, bool) {
	if len(toks) == 0 || len(toks)%2 == 0 {
		return "", false
	}
	var b strings.Builder
	for i, tok := range toks {
		if i%2 == 1 {
			if tok.Kind != TokenDot {
				return "", false
			}
			b.WriteByte('.')
			continue
		}
		if !isIdentLike(tok) {
			return "", false
		}
		b.WriteString(tok.Value)
	}
	return b.String(), true
}

// unquoteJavaString decodes a Java string literal. Java escapes used in
// annotation values are a subset of Go's, except octal escapes, which are rare
// in annotation values and make the value unreadable here.
func unquoteJavaString(raw string) (string, bool) {
	if strings.HasPrefix(raw, `"""`) {
		return "", false
	}
	s, err := strconv.Unquote(raw)
	if err != nil {
		return "", false
	}
	return s, true
}
