// Copyright 2026 DoltHub, Inc.
//
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file or at
// https://opensource.org/licenses/MIT.

package jsonpath

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQuotedMemberEscapes(t *testing.T) {
	tests := []struct {
		name     string
		doc      string
		path     string
		expected string
	}{
		{
			name:     "escaped double quotes",
			doc:      `{"f": {"key\"with\"dquotes": 2}}`,
			path:     `$.f."key\"with\"dquotes"`,
			expected: `2`,
		},
		{
			name:     "escaped backslashes",
			doc:      `{"f": {"key\\with\\backslashes": 4}}`,
			path:     `$.f."key\\with\\backslashes"`,
			expected: `4`,
		},
		{
			name:     "escaped backslash followed by quote",
			doc:      `{"a\\\"b": 1}`,
			path:     `$."a\\\"b"`,
			expected: `1`,
		},
		{
			name:     "trailing escaped backslash",
			doc:      `{"a\\": 1}`,
			path:     `$."a\\"`,
			expected: `1`,
		},
		{
			name:     "newline escape",
			doc:      `{"b\n": 1}`,
			path:     `$."b\n"`,
			expected: `1`,
		},
		{
			name:     "unicode uppercase newline escape",
			doc:      `{"b\n": 1}`,
			path:     `$."b\u000A"`,
			expected: `1`,
		},
		{
			name:     "unicode lowercase newline escape",
			doc:      `{"b\n": 1}`,
			path:     `$."b\u000a"`,
			expected: `1`,
		},
		{
			name:     "all single-character RFC 8259 escapes",
			doc:      `{"a\b\f\n\r\t/\\\"": 1}`,
			path:     `$."a\b\f\n\r\t\/\\\""`,
			expected: `1`,
		},
		{
			name:     "escaped slash",
			doc:      `{"a/b": 1}`,
			path:     `$."a\/b"`,
			expected: `1`,
		},
		{
			name:     "unicode ASCII and BMP escapes",
			doc:      `{"a\"\\é": 1}`,
			path:     `$."\u0061\u0022\u005C\u00e9"`,
			expected: `1`,
		},
		{
			name:     "unicode surrogate pair emoji",
			doc:      `{"😀": 1}`,
			path:     `$."\uD83D\uDE00"`,
			expected: `1`,
		},
		{
			name:     "unicode vertical tab case insensitivity",
			doc:      `{"a\u000bb": 1}`,
			path:     `$."a\u000Bb"`,
			expected: `1`,
		},
		{
			name:     "literal UTF-8 characters in quoted member",
			doc:      `{"café": {"naïve": 42}}`,
			path:     `$."café"."naïve"`,
			expected: `42`,
		},
		{
			name:     "escaped key followed by nested key",
			doc:      `{"b\n": {"c": 1}}`,
			path:     `$."b\u000A".c`,
			expected: `1`,
		},
		{
			name:     "escaped key followed by array index",
			doc:      `{"b\n": [10, 20]}`,
			path:     `$."b\u000A"[1]`,
			expected: `20`,
		},
		{
			name:     "escaped key followed by range",
			doc:      `{"b\n": [10, 20, 30]}`,
			path:     `$."b\u000A"[0:1]`,
			expected: `[10, 20]`,
		},
		{
			name:     "escaped key followed by array wildcard",
			doc:      `{"b\n": [10, 20]}`,
			path:     `$."b\u000A"[*]`,
			expected: `[10, 20]`,
		},
		{
			name:     "escaped key followed by array wildcard wrapping non-array",
			doc:      `{"a":[null,{"x":1}]}`,
			path:     `$."\u0061"[*].*`,
			expected: `[1]`,
		},
		{
			name:     "escaped key followed by member wildcard",
			doc:      `{"a\"b": {"x": 1, "y": 2}}`,
			path:     `$."a\"b".*`,
			expected: `[1, 2]`,
		},
		{
			name:     "array wildcard followed by escaped key",
			doc:      `[{"b\n": 1}, {"b\n": 2}]`,
			path:     `$[*]."b\u000A"`,
			expected: `[1, 2]`,
		},
		{
			name:     "recursive descent to escaped key",
			doc:      `{"x": {"b\n": 1}, "y": {"b\n": 2}}`,
			path:     `$.."b\u000A"`,
			expected: `[1, 2]`,
		},
		{
			name:     "quoted key containing brackets",
			doc:      `{"a[0]": 7}`,
			path:     `$."a[0]"`,
			expected: `7`,
		},
		{
			name:     "quoted key containing non-numeric brackets",
			doc:      `{"a[b]": 8}`,
			path:     `$."a[b]"`,
			expected: `8`,
		},
		{
			name:     "quoted key containing unmatched open bracket",
			doc:      `{"a[": 6}`,
			path:     `$."a["`,
			expected: `6`,
		},
		{
			name:     "quoted key containing unicode-escaped brackets",
			doc:      `{"a[0]": 7}`,
			path:     `$."a\u005B0\u005D"`,
			expected: `7`,
		},
		{
			name:     "quoted asterisk key is literal not wildcard",
			doc:      `{"*": 9, "other": 1}`,
			path:     `$."*"`,
			expected: `9`,
		},
		{
			name:     "quoted unicode-escaped asterisk key is literal not wildcard",
			doc:      `{"*": 9, "other": 1}`,
			path:     `$."\u002A"`,
			expected: `9`,
		},
		{
			name:     "quoted asterisk key followed by wildcard",
			doc:      `{"*": {"a": 1, "b": 2}}`,
			path:     `$."*".*`,
			expected: `[1, 2]`,
		},
		{
			name:     "quoted asterisk key followed by double-dot scan",
			doc:      `{"*": {"x": {"a": 1}, "y": {"a": 2}}}`,
			path:     `$."*"..a`,
			expected: `[1, 2]`,
		},
		{
			name:     "quoted dollar key is literal not root",
			doc:      `{"$": 5}`,
			path:     `$."$"`,
			expected: `5`,
		},
		{
			name:     "quoted unicode-escaped dollar key is literal not root",
			doc:      `{"$": 5}`,
			path:     `$."\u0024"`,
			expected: `5`,
		},
		{
			name:     "filter on quoted key with escaped member in predicate",
			doc:      `{"items\n": [{"k\n": 5}, {"k\n": 15}]}`,
			path:     `$."items\u000A"[?(@."k\n" > 10)]."k\u000a"`,
			expected: `[15]`,
		},
		{
			name:     "filter predicate with quoted asterisk, dollar, and bracket keys",
			doc:      `{"items": [{"*": 5, "$": 1, "a[0]": "low"}, {"*": 15, "$": 2, "a[0]": "high"}]}`,
			path:     `$.items[?(@."*" > 10)]."a[0]"`,
			expected: `["high"]`,
		},
		{
			name:     "filter predicate with quoted dollar key",
			doc:      `{"items": [{"$": 1, "*": "low"}, {"$": 20, "*": "high"}]}`,
			path:     `$.items[?(@."$" > 10)]."*"`,
			expected: `["high"]`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var doc, expected interface{}
			require.NoError(t, json.Unmarshal([]byte(tt.doc), &doc))
			require.NoError(t, json.Unmarshal([]byte(tt.expected), &expected))

			got, err := JsonPathLookup(doc, tt.path)
			require.NoError(t, err)
			assert.Equal(t, expected, got)
		})
	}
}

