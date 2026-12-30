// Copyright 2015, 2021, 2026; oliver, DoltHub Authors
//
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file or at
// https://opensource.org/licenses/MIT.

package jsonpath

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var json_data interface{}

func init() {
	data := `
{
    "store": {
        "book": [
            {
                "category": "reference",
                "author": "Nigel Rees",
                "title": "Sayings of the Century",
                "price": 8.95
            },
            {
                "category": "fiction",
                "author": "Evelyn Waugh",
                "title": "Sword of Honour",
                "price": 12.99
            },
            {
                "category": "fiction",
                "author": "Herman Melville",
                "title": "Moby Dick",
                "isbn": "0-553-21311-3",
                "price": 8.99
            },
            {
                "category": "fiction",
                "author": "J. R. R. Tolkien",
                "title": "The Lord of the Rings",
                "isbn": "0-395-19395-8",
                "price": 22.99
            }
        ],
        "bicycle": {
            "color": "red",
            "price": 19.95
        }
    },
    "expensive": 10
}
`
	if err := json.Unmarshal([]byte(data), &json_data); err != nil {
		panic(err)
	}
}

func Test_jsonpath_JsonPathLookup_1(t *testing.T) {
	// empty string
	_, err := JsonPathLookup(json_data, "")
	require.Error(t, err)

	// key from root
	res, err := JsonPathLookup(json_data, "$.expensive")
	require.NoError(t, err)
	assert.Equal(t, 10.0, res)

	// single index
	res, err = JsonPathLookup(json_data, "$.store.book[0].price")
	require.NoError(t, err)
	assert.Equal(t, 8.95, res)

	// quoted - single index
	res, err = JsonPathLookup(json_data, `$."store"."book"[0]."price"`)
	require.NoError(t, err)
	assert.Equal(t, 8.95, res)

	// last index
	res, err = JsonPathLookup(json_data, "$.store.book[last].isbn")
	require.NoError(t, err)
	assert.Equal(t, "0-395-19395-8", res)

	// last-1 index
	res, err = JsonPathLookup(json_data, "$.store.book[last-1].isbn")
	require.NoError(t, err)
	assert.Equal(t, "0-553-21311-3", res)

	// range [0 to 1]
	res, err = JsonPathLookup(json_data, "$.store.book[0 to 1].price")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{8.95, 12.99}, res)

	res, err = JsonPathLookup(json_data, "$.store.book[0 to 1].title")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{"Sayings of the Century", "Sword of Honour"}, res)

	// full array via [0 to last]
	res, err = JsonPathLookup(json_data, "$.store.book[0 to last].price")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{8.95, 12.99, 8.99, 22.99}, res)

	// full array via [*]
	res, err = JsonPathLookup(json_data, "$.store.book[*].price")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{8.95, 12.99, 8.99, 22.99}, res)

	// null input
	res, err = JsonPathLookup(nil, "$.store")
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)

	res, err = JsonPathLookup(nil, "$[*]")
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)

	res, err = JsonPathLookup(nil, "$")
	require.NoError(t, err)
	assert.Nil(t, res)

	// auto-wrapping JSON null as single-element array
	res, err = JsonPathLookup(nil, "$[0]")
	require.NoError(t, err)
	assert.Nil(t, res)

	res, err = JsonPathLookup(nil, "$[last]")
	require.NoError(t, err)
	assert.Nil(t, res)

	res, err = JsonPathLookup(nil, "$[1]")
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)
}

func Test_jsonpath_authors_of_all_books(t *testing.T) {
	res, err := JsonPathLookup(json_data, "$.store.book[*].author")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{
		"Nigel Rees",
		"Evelyn Waugh",
		"Herman Melville",
		"J. R. R. Tolkien",
	}, res)

	// Missing leading '$' is an error in MySQL.
	_, err = JsonPathLookup(json_data, "store.book[*].author")
	require.Error(t, err)
	assert.False(t, ErrKeyError.Is(err))
}

func TestCompiledAPI(t *testing.T) {
	c := MustCompile("$.expensive")
	assert.Equal(t, "Compiled lookup: $.expensive", c.String())
	val, err := c.Lookup(json_data)
	require.NoError(t, err)
	assert.Equal(t, 10.0, val)

	assert.Panics(t, func() {
		MustCompile("invalid")
	})
}

