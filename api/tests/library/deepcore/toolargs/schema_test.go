package toolargs_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/allotroper/floqex/api/library/deepcore/toolargs"
)

func TestToolArguments(t *testing.T) {
	const sensitive = "private-argument"
	schema := json.RawMessage(`{"type":"object","properties":{"items":{"type":"array","items":{"type":"object","properties":{"qty":{"type":"integer","minimum":0},"label":{"type":"string","pattern":"^[a-z]{1,16}$"}},"required":["qty"],"additionalProperties":false},"minItems":1}},"required":["items"],"additionalProperties":false}`)
	if toolargs.Check(schema) != nil || toolargs.Validate(schema, json.RawMessage(`{"items":[{"qty":0,"label":"ok"},{"qty":9007199254740993}]}`)) != nil {
		t.Fatal("valid arguments rejected")
	}
	for _, dialect := range []string{"https://json-schema.org/draft/2020-12/schema", "https://json-schema.org/draft/2019-09/schema", "http://json-schema.org/draft-07/schema#"} {
		if err := toolargs.Check(json.RawMessage(fmt.Sprintf(`{"type":"object","$schema":%q}`, dialect))); err != nil {
			t.Fatal("valid dialect rejected", err)
		}
	}
	for _, input := range []string{`{}`, `{"items":[]}`, `{"items":[{"qty":1,"extra":"private-argument"}]}`, `{"items":[{"qty":1.25}]}`, `{"items":[{"qty":-1}]}`, `{"items":[{"qty":1,"label":"private-argument"}]}`} {
		if err := toolargs.Validate(schema, json.RawMessage(input)); err != toolargs.ErrInvalid {
			t.Fatal("schema violation passed or error leaked argument content")
		}
	}
	fields := make(map[string]int)
	for i := 0; i < 129; i++ {
		fields[fmt.Sprint(i)] = i
	}
	wide, _ := json.Marshal(fields)
	nested := strings.Repeat("[", 32) + "0" + strings.Repeat("]", 32)
	many := strings.Repeat("0,", 511) + "0"
	plain := json.RawMessage(`{"type":"object"}`)
	for name, input := range map[string]string{
		"not-object": `[]`, "null": `null`, "trailing": `{} {}`, "invalid": `{"x":`, "invalid-utf8": "{\"x\":\"\xff\"}",
		"nested-duplicate": `{"items":[{"qty":0,"q\u0074y":1}]}`,
		"exponent":         `{"n":1e309}`, "tiny-exponent": `{"n":1e-309}`, "large-number": `{"n":` + strings.Repeat("1", 129) + `}`,
		"deep": `{"x":` + nested + `}`, "wide": string(wide), "long-key": `{"` + strings.Repeat("x", 257) + `":1}`,
		"long-array": `{"x":[` + many + `,0]}`, "total-nodes": `{"x":[` + many + `],"y":[` + many + `]}`,
		"size": "{}" + strings.Repeat(" ", 32<<10),
	} {
		t.Run(name, func(t *testing.T) {
			if err := toolargs.Validate(plain, json.RawMessage(input)); err != toolargs.ErrInvalid {
				t.Fatal("malformed arguments accepted or unsafe error")
			}
		})
	}
	for name, input := range map[string]string{
		"schema-null": `null`, "schema-array": `{"type":"array"}`, "duplicate": `{"type":"array","type":"object"}`,
		"unknown-type": `{"type":"object","properties":{"x":{"type":"private-argument"}}}`,
		"local-ref":    `{"type":"object","properties":{"x":{"$ref":"#"}}}`,
		"external-ref": `{"type":"object","$ref":"https://schema.invalid/private-argument"}`,
		"dynamic-ref":  `{"type":"object","$dynamicRef":"#"}`, "recursive-ref": `{"type":"object","$recursiveRef":"#"}`,
		"remote-dialect":              `{"type":"object","$schema":"https://schema.invalid/custom"}`,
		"relative-dialect":            `{"type":"object","$schema":"draft-07/schema"}`,
		"custom-vocabulary":           `{"type":"object","$vocabulary":{}}`,
		"internal-extension":          `{"type":"object","regexProperties":true}`,
		"regex-arguments":             `{"type":"object","properties":{"p":{"format":"regex"}}}`,
		"pattern":                     `{"type":"object","pattern":"["}`,
		"long-pattern":                `{"type":"object","pattern":"` + strings.Repeat("x", 257) + `"}`,
		"combined-patterns":           `{"type":"object","patternProperties":{"(?:abc){500}":true,"(?:xyz){500}":false}}`,
		"expanded-pattern":            `{"type":"object","pattern":"(?:abcdefgh){1000}"}`,
		"expanded-pattern-properties": `{"type":"object","patternProperties":{"(?:abcdefgh){1000}":true}}`,
		"branches":                    `{"type":"object","oneOf":[` + strings.Repeat("{},", 16) + `{}]}`,
		"schema-count-overflow":       `{"type":"object","minProperties":1e100}`,
		"schema-budget":               `{"type":"object","enum":[` + many + `]}`,
	} {
		t.Run(name, func(t *testing.T) {
			raw := json.RawMessage(input)
			for _, err := range []error{toolargs.Check(raw), toolargs.Validate(raw, json.RawMessage(`{}`))} {
				if err != toolargs.ErrInvalid || strings.Contains(err.Error(), sensitive) {
					t.Fatal("unsafe schema accepted or raw validator error exposed")
				}
			}
		})
	}
}
