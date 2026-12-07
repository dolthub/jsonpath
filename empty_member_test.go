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

func TestEmptyQuotedMemberName(t *testing.T) {
	var document interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"": 4, "a": 5, "b": {"": [6, 7]}, "c": {"": {"d": 8}}}`), &document))
	for _, tt := range []struct {
		path     string
		expected interface{}
	}{
		{`$.""`, 4.0},
		{`$."a"`, 5.0},
		{`$.b.""`, []interface{}{6.0, 7.0}},
		{`$.b.""[1]`, 7.0},
		{`$.c."".d`, 8.0},
	} {
		t.Run(tt.path, func(t *testing.T) {
			value, err := JsonPathLookup(document, tt.path)
			require.NoError(t, err)
			assert.Equal(t, tt.expected, value)
		})
	}

	value, err := JsonPathLookup(map[string]interface{}{"a": 5.0}, `$.""`)
	assert.Nil(t, value)
	assert.True(t, ErrKeyError.Is(err), "expected no match, got %v", err)
}