func TestCompileInvalidPaths(t *testing.T) {
	invalidPaths := []struct {
		name string
		path string
	}{
		{"empty", ""},
		{"whitespace only", "   \t\n  "},
		{"missing dollar", "store.book"},
		{"at scope not supported in MySQL", "@.price"},
		{"trailing dot", "$."},
		{"trailing dot after member", "$.a."},
		{"double dot IETF recursive descent", "$..author"},
		{"dot before bracket", "$[0].[0]"},
		{"dot before bracket after root", "$.[0]"},
		{"unclosed bracket", "$["},
		{"unclosed bracket with index", "$[0"},
		{"unclosed bracket with wildcard", "$[*"},
		{"unclosed bracket with range", "$[0 to 1"},
		{"empty bracket", "$[]"},
		{"negative index", "$[-1]"},
		{"plus index", "$[+0]"},
		{"comma multiple indices", "$[0,1]"},
		{"colon slice", "$[0:2]"},
		{"colon open start", "$[:2]"},
		{"colon open end", "$[1:]"},
		{"colon both open", "$[:]"},
		{"filter expression", "$[?(@.price < 10)]"},
		{"script expression", "$[(@.length-1)]"},
		{"quoted member in brackets single", "$['a']"},
		{"quoted member in brackets double", `$["a"]`},
		{"unquoted key starting with digit", "$.0"},
		{"unquoted key with digit prefix", "$.1abc"},
		{"unquoted key with space", "$.a b"},
		{"unquoted key with hyphen", "$.a-b"},
		{"unquoted key with single quote", "$.a'b"},
		{"unquoted key with punctuation", "$.a@b"},
		{"unterminated quote", `$."unterminated`},
		{"invalid escape in quoted key", `$."a\'b"`},
		{`\x hex escapes are not supported by MySQL`, `$."\x41"`},
		{"incomplete unicode escape", `$."\u12"`},
		{"non-hex unicode escape", `$."\u123g"`},
		{"lone high surrogate", `$."\uD83D"`},
		{"lone low surrogate", `$."\uDE00"`},
		{"high surrogate followed by non-low", `$."\uD83D\u0041"`},
		{"unescaped control char in quoted key", "$.\"a\nb\""},
		{"unescaped tab in quoted key", "$.\"a\tb\""},
		{"single asterisk leg", "$*.a"},
		{"trailing ellipsis", "$**"},
		{"trailing ellipsis after leg", "$.a**"},
		{"triple asterisk", "$***.a"},
		{"quadruple asterisk", "$****.a"},
		{"dot double asterisk", "$.**.a"},
		{"dot triple asterisk", "$.***.a"},
		{"space inside ellipsis", "$* *.a"},
		{"uppercase LAST", "$[LAST]"},
		{"uppercase TO", "$[0 TO 1]"},
		{"last with plus", "$[last+1]"},
		{"last with trailing minus", "$[last-]"},
		{"last with negative offset", "$[last--1]"},
		{"last prefix identifier", "$[last1]"},
		{"missing space before to", "$[0to 1]"},
		{"missing space after to", "$[0 to1]"},
		{"inverted static range from start", "$[3 to 2]"},
		{"inverted static range from end", "$[last to last-1]"},
		{"inverted static range from end 2", "$[last-1 to last-2]"},
		{"index overflow uint32", "$[4294967296]"},
		{"index huge overflow", "$[99999999999999999999]"},
		{"last offset overflow uint32", "$[last-4294967296]"},
		{"extra trailing token", "$.a b"},
		{"extra closing bracket", "$.a]"},
		{"invalid UTF-8 in unquoted key", "$.\xff"},
		{"invalid UTF-8 in quoted key", "$.\"\xff\""},
		{"invalid UTF-8 before newline escape in quoted key", "$.\"\xff\\n\""},
		{"invalid UTF-8 after newline escape in quoted key", "$.\"\\n\xff\""},
		{"invalid UTF-8 before unicode escape in quoted key", "$.\"\xff\\u0061\""},
		{"invalid UTF-8 before unicode escape in unquoted key", "$.\xff\\u0061"},
		{"unquoted emoji", "$.😀"},
		{"unquoted em-dash", "$.a—x"},
		{"unquoted unicode escaped digit start", `$.\u0030`},
		{"unquoted unicode escaped emoji", `$.\uD83D\uDE00`},
		{"unquoted escaped newline", `$.a\nb`},
		{"unquoted escaped space", `$.a\u0020b`},
		{"unquoted escaped asterisk", `$.\u002a`},
		{"unquoted combining mark start", "$.\u0300"},
		{"unquoted connector punctuation start", "$.\u203F"},
		{"unquoted trailing backslash", `$.a\`},
		{"unquoted invalid escape", `$.a\q`},
		{"unquoted embedded quote with escape", `$.a"\u0062`},
		{"wildcard with trailing text in brackets", "$[*a]"},
	}

	for _, tc := range invalidPaths {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Compile(tc.path)
			assert.Nil(t, c)
			require.Error(t, err, "expected syntax error for path %q", tc.path)
			assert.False(t, ErrKeyError.Is(err), "syntax error must not be ErrKeyError for path %q", tc.path)
		})
	}
}

func TestCompileErrorMessages(t *testing.T) {
	_, err := Compile("FOO")
	require.EqualError(t, err, "Invalid JSON path expression. Path must start with '$', but received: 'FOO'")

	_, err = Compile("$[")
	require.EqualError(t, err, "Invalid JSON path expression. Missing ']'")

	_, err = Compile("$[*].email[")
	require.EqualError(t, err, "Invalid JSON path expression. Missing ']'")
}

