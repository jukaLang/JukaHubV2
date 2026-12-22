package main

// jukalinux_math.go — the arithmetic Search understands.
//
// macOS Spotlight answers a sum typed into it: "2+3*4" gives 14 before the
// user has finished thinking about opening Calculator. The All apps window
// does the same (jukalinux_library.go): when its query is a sum, the result
// is the first row, and pressing it opens Calculator on the desktop.
//
// Only real arithmetic is accepted: numbers, + - * / (x and ×, ÷ too), ^ for
// a power, % after a number for a hundredth, parentheses and a leading sign.
// Anything else is not a sum, so a search for "camera" or "2048" stays a
// search. Division by zero and results that are not finite numbers are not a
// result at all.

import (
	"math"
	"strconv"
	"strings"
)

// jlxSearchMath evaluates query as a sum and returns the result as Calculator
// shows it ("14", "2.5"). ok is false when the query is not arithmetic.
func jlxSearchMath(query string) (string, bool) {
	q := strings.TrimSpace(query)
	if q == "" {
		return "", false
	}
	// A sum has a digit and an operator. Without both, it is a word or a
	// plain number: a search, not a calculation.
	hasDigit, hasOp := false, false
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case strings.ContainsRune("+-*/xX×÷^%()", r):
			hasOp = true
		case r == '.' || r == ' ' || r == '\t':
		default:
			return "", false
		}
	}
	if !hasDigit || !hasOp {
		return "", false
	}
	p := &jlxMathParser{src: []rune(q)}
	v, ok := p.expr()
	if !ok {
		return "", false
	}
	p.space()
	if p.pos != len(p.src) {
		return "", false
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "", false
	}
	return jlxCalcFormat(v), true
}

type jlxMathParser struct {
	src []rune
	pos int
}

func (p *jlxMathParser) space() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *jlxMathParser) peek() rune {
	p.space()
	if p.pos >= len(p.src) {
		return 0
	}
	return p.src[p.pos]
}

// expr adds and subtracts terms.
func (p *jlxMathParser) expr() (float64, bool) {
	left, ok := p.term()
	if !ok {
		return 0, false
	}
	for {
		op := p.peek()
		if op != '+' && op != '-' {
			return left, true
		}
		p.pos++
		right, ok := p.term()
		if !ok {
			return 0, false
		}
		if op == '+' {
			left += right
		} else {
			left -= right
		}
	}
}

// term multiplies and divides powers.
func (p *jlxMathParser) term() (float64, bool) {
	left, ok := p.power()
	if !ok {
		return 0, false
	}
	for {
		op := p.peek()
		if op != '*' && op != '/' && op != 'x' && op != 'X' && op != '×' && op != '÷' {
			return left, true
		}
		p.pos++
		right, ok := p.power()
		if !ok {
			return 0, false
		}
		if op == '/' || op == '÷' {
			if right == 0 {
				return 0, false
			}
			left /= right
		} else {
			left *= right
		}
	}
}

// power raises a value to a power; it is right-associative, so 2^3^2 is 512.
func (p *jlxMathParser) power() (float64, bool) {
	base, ok := p.unary()
	if !ok {
		return 0, false
	}
	if p.peek() != '^' {
		return base, true
	}
	p.pos++
	exp, ok := p.power()
	if !ok {
		return 0, false
	}
	v := math.Pow(base, exp)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// unary is a leading + or -.
func (p *jlxMathParser) unary() (float64, bool) {
	switch p.peek() {
	case '+':
		p.pos++
		return p.unary()
	case '-':
		p.pos++
		v, ok := p.unary()
		return -v, ok
	}
	return p.postfix()
}

// postfix takes a percent after a value: 50% is 0.5, 200 + 10% is 200.1.
func (p *jlxMathParser) postfix() (float64, bool) {
	v, ok := p.primary()
	if !ok {
		return 0, false
	}
	for p.peek() == '%' {
		p.pos++
		v /= 100
	}
	return v, true
}

// primary is a number in parentheses or on its own.
func (p *jlxMathParser) primary() (float64, bool) {
	p.space()
	if p.pos >= len(p.src) {
		return 0, false
	}
	if p.src[p.pos] == '(' {
		p.pos++
		v, ok := p.expr()
		if !ok {
			return 0, false
		}
		if p.peek() != ')' {
			return 0, false
		}
		p.pos++
		return v, true
	}
	start := p.pos
	digits := false
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
		digits = true
	}
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		p.pos++
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
			digits = true
		}
	}
	if !digits {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(p.src[start:p.pos]), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}