func TestQuotedMemberEscapeErrors(t *testing.T) {
	invalidPaths := []struct {
		name string
		path string
	}{
		{"invalid escape sequence", `$."a\q"`},
		{"short unicode escape", `$."a\u12"`},
		{"non-hex unicode escape", `$."a\uZZZZ"`},
		{"lone high surrogate", `$."a\uD800"`},
		{"high surrogate followed by non-surrogate", `$."a\uD800\u0041"`},
		{"lone low surrogate", `$."a\uDC00"`},
		{"unescaped newline control char", "$." + "\"a\nb\""},
		{"unescaped null byte control char", "$." + "\"a\x00b\""},
		{"unescaped tab control char", "$." + "\"a\tb\""},
		{"unterminated quote", `$."unterminated`},
		{"unterminated quote after escaped quote", `$."abc\"`},
		{"unterminated quote after trailing backslash", `$."abc\`},
		{"missing dot before quoted member", `$"abc"`},
		{"trailing characters after quoted member", `$."a"b`},
	}

	doc := map[string]interface{}{"a": 1}
	for _, tt := range invalidPaths {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Compile(tt.path)
			assert.Error(t, err, "expected Compile error for %q", tt.path)

			_, err = JsonPathLookup(doc, tt.path)
			assert.Error(t, err, "expected JsonPathLookup error for %q", tt.path)
		})
	}
}

func TestUnescapeMemberName(t *testing.T) {
	valid := []struct {
		raw      string
		expected string
	}{
		{`."plain"`, "plain"},
		{`.""`, ""},
		{`."a\"b"`, `a"b`},
		{`."a\\b"`, `a\b`},
		{`."a\/b""`, `a/b`},
		{`."\b\f\n\r\t"`, "\b\f\n\r\t"},
		{`."b\u000A"`, "b\n"},
		{`."b\u000a"`, "b\n"},
		{`."\u0061\u0022\u005C\u00e9"`, "a\"\\é"},
		{`."\uD83D\uDE00"`, "😀"},
		{`."café"`, "café"},
	}
	for _, tt := range valid {
		t.Run(tt.raw, func(t *testing.T) {
			p := parser{src: tt.raw}
			memberLeg, err := p.parseMemberLeg()
			require.NoError(t, err)
			assert.Equal(t, tt.expected, memberLeg.key)
		})
	}

	invalid := []string{
		`."a\q"`,
		`."a\"`,
		`."\u12"`,
		`."\uZZZZ"`,
		`."\uD800"`,
		`."\uD800\u0041"`,
		`."\uDC00"`,
		".\"a\nb\"",
		".\"a\x00b\"",
		".\"a\\n\tb\"",
	}
	for _, raw := range invalid {
		t.Run("invalid_"+raw, func(t *testing.T) {
			p := parser{src: raw}
			_, err := p.parseMemberLeg()
			assert.Error(t, err)
		})
	}
}