func TestMySQLQuotedAndUnquotedKeys(t *testing.T) {
	docJSON := `{
		"simple": 1,
		"_under": 2,
		"$dollar": 3,
		"a1_b2$3": 4,
		"café": 5,
		"日本語": 6,
		"key.with.dots": 7,
		"key with spaces": 8,
		"key\"with\"dquotes": 9,
		"key'with'squotes": 10,
		"key\\with\\backslashes": 11,
		"key/slash": 12,
		"line\nbreak": 13,
		"tab\there": 14,
		"0": 15,
		"*": 16,
		"**": 17,
		"emoji😀": 18,
		"": 19
	}`
	var doc interface{}
	require.NoError(t, json.Unmarshal([]byte(docJSON), &doc))

	tests := []struct {
		path string
		want interface{}
	}{
		{"$.simple", 1.0},
		{"$._under", 2.0},
		{"$.$dollar", 3.0},
		{"$.a1_b2$3", 4.0},
		{"$.café", 5.0},
		{"$.日本語", 6.0},
		{`$."key.with.dots"`, 7.0},
		{`$."key with spaces"`, 8.0},
		{`$."key\"with\"dquotes"`, 9.0},
		{`$."key'with'squotes"`, 10.0},
		{`$."key\\with\\backslashes"`, 11.0},
		{`$."key\/slash"`, 12.0},
		{`$."key/slash"`, 12.0},
		{`$."line\nbreak"`, 13.0},
		{`$."tab\there"`, 14.0},
		{`$."0"`, 15.0},
		{`$."*"`, 16.0},
		{`$."**"`, 17.0},
		{`$."emoji\uD83D\uDE00"`, 18.0},
		{`$."\u0073imple"`, 1.0},
		{`$.""`, 19.0},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, err := JsonPathLookup(doc, tc.path)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMySQLUnquotedUnicodeEscapesAndIdentifiers(t *testing.T) {
	doc := map[string]interface{}{
		"a":        map[string]interface{}{"b": 1.0},
		"ab":       []interface{}{10.0, 20.0},
		"$":        3.0,
		"_":        4.0,
		"a0":       5.0,
		"café":     6.0,
		"a\u0300":  7.0,  // combining grave accent (Mn)
		"a\u203Fb": 8.0,  // connector punctuation undertie (Pc)
		"a\u200Cb": 9.0,  // ZWNJ
		"a\u200Db": 10.0, // ZWJ
		"\u2160":   11.0, // Roman numeral one (Nl)
		"a\u0660":  12.0, // Arabic-Indic digit zero (Nd)
	}

	tests := []struct {
		path string
		want interface{}
	}{
		{`$.\u0061.b`, 1.0},
		{`$.a\u0062[1]`, 20.0},
		{`$.\u0024`, 3.0},
		{`$.\u005F`, 4.0},
		{`$.a\u0030`, 5.0},
		{`$.caf\u00e9`, 6.0},
		{`$.a\u0300`, 7.0},
		{"$.a\u0300", 7.0},
		{`$.a\u203Fb`, 8.0},
		{"$.a\u203Fb", 8.0},
		{`$.a\u200Cb`, 9.0},
		{`$.a\u200Db`, 10.0},
		{`$.\u2160`, 11.0},
		{"$.\u2160", 11.0},
		{`$.a\u0660`, 12.0},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, err := JsonPathLookup(doc, tc.path)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMySQLWhitespaceHandling(t *testing.T) {
	var doc interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"a": [10, 20, 30], "b": {"c": 42}}`), &doc))

	tests := []struct {
		path string
		want interface{}
	}{
		{" $ ", doc},
		{"  $.b.c  ", 42.0},
		{"$ . b . c", 42.0},
		{"$ . \"b\" . \"c\"", 42.0},
		{"$ .a [ 1 ] ", 20.0},
		{"$.a[ last ]", 30.0},
		{"$.a[ last - 1 ]", 20.0},
		{"$.a[ 0  to  1 ]", []interface{}{10.0, 20.0}},
		{"$.a[ last - 1  to  last ]", []interface{}{20.0, 30.0}},
		{"$.a[ * ]", []interface{}{10.0, 20.0, 30.0}},
		{"$ . * ", []interface{}{[]interface{}{10.0, 20.0, 30.0}, map[string]interface{}{"c": 42.0}}},
		{"$ ** .c", []interface{}{42.0}},
		{"$.* **.c", []interface{}{42.0}},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, err := JsonPathLookup(doc, tc.path)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestMySQLMemberWildcard(t *testing.T) {
	var doc interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"bb": 1, "aa": 2, "c": 3}`), &doc))

	// Keys sorted by length ascending, then lexicographically: "c", "aa", "bb".
	got, err := JsonPathLookup(doc, "$.*")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{3.0, 2.0, 1.0}, got)

	// A multi-value path returns an array even if there's only one match.
	got, err = JsonPathLookup(map[string]interface{}{"only": 1.0}, "$.*")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{1.0}, got)

	// Empty object returns ErrKeyError.
	got, err = JsonPathLookup(map[string]interface{}{}, "$.*")
	assert.Nil(t, got)
	assert.True(t, ErrKeyError.Is(err))

	// Non-object (array, scalar, null) returns ErrKeyError.
	for _, nonObj := range []interface{}{
		[]interface{}{map[string]interface{}{"a": 1.0}},
		[]interface{}{1.0, 2.0},
		1.0,
		"hello",
		true,
		nil,
	} {
		got, err = JsonPathLookup(nonObj, "$.*")
		assert.Nil(t, got)
		assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for %T", nonObj)
	}
}

