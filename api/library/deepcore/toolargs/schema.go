// Package toolargs validates untrusted tool schemas and model arguments offline.
package toolargs

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp/syntax"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

var ErrInvalid = errors.New("invalid tool schema or arguments")

const maxRegexCost = 4096

// Check validates a discovery result before publishing a new catalog.
func Check(schema json.RawMessage) error {
	_, err := compile(schema)
	return err
}

// Validate deliberately withholds the detailed validator error, which may echo secrets.
func Validate(schema, arguments json.RawMessage) error {
	v, err := object(arguments, false)
	if err != nil {
		return ErrInvalid
	}
	s, err := compile(schema)
	if err != nil || s.Validate(v) != nil {
		return ErrInvalid
	}
	return nil
}

func compile(data []byte) (*jsonschema.Schema, error) {
	v, err := object(data, true)
	if err != nil || v["type"] != "object" {
		return nil, ErrInvalid
	}
	const uri = "https://schema.invalid/input.json"
	c := jsonschema.NewCompiler()
	c.Draft = jsonschema.Draft2020
	c.LoadURL = func(string) (io.ReadCloser, error) { return nil, ErrInvalid }
	if err := c.AddResource(uri, bytes.NewReader(data)); err != nil {
		return nil, ErrInvalid
	}
	s, err := c.Compile(uri)
	if err != nil {
		return nil, ErrInvalid
	}
	return s, nil
}

func object(data []byte, schema bool) (map[string]any, error) {
	if len(data) > 32<<10 || !utf8.Valid(data) {
		return nil, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	b := budget{schema: schema, nodes: 1024, regex: maxRegexCost}
	if schema {
		b.nodes = 512
	}
	v, err := b.value(d, 0)
	m, ok := v.(map[string]any)
	if _, end := d.Token(); err != nil || !ok || end != io.EOF {
		return nil, ErrInvalid
	}
	return m, nil
}

// Reject duplicate keys before any policy decision. Do not let schemas trigger
// recursive expansion, filesystem reads or outbound requests via references.
type budget struct {
	schema       bool
	nodes, regex int
}

func (b *budget) value(d *json.Decoder, depth int) (any, error) {
	b.nodes--
	if depth > 32 || b.nodes < 0 {
		return nil, ErrInvalid
	}
	t, err := d.Token()
	if err != nil {
		return nil, ErrInvalid
	}
	switch t {
	case json.Delim('{'):
		m := map[string]any{}
		for d.More() {
			key, err := d.Token()
			k, ok := key.(string)
			if !ok || err != nil || len(k) > 256 || len(m) >= 128 {
				return nil, ErrInvalid
			}
			if _, found := m[k]; found {
				return nil, ErrInvalid
			}
			x, err := b.value(d, depth+1)
			if err != nil || b.schema && !b.keyword(k, x) {
				return nil, ErrInvalid
			}
			m[k] = x
		}
		if end, err := d.Token(); err != nil || end != json.Delim('}') {
			return nil, ErrInvalid
		}
		return m, nil
	case json.Delim('['):
		a := []any{}
		for d.More() {
			if len(a) >= 512 {
				return nil, ErrInvalid
			}
			x, err := b.value(d, depth+1)
			if err != nil {
				return nil, err
			}
			a = append(a, x)
		}
		if end, err := d.Token(); err != nil || end != json.Delim(']') {
			return nil, ErrInvalid
		}
		return a, nil
	}
	if n, ok := t.(json.Number); ok {
		if len(n) > 128 {
			return nil, ErrInvalid
		}
		if i := strings.IndexAny(string(n), "Ee"); i >= 0 {
			e, err := strconv.Atoi(string(n)[i+1:])
			if err != nil || e < -308 || e > 308 {
				return nil, ErrInvalid
			}
		}
	}
	return t, nil
}

// The compiler is offline. Reject custom vocabularies and extensions that
// could compile arbitrary arguments as regular expressions.
func (b *budget) keyword(k string, v any) bool {
	switch k {
	case "$ref", "$dynamicRef", "$recursiveRef", "$vocabulary", "regexProperties":
		return false
	case "$schema":
		s, _ := v.(string)
		scheme, uri, ok := strings.Cut(s, "://")
		if !ok || scheme != "http" && scheme != "https" {
			return false
		}
		switch strings.TrimSuffix(uri, "#") {
		case "json-schema.org/draft/2020-12/schema", "json-schema.org/draft/2019-09/schema", "json-schema.org/draft-07/schema":
			return true
		}
		return false
	case "format":
		return v != "regex"
	case "allOf", "anyOf", "oneOf":
		alternatives, _ := v.([]any)
		return len(alternatives) <= 16
	case "minProperties", "maxProperties", "minItems", "maxItems", "minLength", "maxLength", "minContains", "maxContains":
		if n, ok := v.(json.Number); ok {
			count, err := n.Float64()
			return err == nil && count <= 1<<31-1
		}
	case "pattern":
		if p, ok := v.(string); ok {
			return b.pattern(p)
		}
	case "patternProperties":
		patterns, _ := v.(map[string]any)
		for p := range patterns {
			if !b.pattern(p) {
				return false
			}
		}
	}
	return true
}

func (b *budget) pattern(p string) bool {
	if len(p) > 256 {
		return false
	}
	re, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return false
	}
	b.regex -= regexCost(re)
	return b.regex >= 0
}

// Count expanded repetitions before regexp.Compile allocates their programs.
func regexCost(re *syntax.Regexp) int {
	cost := 1 + len(re.Rune)
	for _, child := range re.Sub {
		cost += regexCost(child)
		if cost > maxRegexCost {
			return maxRegexCost + 1
		}
	}
	if re.Op == syntax.OpRepeat {
		cost *= max(re.Min+1, re.Max)
	}
	return cost
}
