package guardrail

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

type node struct {
	kind  byte
	start int
	end   int
	keys  []string
	vals  []*node
	items []*node
	str   string
}

const maxJSONDepth = 512

var errJSONSyntax = errors.New("guardrail: malformed JSON")

func parseJSON(raw []byte) (*node, error) {
	p := &jsonParser{b: raw}
	p.ws()
	n, err := p.value(0)
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i != len(p.b) {
		return nil, errJSONSyntax
	}
	return n, nil
}

type jsonParser struct {
	b []byte
	i int
}

func (p *jsonParser) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *jsonParser) value(depth int) (*node, error) {
	if depth > maxJSONDepth || p.i >= len(p.b) {
		return nil, errJSONSyntax
	}
	switch p.b[p.i] {
	case '{':
		return p.object(depth)
	case '[':
		return p.array(depth)
	case '"':
		return p.string()
	default:
		return p.scalar()
	}
}

func (p *jsonParser) object(depth int) (*node, error) {
	n := &node{kind: 'o', start: p.i}
	p.i++
	p.ws()
	if p.i < len(p.b) && p.b[p.i] == '}' {
		p.i++
		n.end = p.i
		return n, nil
	}
	for {
		p.ws()
		if p.i >= len(p.b) || p.b[p.i] != '"' {
			return nil, errJSONSyntax
		}
		k, err := p.string()
		if err != nil {
			return nil, err
		}
		p.ws()
		if p.i >= len(p.b) || p.b[p.i] != ':' {
			return nil, errJSONSyntax
		}
		p.i++
		p.ws()
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		n.keys = append(n.keys, k.str)
		n.vals = append(n.vals, v)
		p.ws()
		if p.i >= len(p.b) {
			return nil, errJSONSyntax
		}
		if p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.b[p.i] == '}' {
			p.i++
			n.end = p.i
			return n, nil
		}
		return nil, errJSONSyntax
	}
}

func (p *jsonParser) array(depth int) (*node, error) {
	n := &node{kind: 'a', start: p.i}
	p.i++
	p.ws()
	if p.i < len(p.b) && p.b[p.i] == ']' {
		p.i++
		n.end = p.i
		return n, nil
	}
	for {
		p.ws()
		v, err := p.value(depth + 1)
		if err != nil {
			return nil, err
		}
		n.items = append(n.items, v)
		p.ws()
		if p.i >= len(p.b) {
			return nil, errJSONSyntax
		}
		if p.b[p.i] == ',' {
			p.i++
			continue
		}
		if p.b[p.i] == ']' {
			p.i++
			n.end = p.i
			return n, nil
		}
		return nil, errJSONSyntax
	}
}

func (p *jsonParser) string() (*node, error) {
	start := p.i
	p.i++
	escaped := false
	for p.i < len(p.b) {
		c := p.b[p.i]
		switch {
		case c == '\\':
			escaped = true
			p.i += 2
			continue
		case c == '"':
			p.i++
			n := &node{kind: 's', start: start, end: p.i}
			body := p.b[start+1 : p.i-1]
			if !escaped {
				n.str = string(body)
				if !utf8.Valid(body) {
					n.str = strings.ToValidUTF8(n.str, "\uFFFD")
				}
				return n, nil
			}
			var s string
			if err := json.Unmarshal(p.b[start:p.i], &s); err != nil {
				return nil, errJSONSyntax
			}
			n.str = s
			return n, nil
		case c < 0x20:
			return nil, errJSONSyntax
		}
		p.i++
	}
	return nil, errJSONSyntax
}

func (p *jsonParser) scalar() (*node, error) {
	start := p.i
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ',', '}', ']', ' ', '\t', '\n', '\r':
			goto done
		}
		p.i++
	}
done:
	tok := p.b[start:p.i]
	if len(tok) == 0 {
		return nil, errJSONSyntax
	}
	switch string(tok) {
	case "true", "false", "null":
	default:
		if _, err := strconv.ParseFloat(string(tok), 64); err != nil && !errors.Is(err, strconv.ErrRange) {
			return nil, errJSONSyntax
		}
	}
	return &node{kind: 'x', start: start, end: p.i}, nil
}

func (n *node) get(key string) *node {
	if n == nil || n.kind != 'o' {
		return nil
	}
	for i := len(n.keys) - 1; i >= 0; i-- {
		if n.keys[i] == key {
			return n.vals[i]
		}
	}
	return nil
}

func (n *node) strOf(key string) string {
	if v := n.get(key); v != nil && v.kind == 's' {
		return v.str
	}
	return ""
}

func encodeJSONString(s string) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(buf.Bytes(), "\n")
}

type tokenEdit struct {
	start, end int
	value      string
}

func applyTokenEdits(raw []byte, edits []tokenEdit) []byte {
	if len(edits) == 0 {
		return raw
	}
	sorted := append([]tokenEdit(nil), edits...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j].start < sorted[j-1].start; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	out := make([]byte, 0, len(raw)+64)
	prev := 0
	for _, e := range sorted {
		if e.start < prev {
			continue
		}
		out = append(out, raw[prev:e.start]...)
		out = append(out, encodeJSONString(e.value)...)
		prev = e.end
	}
	return append(out, raw[prev:]...)
}