func TestMySQLMemberAccessOnNonObject(t *testing.T) {
	// MySQL does NOT unwrap arrays for member access.
	var arrOfObjs interface{}
	require.NoError(t, json.Unmarshal([]byte(`[{"a": 1}, {"a": 2}]`), &arrOfObjs))

	got, err := JsonPathLookup(arrOfObjs, "$.a")
	assert.Nil(t, got)
	assert.True(t, ErrKeyError.Is(err))

	for _, nonObj := range []interface{}{1.0, "str", true, nil, []interface{}{}} {
		got, err = JsonPathLookup(nonObj, "$.a")
		assert.Nil(t, got)
		assert.True(t, ErrKeyError.Is(err))
	}
}

func TestMySQLArrayAutoWrapping(t *testing.T) {
	nonArrays := []interface{}{
		1.0,
		"hello",
		true,
		nil,
		map[string]interface{}{"a": 5.0},
	}

	for _, v := range nonArrays {
		// Single-index accessors that match element 0 return v directly.
		for _, path := range []string{"$[0]", "$[last]", "$[last-0]", "$[0][0]", "$[last][0]"} {
			got, err := JsonPathLookup(v, path)
			require.NoError(t, err, "val=%v path=%s", v, path)
			assert.Equal(t, v, got, "val=%v path=%s", v, path)
		}

		// Single-index accessors outside [0] return ErrKeyError.
		for _, path := range []string{"$[1]", "$[last-1]", "$[0][1]", "$[4294967295]"} {
			got, err := JsonPathLookup(v, path)
			assert.Nil(t, got, "val=%v path=%s", v, path)
			assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for val=%v path=%s, got %v", v, path, err)
		}

		// Ranges covering index 0 match v, wrapped in []interface{}.
		for _, path := range []string{"$[0 to 0]", "$[0 to 5]", "$[0 to last]", "$[last to last]", "$[last-3 to last]", "$[last-3 to 2]"} {
			got, err := JsonPathLookup(v, path)
			require.NoError(t, err, "val=%v path=%s", v, path)
			assert.Equal(t, []interface{}{v}, got, "val=%v path=%s", v, path)
		}

		// Ranges not covering index 0 return ErrKeyError.
		for _, path := range []string{"$[1 to 2]", "$[1 to last]", "$[0 to last-1]", "$[last-2 to last-1]"} {
			got, err := JsonPathLookup(v, path)
			assert.Nil(t, got, "val=%v path=%s", v, path)
			assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for val=%v path=%s, got %v", v, path, err)
		}

		// Array wildcard [*] does NOT auto-wrap non-arrays in MySQL.
		got, err := JsonPathLookup(v, "$[*]")
		assert.Nil(t, got, "val=%v", v)
		assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for $[*] on %T", v)
	}
}

func TestMySQLArrayRanges(t *testing.T) {
	var arr interface{}
	require.NoError(t, json.Unmarshal([]byte(`[1, 2, 3, 4, 5]`), &arr))

	tests := []struct {
		path    string
		want    interface{}
		noMatch bool
	}{
		{"$[*]", []interface{}{1.0, 2.0, 3.0, 4.0, 5.0}, false},
		{"$[1 to 3]", []interface{}{2.0, 3.0, 4.0}, false},
		{"$[3 to 10000]", []interface{}{4.0, 5.0}, false},
		{"$[2 to 2]", []interface{}{3.0}, false},
		{"$[last]", 5.0, false},
		{"$[last-0]", 5.0, false},
		{"$[last-4]", 1.0, false},
		{"$[last-5]", nil, true},
		{"$[last-2 to last-1]", []interface{}{3.0, 4.0}, false},
		{"$[last-2 to last]", []interface{}{3.0, 4.0, 5.0}, false},
		{"$[last-100 to last]", []interface{}{1.0, 2.0, 3.0, 4.0, 5.0}, false},
		{"$[last-100 to last-5]", nil, true},
		{"$[last-3 to 2]", []interface{}{2.0, 3.0}, false},
		{"$[last-1 to 1]", nil, true},
		{"$[4 to last-2]", nil, true},
		{"$[10 to 20]", nil, true},
		{"$[0 to 4294967295]", []interface{}{1.0, 2.0, 3.0, 4.0, 5.0}, false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, err := JsonPathLookup(arr, tc.path)
			if tc.noMatch {
				assert.Nil(t, got)
				assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	// Range followed by member lookup (WL#9831 example).
	var objs interface{}
	require.NoError(t, json.Unmarshal([]byte(`[{"x":1},{"y":2},{"y":3},{"z":4}]`), &objs))
	got, err := JsonPathLookup(objs, "$[1 to 10].y")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{2.0, 3.0}, got)

	// Empty array with ranges returns ErrKeyError.
	for _, path := range []string{"$[0 to 0]", "$[0 to 1]", "$[0 to last]", "$[last to last]", "$[last]"} {
		got, err := JsonPathLookup([]interface{}{}, path)
		assert.Nil(t, got)
		assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for %s on []", path)
	}
}

func TestMySQLMultiDimensionalArrayRanges(t *testing.T) {
	var arr interface{}
	require.NoError(t, json.Unmarshal([]byte(`[[[1, 2], [3, 4]], [[5, 6], [7, 8]]]`), &arr))

	tests := []struct {
		path    string
		want    interface{}
		noMatch bool
	}{
		{"$[*]", []interface{}{[]interface{}{[]interface{}{1.0, 2.0}, []interface{}{3.0, 4.0}}, []interface{}{[]interface{}{5.0, 6.0}, []interface{}{7.0, 8.0}}}, false},
		{"$[*][*]", []interface{}{[]interface{}{1.0, 2.0}, []interface{}{3.0, 4.0}, []interface{}{5.0, 6.0}, []interface{}{7.0, 8.0}}, false},
		{"$[*][*][*]", []interface{}{1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0}, false},
		{"$[0 to 1][0 to 1][0 to 1]", []interface{}{1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0}, false},
		{"$[0 to 1][0][0 to 1]", []interface{}{1.0, 2.0, 5.0, 6.0}, false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			got, err := JsonPathLookup(arr, tc.path)
			if tc.noMatch {
				assert.Nil(t, got)
				assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	// Range followed by member lookup (WL#9831 example).
	var objs interface{}
	require.NoError(t, json.Unmarshal([]byte(`[{"x":1},{"y":2},{"y":3},{"z":4}]`), &objs))
	got, err := JsonPathLookup(objs, "$[1 to 10].y")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{2.0, 3.0}, got)

	// Empty array with ranges returns ErrKeyError.
	for _, path := range []string{"$[0 to 0]", "$[0 to 1]", "$[0 to last]", "$[last to last]", "$[last]"} {
		got, err := JsonPathLookup([]interface{}{}, path)
		assert.Nil(t, got)
		assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError for %s on []", path)
	}
}

func TestMySQLEllipsis(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		path string
		want string // empty means ErrKeyError
	}{
		{
			name: "basic descendant member",
			doc:  `{"a": {"b": 1}, "c": {"b": 2}}`,
			path: "$**.b",
			want: `[1, 2]`,
		},
		{
			name: "zero intermediate legs and nested matches",
			doc:  `{"a": {"a": 1}}`,
			path: "$**.a",
			want: `[{"a": 1}, 1]`,
		},
		{
			name: "descend through arrays and objects",
			doc:  `["abc", [{"k": "10"}, "def"], {"x": "abc"}, {"y": "bcd"}]`,
			path: "$**.k",
			want: `["10"]`,
		},
		{
			name: "all prices in bookstore",
			doc:  `{"store": {"book": [{"price": 8.95}, {"price": 12.99}], "bicycle": {"price": 19.95}}}`,
			path: "$.store**.price",
			want: `[8.95, 12.99, 19.95]`,
		},
		{
			name: "ellipsis with array index deduplicates auto-wrapped elements",
			doc:  `[1, 2]`,
			path: "$**[0]",
			want: `[1, 2]`,
		},
		{
			name: "ellipsis with array index on scalar",
			doc:  `5`,
			path: "$**[0]",
			want: `[5]`,
		},
		{
			name: "ellipsis with array index on null",
			doc:  `null`,
			path: "$**[0]",
			want: `[null]`,
		},
		{
			name: "multiple ellipses deduplicate same target node",
			doc:  `{"a": {"b": {"a": {"b": 1}}}}`,
			path: "$**.a**.b",
			want: `[{"a": {"b": 1}}, 1]`,
		},
		{
			name: "duplicate values at distinct locations are preserved",
			doc:  `{"a": 1, "b": {"a": 1}}`,
			path: "$**.a",
			want: `[1, 1]`,
		},
		{
			name: "ellipsis followed by member wildcard",
			doc:  `{"a": {"b": 1}}`,
			path: "$**.*",
			want: `[{"b": 1}, 1]`,
		},
		{
			name: "ellipsis followed by array wildcard",
			doc:  `{"a": [1, [2, 3]]}`,
			path: "$**[*]",
			want: `[1, [2, 3], 2, 3]`,
		},
		{
			name: "ellipsis no match",
			doc:  `{"a": {"b": 1}}`,
			path: "$**.missing",
			want: "",
		},
		{
			name: "ellipsis after prefix",
			doc:  `{"a": {"x": 1}, "b": {"c": {"x": 2}}}`,
			path: "$.b**.x",
			want: `[2]`,
		},
		{
			name: "adjacent ellipses separated by space",
			doc:  `{"a": {"b": 1}}`,
			path: "$** **.b",
			want: `[1]`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var doc interface{}
			require.NoError(t, json.Unmarshal([]byte(tc.doc), &doc))

			got, err := JsonPathLookup(doc, tc.path)
			if tc.want == "" {
				assert.Nil(t, got)
				assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)
				return
			}
			require.NoError(t, err)
			encoded, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(encoded))
		})
	}
}

func TestTypedGoMapsAndSlices(t *testing.T) {
	// map[string]string
	m := map[string]string{"key1": "hah1", "key2": "hah2", "k": "short"}
	got, err := JsonPathLookup(m, "$.key1")
	require.NoError(t, err)
	assert.Equal(t, "hah1", got)

	got, err = JsonPathLookup(m, "$.*")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{"short", "hah1", "hah2"}, got)

	// []int
	s := []int{10, 20, 30, 40}
	got, err = JsonPathLookup(s, "$[0]")
	require.NoError(t, err)
	assert.Equal(t, 10, got)

	got, err = JsonPathLookup(s, "$[last]")
	require.NoError(t, err)
	assert.Equal(t, 40, got)

	got, err = JsonPathLookup(s, "$[1 to 2]")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{20, 30}, got)

	got, err = JsonPathLookup(s, "$[*]")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{10, 20, 30, 40}, got)

	// []map[string]interface{}
	objs := []map[string]interface{}{{"a": 1}, {"a": 2}}
	got, err = JsonPathLookup(objs, "$[*].a")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{1, 2}, got)

	// Direct member access on slice returns ErrKeyError in MySQL.
	got, err = JsonPathLookup(objs, "$.a")
	assert.Nil(t, got)
	assert.True(t, ErrKeyError.Is(err))

	// MaxUint32 index compiles and cleanly reports no match.
	got, err = JsonPathLookup(s, "$[4294967295]")
	assert.Nil(t, got)
	assert.True(t, ErrKeyError.Is(err))
	assert.Equal(t, uint32(math.MaxUint32), MustCompile("$[4294967295]").legs[0].start.offset)
}

func Test_jsonpath_null_in_the_middle(t *testing.T) {
	data := `{"head_commit": null}`
	var j interface{}
	require.NoError(t, json.Unmarshal([]byte(data), &j))

	res, err := JsonPathLookup(j, "$.head_commit.author.username")
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)
}

func Test_jsonpath_rootnode_is_array(t *testing.T) {
	data := `[{
    "test": 12.34
}, {
	"test": 13.34
}, {
	"test": 14.34
}]
`
	var j interface{}
	require.NoError(t, json.Unmarshal([]byte(data), &j))

	res, err := JsonPathLookup(j, "$[0].test")
	require.NoError(t, err)
	assert.Equal(t, 12.34, res)
}

func Test_jsonpath_rootnode_is_array_range(t *testing.T) {
	data := `[{
    "test": 12.34
}, {
	"test": 13.34
}, {
	"test": 14.34
}]
`
	var j interface{}
	require.NoError(t, json.Unmarshal([]byte(data), &j))

	res, err := JsonPathLookup(j, "$[0 to 1].test")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{12.34, 13.34}, res)
}

func Test_jsonpath_rootnode_is_nested_array(t *testing.T) {
	data := `[ [ {"test":1.1}, {"test":2.1} ], [ {"test":3.1}, {"test":4.1} ] ]`
	var j interface{}
	require.NoError(t, json.Unmarshal([]byte(data), &j))

	res, err := JsonPathLookup(j, "$[0][0].test")
	require.NoError(t, err)
	assert.Equal(t, 1.1, res)
}

func Test_jsonpath_rootnode_is_nested_array_range(t *testing.T) {
	data := `[ [ {"test":1.1}, {"test":2.1} ], [ {"test":3.1}, {"test":4.1} ] ]`
	var j interface{}
	require.NoError(t, json.Unmarshal([]byte(data), &j))

	res, err := JsonPathLookup(j, "$[0 to 1][0].test")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{1.1, 3.1}, res)
}

// A property lookup over a selection must distinguish no matching properties
// from properties whose values are JSON null, empty arrays, or empty objects.
func TestWildcardPropertyMatches(t *testing.T) {
	tests := []struct {
		name     string
		document string
		path     string
		expected string
	}{
		{"missing", `[{}]`, `$[*].email`, ""},
		{"empty object", `[{}]`, `$[0]`, "{}"},
		{"wildcard empty object", `[{}]`, `$[*]`, "[{}]"},
		{"empty array", `{"a":[]}`, `$.a`, "[]"},
		{"wildcard empty array", `{"a":[]}`, `$.*`, "[[]]"},
		{"all missing", `[{},{}]`, `$[*].email`, ""},
		{"non-object candidates", `[null,1,"x",{}]`, `$[*].email`, ""},
		{"nested array", `{"users":[{}]}`, `$.users[*].email`, ""},
		{"later leg", `[{}]`, `$[*].email.name`, ""},
		{"nested selection misses", `[[{}],[{}]]`, `$[*].email`, ""},
		{"missing then present", `[{}, {"email":"x"}]`, `$[*].email`, `["x"]`},
		{"present then missing", `[{"email":"x"}, {}]`, `$[*].email`, `["x"]`},
		{"null value", `[{"email":null}, {}]`, `$[*].email`, `[null]`},
		{"empty array value", `[{"email":[]}, {}]`, `$[*].email`, `[[]]`},
		{"empty array wildcard", `[{"email":[]}, {}]`, `$[*][*]`, ""},
		{"empty nested array wildcard", `[{"email":[]}, {}]`, `$[*].email[*]`, ""},
		{"empty object value", `[{"email":{}}, {}]`, `$[*].email`, `[{}]`},
		{"empty object wildcard", `[{"email":{}}, {}]`, `$[*].email.*`, ""},
		{"distinguish between a single array result and multiple results", `[{"a":[1,11]},{"a":[2,22]}]`, `$[*].a[1]`, `[11, 22]`},

		{"empty root", `[]`, `$`, `[]`},
		{"empty member", `{"email":[]}`, `$.email`, `[]`},
		{"null member", `{"email":null}`, `$.email`, `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var document interface{}
			if err := json.Unmarshal([]byte(tt.document), &document); err != nil {
				t.Fatal(err)
			}
			result, err := JsonPathLookup(document, tt.path)
			if tt.expected == "" {
				assert.True(t, ErrKeyError.Is(err), "expected missing-key error, got %v", err)
				assert.Nil(t, result)
				return
			}
			if !assert.NoError(t, err) {
				return
			}
			encoded, err := json.Marshal(result)
			if assert.NoError(t, err) {
				assert.JSONEq(t, tt.expected, string(encoded))
			}
		})
	}
}

func TestCanMatchDuplicates(t *testing.T) {
	tests := []struct {
		path               string
		canMatchDuplicates bool
		hasMultiEllipsis   bool
	}{
		{"$", false, false},
		{"$.a", false, false},
		{"$.*", false, false},
		{"$[*]", false, false},
		{"$[0 to 5]", false, false},
		{"$**.x", false, false},
		{"$**.*", false, false},
		{"$**[*]", false, false},
		{"$**[1]", false, false},
		{"$**[last-1]", false, false},
		{"$**[1 to 5]", false, false},
		{"$**[0 to last-1]", false, false},
		{"$**[last-2 to last-1]", false, false},
		{"$[0]**.x", false, false},
		{"$** **.x", false, false},
		{"$**.a**.b", true, true},
		{"$**[0]", true, false},
		{"$**[last]", true, false},
		{"$**[last-0]", true, false},
		{"$**[0 to 0]", true, false},
		{"$**[0 to 5]", true, false},
		{"$**[0 to last]", true, false},
		{"$**[last to last]", true, false},
		{"$**[last-3 to 2]", true, false},
		{"$.x**.a[0].b", true, false},
		{"$**.a**.b[0]", true, true},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			c, err := Compile(tc.path)
			require.NoError(t, err)
			assert.Equal(t, tc.canMatchDuplicates, c.canMatchDuplicates, "canMatchDuplicates for %s", tc.path)
			assert.Equal(t, tc.hasMultiEllipsis, c.hasMultiEllipsis, "hasMultiEllipsis for %s", tc.path)
		})
	}
}

func TestMultiEllipsisNoBacktrackingBlowup(t *testing.T) {
	var doc interface{} = 1
	for i := 0; i < 24; i++ {
		doc = map[string]interface{}{"a": doc}
	}

	// No-match case: without memoizing visited (location, legIdx) states, this triggers
	// tens of millions of eval calls.
	noMatchPath := "$" + strings.Repeat("**.a", 12) + ".missing"
	c := MustCompile(noMatchPath)
	res, err := c.Lookup(doc)
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err), "expected ErrKeyError, got %v", err)

	// Matching case: depths 12..24 each match once, in outer-to-inner order.
	matchPath := "$" + strings.Repeat("**.a", 12)
	cm := MustCompile(matchPath)
	res, err = cm.Lookup(doc)
	require.NoError(t, err)
	matches, ok := res.([]interface{})
	require.True(t, ok)
	assert.Len(t, matches, 13)
	// Innermost match should be the leaf value 1.
	assert.Equal(t, 1, matches[len(matches)-1])
}

func TestTerminalArrayWildcardAndRangeFastPath(t *testing.T) {
	// Mutating the returned slice from terminal [*] or [start to end] must not mutate the input.
	src := []interface{}{1, 2, 3, 4}
	res, err := JsonPathLookup(src, "$[*]")
	require.NoError(t, err)
	got := res.([]interface{})
	assert.Equal(t, []interface{}{1, 2, 3, 4}, got)
	got[0] = 99
	assert.Equal(t, 1, src[0])

	res, err = JsonPathLookup(src, "$[1 to 2]")
	require.NoError(t, err)
	got = res.([]interface{})
	assert.Equal(t, []interface{}{2, 3}, got)
	got[0] = 88
	assert.Equal(t, 2, src[1])

	// Typed Go slice terminal wildcard and range.
	typed := []int{10, 20, 30, 40}
	res, err = JsonPathLookup(typed, "$[*]")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{10, 20, 30, 40}, res)

	res, err = JsonPathLookup(typed, "$[1 to 3]")
	require.NoError(t, err)
	assert.Equal(t, []interface{}{20, 30, 40}, res)

	// Empty typed slice returns ErrKeyError.
	res, err = JsonPathLookup([]int{}, "$[*]")
	assert.Nil(t, res)
	assert.True(t, ErrKeyError.Is(err))
}

func BenchmarkJsonPathLookupCompiled(b *testing.B) {
	c, err := Compile("$.store.book[0].price")
	if err != nil {
		b.Fatalf("%v", err)
	}
	for n := 0; n < b.N; n++ {
		res, err := c.Lookup(json_data)
		if res_v, ok := res.(float64); !ok || res_v != 8.95 {
			b.Errorf("$.store.book[0].price should be 8.95")
		}
		if err != nil {
			b.Errorf("Unexpected error: %v", err)
		}
	}
}

func BenchmarkMultiEllipsisNoMatch(b *testing.B) {
	var doc interface{} = 1
	for i := 0; i < 24; i++ {
		doc = map[string]interface{}{"a": doc}
	}
	c := MustCompile("$" + strings.Repeat("**.a", 12) + ".missing")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := c.Lookup(doc)
		if !ErrKeyError.Is(err) {
			b.Fatalf("expected ErrKeyError, got %v", err)
		}
	}
}

func BenchmarkEllipsisNoDuplicatesLongKey(b *testing.B) {
	items := make([]interface{}, 1024)
	for i := range items {
		items[i] = map[string]interface{}{"x": i}
	}
	doc := map[string]interface{}{
		strings.Repeat("k", 4096): items,
	}
	c := MustCompile("$**.x")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := c.Lookup(doc)
		if err != nil {
			b.Fatalf("unexpected error: %v", err)
		}
		if len(res.([]interface{})) != 1024 {
			b.Fatalf("expected 1024 results, got %d", len(res.([]interface{})))
		}
	}
}

func BenchmarkLargeArrayLookups(b *testing.B) {
	arr := make([]interface{}, 4096)
	for i := range arr {
		arr[i] = map[string]interface{}{"x": i}
	}
	root := map[string]interface{}{"r": arr}

	cases := []struct {
		name string
		doc  interface{}
		path string
	}{
		{"scalar_index", root, "$.r[5].x"},
		{"root_wildcard", arr, "$[*]"},
		{"nested_wildcard", root, "$.r[*]"},
		{"root_range", arr, "$[0 to 4095]"},
		{"nested_range", root, "$.r[100 to 3999]"},
		{"wildcard_projection", arr, "$[*].x"},
	}

	for _, tc := range cases {
		c := MustCompile(tc.path)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := c.Lookup(tc.doc); err != nil {
					b.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}
}

func TestCanMatchMany(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{"$", false},
		{"$.a.b", false},
		{"$.a[0]", false},
		{"$.a[last-1]", false},
		{"$.*", true},
		{"$[*]", true},
		{"$.a[0 to 0]", true},
		{"$**.a", true},
	}
	for _, tc := range tests {
		c := MustCompile(tc.path)
		assert.Equal(t, tc.want, c.CanMatchMany(), tc.path)
	}
}

func TestLookupNoAutowrap(t *testing.T) {
	var objDoc interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"a": {"x": 1}, "arr": [10, 20]}`), &objDoc))

	// Array indices on non-arrays do not auto-wrap.
	for _, p := range []string{"$[0]", "$[last]", "$.a[0]", "$.a[last]", "$[0 to 0]", "$.a[0 to 1]"} {
		_, err := MustCompile(p).LookupNoAutowrap(objDoc)
		require.True(t, ErrKeyError.Is(err), "expected ErrKeyError for %s, got %v", p, err)
	}

	// Real arrays still match normally.
	got, err := MustCompile("$.arr[0]").LookupNoAutowrap(objDoc)
	require.NoError(t, err)
	assert.Equal(t, 10.0, got)

	got, err = MustCompile("$.arr[last]").LookupNoAutowrap(objDoc)
	require.NoError(t, err)
	assert.Equal(t, 20.0, got)

	got, err = MustCompile("$.arr[0 to 1]").LookupNoAutowrap(objDoc)
	require.NoError(t, err)
	assert.Equal(t, []interface{}{10.0, 20.0}, got)
}

func TestLookupWithPaths(t *testing.T) {
	var doc interface{}
	require.NoError(t, json.Unmarshal([]byte(`{
		"a": {"x": "foo", "a b": "space", "": "empty", "k\"q": "quote"},
		"b": [{"x": "bar"}, "baz"]
	}`), &doc))

	tests := []struct {
		name string
		path string
		want []Match
	}{
		{
			name: "root",
			path: "$",
			want: []Match{{Path: "$", Value: doc}},
		},
		{
			name: "ellipsis concrete paths",
			path: "$**.x",
			want: []Match{
				{Path: "$.a.x", Value: "foo"},
				{Path: "$.b[0].x", Value: "bar"},
			},
		},
		{
			name: "array wildcard concrete paths",
			path: "$.b[*]",
			want: []Match{
				{Path: "$.b[0]", Value: map[string]interface{}{"x": "bar"}},
				{Path: "$.b[1]", Value: "baz"},
			},
		},
		{
			name: "quoted and escaped keys",
			path: "$.a.*",
			want: []Match{
				{Path: `$.a.""`, Value: "empty"},
				{Path: `$.a.x`, Value: "foo"},
				{Path: `$.a."a b"`, Value: "space"},
				{Path: `$.a."k\"q"`, Value: "quote"},
			},
		},
		{
			name: "last index resolves concrete index",
			path: "$.b[last]",
			want: []Match{{Path: "$.b[1]", Value: "baz"}},
		},
		{
			name: "autowrap preserves real location path",
			path: "$.a.x[0]",
			want: []Match{{Path: "$.a.x", Value: "foo"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MustCompile(tc.path).LookupWithPaths(doc)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	_, err := MustCompile("$.missing").LookupWithPaths(doc)
	require.True(t, ErrKeyError.Is(err))
}
