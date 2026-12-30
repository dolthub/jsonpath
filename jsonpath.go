// Copyright 2015, 2021, 2026; oliver, DoltHub Authors
//
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file or at
// https://opensource.org/licenses/MIT.

package jsonpath

import (
	"encoding/binary"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	errKind "gopkg.in/src-d/go-errors.v1"
)

// ErrKeyError is returned when a valid JSON path matches no values in the document.
var ErrKeyError = errKind.NewKind("key error: %s not found in object")

// JsonPathLookup compiles jpath according to MySQL's JSON path specification
// and evaluates it against obj.
func JsonPathLookup(obj interface{}, jpath string) (interface{}, error) {
	c, err := Compile(jpath)
	if err != nil {
		return nil, err
	}
	return c.Lookup(obj)
}

type legKind uint8

const (
	legMember         legKind = iota // .key or ."key"
	legMemberWildcard                // .*
	legArrayIndex                    // [N], [last], or [last-N]
	legArrayWildcard                 // [*]
	legArrayRange                    // [start to end]
	legEllipsis                      // **
)

// arrayIndex represents an index into an array. |fromEnd| indicates offsets like [last-1],
// which count from the end.
type arrayIndex struct {
	offset  uint32
	fromEnd bool
}

// pathLeg is a single component of a JSON path
type pathLeg struct {
	kind  legKind
	key   string
	start arrayIndex
	end   arrayIndex
}

// isAutowrap reports whether this leg can match a non-array value by
// auto-wrapping it as a single-element array (matching MySQL's Json_path_leg::is_autowrap).
func (l pathLeg) isAutowrap() bool {
	switch l.kind {
	case legArrayIndex:
		return l.start.offset == 0
	case legArrayRange:
		_, _, ok := resolveArrayRange(1, l.start, l.end)
		return ok
	default:
		return false
	}
}

// Compiled represents a parsed MySQL JSON path expression.
type Compiled struct {
	path               string
	legs               []pathLeg
	canMatchMany       bool
	canMatchDuplicates bool
	hasMultiEllipsis   bool
	firstEllipsisIdx   int
}

// MustCompile compiles jpath and panics if it is not a valid MySQL JSON path.
func MustCompile(jpath string) *Compiled {
	c, err := Compile(jpath)
	if err != nil {
		panic(err)
	}
	return c
}

// Compile parses a MySQL JSON path expression.
//
// Grammar (MySQL 8.0 / 8.4):
//
//	pathExpression := ws? '$' (ws? pathLeg)* ws?
//	pathLeg        := member | arrayLocation | doubleAsterisk
//	member         := '.' ws? ( keyName | '*' )
//	arrayLocation  := '[' ws? ( '*' | arrayIndex ( ws+ 'to' ws+ arrayIndex )? ) ws? ']'
//	arrayIndex     := nonNegativeInteger | 'last' ( ws? '-' ws? nonNegativeInteger )?
//	keyName        := ECMAScriptIdentifier | doubleQuotedJSONString
//	doubleAsterisk := '**'
func Compile(jpath string) (*Compiled, error) {
	p := parser{src: jpath}
	return p.parse()
}

// String returns a human-readable description of the compiled path.
func (c *Compiled) String() string {
	return fmt.Sprintf("Compiled lookup: %s", c.path)
}

// Match pairs a concrete MySQL JSON path with the value matched at that location.
type Match struct {
	Path  string
	Value interface{}
}

// CanMatchMany reports whether the compiled path contains a wildcard, array
// range, or ellipsis and can therefore match multiple document locations.
func (c *Compiled) CanMatchMany() bool {
	return c.canMatchMany
}

// Lookup evaluates the compiled MySQL JSON path against obj.
//
// If the path matches no values in obj, Lookup returns nil and an ErrKeyError.
// If the path cannot match multiple values (it contains no wildcards, ranges,
// or ellipsis), Lookup returns the single matched value directly.
// If the path can match multiple values (it contains .*, [*], [M to N], or **),
// Lookup returns all matched values in a []interface{}.
func (c *Compiled) Lookup(obj interface{}) (interface{}, error) {
	if !c.canMatchMany {
		return c.lookupSingle(obj, true)
	}
	return c.lookupMulti(obj, true)
}

// LookupNoAutowrap evaluates the compiled MySQL JSON path against obj without
// auto-wrapping non-array values as single-element arrays for array index or
// range legs (matching MySQL's JSON_KEYS behavior).
func (c *Compiled) LookupNoAutowrap(obj interface{}) (interface{}, error) {
	if !c.canMatchMany {
		return c.lookupSingle(obj, false)
	}
	return c.lookupMulti(obj, false)
}

// LookupWithPaths evaluates the compiled MySQL JSON path against obj and
// returns each matched value together with its concrete MySQL JSON path.
// If the path matches no values in obj, it returns nil and an ErrKeyError.
func (c *Compiled) LookupWithPaths(obj interface{}) ([]Match, error) {
	st := evalState{
		legs:               c.legs,
		canMatchDuplicates: c.canMatchDuplicates,
		hasMultiEllipsis:   c.hasMultiEllipsis,
		firstEllipsisIdx:   c.firstEllipsisIdx,
		trackLoc:           true,
		recordPaths:        true,
	}
	st.eval(obj, 0)
	if len(st.matches) == 0 {
		return nil, ErrKeyError.New(c.path)
	}
	return st.matches, nil
}

func (c *Compiled) lookupSingle(obj interface{}, autowrap bool) (interface{}, error) {
	cur := obj
	for _, leg := range c.legs {
		switch leg.kind {
		case legMember:
			val, ok := lookupMember(cur, leg.key)
			if !ok {
				return nil, ErrKeyError.New(leg.key)
			}
			cur = val
		case legArrayIndex:
			val, ok := lookupArrayIndex(cur, leg.start, autowrap)
			if !ok {
				return nil, ErrKeyError.New(c.path)
			}
			cur = val
		default:
			return nil, fmt.Errorf("unsupported jsonpath leg kind: %d", leg.kind)
		}
	}
	return cur, nil
}

// evalState holds the current state machine while a lookup is running.
// locBuf is used when trackLoc is true, and holds a compact representation of
// the current location in the document, used in seen (for final deduplication),
// visited (for memoizing intermediate multi-ellipsis states), and path formatting.
type evalState struct {
	legs               []pathLeg
	canMatchDuplicates bool
	hasMultiEllipsis   bool
	firstEllipsisIdx   int
	noAutowrap         bool
	trackLoc           bool
	recordPaths        bool
	results            []interface{}
	matches            []Match
	seen               map[string]struct{}
	visited            []map[string]struct{}
	locBuf             []byte
}

func (c *Compiled) lookupMulti(obj interface{}, autowrap bool) (interface{}, error) {
	st := evalState{
		legs:               c.legs,
		canMatchDuplicates: c.canMatchDuplicates,
		hasMultiEllipsis:   c.hasMultiEllipsis,
		firstEllipsisIdx:   c.firstEllipsisIdx,
		noAutowrap:         !autowrap,
		trackLoc:           c.canMatchDuplicates,
	}
	st.eval(obj, 0)
	if len(st.results) == 0 {
		return nil, ErrKeyError.New(c.path)
	}
	return st.results, nil
}

// These bytes can never appear in valid UTF-8, so it is safe to use them as a tag to mark the beginning
// of a new leg in locBuf, and to disambiguate string keys and array indices.
const (
	locTagMember byte = 0xFF
	locTagArray  byte = 0xFE
)

// pushMemberLoc appends a member key to locBuf and returns the original length so it can be popped later.
func (st *evalState) pushMemberLoc(key string) int {
	mark := len(st.locBuf)
	if st.trackLoc {
		st.locBuf = append(st.locBuf, locTagMember)
		st.locBuf = append(st.locBuf, key...)
	}
	return mark
}

// pushArrayLoc appends an array index to locBuf and returns the original length so it can be popped later.
func (st *evalState) pushArrayLoc(idx int) int {
	mark := len(st.locBuf)
	if st.trackLoc {
		st.locBuf = append(st.locBuf, locTagArray)
		st.locBuf = binary.AppendUvarint(st.locBuf, uint64(idx))
	}
	return mark
}

// popLoc undoes a push by truncating locBuf to a previous offset.
func (st *evalState) popLoc(mark int) {
	if st.trackLoc {
		st.locBuf = st.locBuf[:mark]
	}
}

func (st *evalState) recordMatch(val interface{}) {
	if st.canMatchDuplicates {
		if st.seen == nil {
			st.seen = make(map[string]struct{})
		}
		if _, dup := st.seen[string(st.locBuf)]; dup {
			return
		}
		st.seen[string(st.locBuf)] = struct{}{}
	}
	if st.recordPaths {
		st.matches = append(st.matches, Match{
			Path:  formatLocPath(st.locBuf),
			Value: val,
		})
		return
	}
	st.results = append(st.results, val)
}

func formatLocPath(locBuf []byte) string {
	var sb strings.Builder
	sb.WriteByte('$')
	for i := 0; i < len(locBuf); {
		switch locBuf[i] {
		case locTagMember:
			i++
			start := i
			for i < len(locBuf) && locBuf[i] != locTagMember && locBuf[i] != locTagArray {
				i++
			}
			key := string(locBuf[start:i])
			sb.WriteByte('.')
			if isECMAScriptIdentifier(key) {
				sb.WriteString(key)
			} else {
				writeQuotedJSONKey(&sb, key)
			}
		case locTagArray:
			i++
			idx, n := binary.Uvarint(locBuf[i:])
			i += n
			sb.WriteByte('[')
			sb.WriteString(strconv.FormatUint(idx, 10))
			sb.WriteByte(']')
		}
	}
	return sb.String()
}

func writeQuotedJSONKey(sb *strings.Builder, key string) {
	sb.WriteByte('"')
	for i := 0; i < len(key); i++ {
		c := key[i]
		switch c {
		case '"', '\\':
			sb.WriteByte('\\')
			sb.WriteByte(c)
		case '\b':
			sb.WriteString(`\b`)
		case '\f':
			sb.WriteString(`\f`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			if c < 0x20 {
				fmt.Fprintf(sb, `\u%04x`, c)
			} else {
				sb.WriteByte(c)
			}
		}
	}
	sb.WriteByte('"')
}

func (st *evalState) eval(cur interface{}, legIdx int) {
	if legIdx == len(st.legs) {
		st.recordMatch(cur)
		return
	}

	leg := st.legs[legIdx]
	nextIdx := legIdx + 1

	switch leg.kind {
	case legMember:
		val, ok := lookupMember(cur, leg.key)
		if !ok {
			return
		}
		mark := st.pushMemberLoc(leg.key)
		st.eval(val, nextIdx)
		st.popLoc(mark)

	case legMemberWildcard:
		st.forEachMember(cur, func(key string, val interface{}) {
			mark := st.pushMemberLoc(key)
			st.eval(val, nextIdx)
			st.popLoc(mark)
		})

	case legArrayIndex:
		if s, ok := cur.([]interface{}); ok {
			pos, ok := resolveArrayIndex(len(s), leg.start)
			if !ok {
				return
			}
			mark := st.pushArrayLoc(pos)
			st.eval(s[pos], nextIdx)
			st.popLoc(mark)
			return
		}
		if rv, ok := reflectSliceOrArray(cur); ok {
			pos, ok := resolveArrayIndex(rv.Len(), leg.start)
			if !ok {
				return
			}
			mark := st.pushArrayLoc(pos)
			st.eval(rv.Index(pos).Interface(), nextIdx)
			st.popLoc(mark)
			return
		}
		// Non-array auto-wraps as a single-element array: [0] and [last]/[last-0] match cur itself.
		if !st.noAutowrap && leg.start.offset == 0 {
			st.eval(cur, nextIdx)
		}

	case legArrayWildcard:
		// Per MySQL spec (WL#9831), [*] does NOT auto-wrap non-arrays.
		if s, ok := cur.([]interface{}); ok {
			if nextIdx == len(st.legs) && !st.trackLoc {
				st.results = append(st.results, s...)
				return
			}
			for i, elem := range s {
				mark := st.pushArrayLoc(i)
				st.eval(elem, nextIdx)
				st.popLoc(mark)
			}
			return
		}
		if rv, ok := reflectSliceOrArray(cur); ok {
			n := rv.Len()
			if nextIdx == len(st.legs) && !st.trackLoc {
				if n > 0 {
					st.results = slices.Grow(st.results, n)
					for i := 0; i < n; i++ {
						st.results = append(st.results, rv.Index(i).Interface())
					}
				}
				return
			}
			for i := 0; i < n; i++ {
				mark := st.pushArrayLoc(i)
				st.eval(rv.Index(i).Interface(), nextIdx)
				st.popLoc(mark)
			}
		}

	case legArrayRange:
		if s, ok := cur.([]interface{}); ok {
			start, end, ok := resolveArrayRange(len(s), leg.start, leg.end)
			if !ok {
				return
			}
			if nextIdx == len(st.legs) && !st.trackLoc {
				st.results = append(st.results, s[start:end+1]...)
				return
			}
			for i := start; i <= end; i++ {
				mark := st.pushArrayLoc(i)
				st.eval(s[i], nextIdx)
				st.popLoc(mark)
			}
			return
		}
		if rv, ok := reflectSliceOrArray(cur); ok {
			start, end, ok := resolveArrayRange(rv.Len(), leg.start, leg.end)
			if !ok {
				return
			}
			if nextIdx == len(st.legs) && !st.trackLoc {
				st.results = slices.Grow(st.results, end-start+1)
				for i := start; i <= end; i++ {
					st.results = append(st.results, rv.Index(i).Interface())
				}
				return
			}
			for i := start; i <= end; i++ {
				mark := st.pushArrayLoc(i)
				st.eval(rv.Index(i).Interface(), nextIdx)
				st.popLoc(mark)
			}
			return
		}
		// Non-array auto-wraps as a single-element array (length 1).
		if !st.noAutowrap {
			if _, _, ok := resolveArrayRange(1, leg.start, leg.end); ok {
				st.eval(cur, nextIdx)
			}
		}

	case legEllipsis:
		if st.hasMultiEllipsis && legIdx > st.firstEllipsisIdx {
			// Each leg has its own cache of visited locations.
			// This ensures that we only walk each combination of (legIdx, locBuf) once,
			// which prevents exponential time-complexity for paths with multiple '**'
			if st.visited == nil {
				st.visited = make([]map[string]struct{}, len(st.legs))
			}
			seenAtLeg := st.visited[legIdx]
			if seenAtLeg == nil {
				seenAtLeg = make(map[string]struct{})
				st.visited[legIdx] = seenAtLeg
			}
			if _, ok := seenAtLeg[string(st.locBuf)]; ok {
				return
			}
			seenAtLeg[string(st.locBuf)] = struct{}{}
		}
		// First try matching zero intermediate legs at the current node.
		st.eval(cur, nextIdx)
		// Then recursively descend into every child member or array element.
		if m, ok := cur.(map[string]interface{}); ok {
			forEachSortedMapMember(m, func(key string, val interface{}) {
				mark := st.pushMemberLoc(key)
				st.eval(val, legIdx)
				st.popLoc(mark)
			})
			return
		}
		if s, ok := cur.([]interface{}); ok {
			for i, elem := range s {
				mark := st.pushArrayLoc(i)
				st.eval(elem, legIdx)
				st.popLoc(mark)
			}
			return
		}
		if cur == nil || isCommonScalar(cur) {
			return
		}
		rv := reflect.ValueOf(cur)
		switch rv.Kind() {
		case reflect.Map:
			if rv.Type().Key().Kind() == reflect.String {
				forEachSortedReflectMapMember(rv, func(key string, val interface{}) {
					mark := st.pushMemberLoc(key)
					st.eval(val, legIdx)
					st.popLoc(mark)
				})
			}
		case reflect.Slice, reflect.Array:
			n := rv.Len()
			for i := 0; i < n; i++ {
				mark := st.pushArrayLoc(i)
				st.eval(rv.Index(i).Interface(), legIdx)
				st.popLoc(mark)
			}
		}
	}
}

// forEachMember calls a provided function for each member of a map or struct, in sorted order by key.
func (st *evalState) forEachMember(cur interface{}, fn func(key string, val interface{})) {
	if m, ok := cur.(map[string]interface{}); ok {
		forEachSortedMapMember(m, fn)
		return
	}
	if cur == nil || isCommonScalar(cur) {
		return
	}
	if _, ok := cur.([]interface{}); ok {
		return
	}
	rv := reflect.ValueOf(cur)
	if rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
		forEachSortedReflectMapMember(rv, fn)
	}
}

func lookupMember(cur interface{}, key string) (interface{}, bool) {
	if m, ok := cur.(map[string]interface{}); ok {
		val, exists := m[key]
		return val, exists
	}
	if cur == nil || isCommonScalar(cur) {
		return nil, false
	}
	if _, ok := cur.([]interface{}); ok {
		return nil, false
	}
	rv := reflect.ValueOf(cur)
	if rv.Kind() == reflect.Map && rv.Type().Key().Kind() == reflect.String {
		mv := rv.MapIndex(reflect.ValueOf(key).Convert(rv.Type().Key()))
		if !mv.IsValid() {
			return nil, false
		}
		return mv.Interface(), true
	}
	return nil, false
}

func lookupArrayIndex(cur interface{}, idx arrayIndex, autowrap bool) (interface{}, bool) {
	if s, ok := cur.([]interface{}); ok {
		pos, ok := resolveArrayIndex(len(s), idx)
		if !ok {
			return nil, false
		}
		return s[pos], true
	}
	if rv, ok := reflectSliceOrArray(cur); ok {
		pos, ok := resolveArrayIndex(rv.Len(), idx)
		if !ok {
			return nil, false
		}
		return rv.Index(pos).Interface(), true
	}
	// Non-array auto-wraps as a single-element array: [0] and [last]/[last-0] match cur.
	if autowrap && idx.offset == 0 {
		return cur, true
	}
	return nil, false
}

// reflectSliceOrArray returns the input value as a |reflect.Value| only if it's a slice or array.
func reflectSliceOrArray(cur interface{}) (reflect.Value, bool) {
	if cur == nil || isCommonScalar(cur) {
		return reflect.Value{}, false
	}
	if _, ok := cur.(map[string]interface{}); ok {
		return reflect.Value{}, false
	}
	rv := reflect.ValueOf(cur)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		return rv, true
	}
	return reflect.Value{}, false
}

func isCommonScalar(v interface{}) bool {
	switch v.(type) {
	case string, bool, float64, float32, int, int64, int32, int16, int8, uint, uint64, uint32, uint16, uint8:
		return true
	default:
		return false
	}
}

// resolveArrayRange computes the actual index from an |arrayIndex| for an array of a given length.
func resolveArrayIndex(length int, idx arrayIndex) (int, bool) {
	if length <= 0 {
		return 0, false
	}
	if idx.fromEnd {
		if uint64(idx.offset) >= uint64(length) {
			return 0, false
		}
		return length - 1 - int(idx.offset), true
	}
	if uint64(idx.offset) >= uint64(length) {
		return 0, false
	}
	return int(idx.offset), true
}

// resolveArrayRange computes the actual start and end indices from a pair of |arrayIndex| for an array of a given length.
func resolveArrayRange(length int, start, end arrayIndex) (int, int, bool) {
	if length <= 0 {
		return 0, 0, false
	}
	var s, e int64
	if start.fromEnd {
		s = int64(length) - 1 - int64(start.offset)
	} else {
		s = int64(start.offset)
	}
	if end.fromEnd {
		e = int64(length) - 1 - int64(end.offset)
	} else {
		e = int64(end.offset)
	}
	if s < 0 {
		s = 0
	}
	if e >= int64(length) {
		e = int64(length) - 1
	}
	if s > e {
		return 0, 0, false
	}
	return int(s), int(e), true
}

// compareKeysMySQL compares two keys according to how MySQL compares keys.
func compareKeysMySQL(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// forEachSortedMapMember calls a provided function for every key in a map, in MySQL sorted order.
// It assumes that the map is a map[string]interface{}, which it usually is.
func forEachSortedMapMember(m map[string]interface{}, fn func(key string, val interface{})) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, compareKeysMySQL)
	for _, k := range keys {
		fn(k, m[k])
	}
}

// forEachSortedReflectMapMember calls a provided function for every key in a map, in MySQL sorted order.
// Because it uses reflection, it is slower than forEachSortedMapMember but works on all map types.
func forEachSortedReflectMapMember(rv reflect.Value, fn func(key string, val interface{})) {
	n := rv.Len()
	if n == 0 {
		return
	}
	mapKeys := rv.MapKeys()
	slices.SortFunc(mapKeys, func(a, b reflect.Value) int {
		return compareKeysMySQL(a.String(), b.String())
	})
	for _, kv := range mapKeys {
		fn(kv.String(), rv.MapIndex(kv).Interface())
	}
}

// parser parses a MySQL JSON path expression and stores the intermediate state.
type parser struct {
	src string
	pos int
}

func (p *parser) parse() (*Compiled, error) {
	p.skipWhitespace()
	if p.pos >= len(p.src) {
		return nil, fmt.Errorf("Invalid JSON path expression. Empty path")
	}
	if p.src[p.pos] != '$' {
		return nil, fmt.Errorf("Invalid JSON path expression. Path must start with '$', but received: '%s'", p.src)
	}
	p.pos++

	compiled := &Compiled{path: p.src}

	for {
		p.skipWhitespace()
		if p.pos >= len(p.src) {
			break
		}

		switch p.src[p.pos] {
		case '.':
			leg, err := p.parseMemberLeg()
			if err != nil {
				return nil, err
			}
			if leg.kind == legMemberWildcard {
				compiled.canMatchMany = true
			}
			compiled.legs = append(compiled.legs, leg)

		case '[':
			leg, err := p.parseArrayLeg()
			if err != nil {
				return nil, err
			}
			if leg.kind == legArrayWildcard || leg.kind == legArrayRange {
				compiled.canMatchMany = true
			}
			compiled.legs = append(compiled.legs, leg)

		case '*':
			if err := p.parseEllipsisLeg(); err != nil {
				return nil, err
			}
			compiled.canMatchMany = true
			// Collapse consecutive ** legs into one to avoid redundant traversal.
			if len(compiled.legs) == 0 || compiled.legs[len(compiled.legs)-1].kind != legEllipsis {
				compiled.legs = append(compiled.legs, pathLeg{kind: legEllipsis})
			}

		default:
			return nil, fmt.Errorf("Invalid JSON path expression. Unexpected character '%c' at character %d of %s", p.src[p.pos], p.pos, p.src)
		}
	}

	if len(compiled.legs) > 0 && compiled.legs[len(compiled.legs)-1].kind == legEllipsis {
		return nil, fmt.Errorf("Invalid JSON path expression. Path may not end with '**' in %s", p.src)
	}

	// Determine whether the path can match the same document location more than once,
	// matching MySQL's path_gives_duplicates(): duplicate elimination is only needed when
	// an ellipsis is followed by another ellipsis or an auto-wrapping leg.
	firstEllipsis := -1
	for i, leg := range compiled.legs {
		if leg.kind == legEllipsis {
			if firstEllipsis < 0 {
				firstEllipsis = i
			} else {
				compiled.hasMultiEllipsis = true
				compiled.canMatchDuplicates = true
			}
		} else if firstEllipsis >= 0 && leg.isAutowrap() {
			compiled.canMatchDuplicates = true
		}
	}
	compiled.firstEllipsisIdx = firstEllipsis

	return compiled, nil
}

func (p *parser) parseMemberLeg() (pathLeg, error) {
	p.pos++ // consume '.'
	p.skipWhitespace()
	if p.pos >= len(p.src) {
		return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Expected field name after '.' at character %d of %s", p.pos, p.src)
	}

	if p.src[p.pos] == '*' {
		p.pos++
		// Reject .** and .*** (MySQL forbids *** and a single * after .*).
		if p.pos < len(p.src) && p.src[p.pos] == '*' {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Unexpected '*' at character %d of %s", p.pos, p.src)
		}
		return pathLeg{kind: legMemberWildcard}, nil
	}

	if p.src[p.pos] == '"' {
		key, err := p.parseQuotedKey()
		if err != nil {
			return pathLeg{}, err
		}
		return pathLeg{kind: legMember, key: key}, nil
	}

	key, err := p.parseUnquotedKey()
	if err != nil {
		return pathLeg{}, err
	}
	return pathLeg{kind: legMember, key: key}, nil
}

func (p *parser) parseQuotedKey() (string, error) {
	openPos := p.pos
	p.pos++ // consume opening '"'

	start := p.pos
	hasEscape := false
	for p.pos < len(p.src) {
		b := p.src[p.pos]
		if b == '"' {
			raw := p.src[start:p.pos]
			p.pos++ // consume closing '"'
			if !hasEscape {
				if !utf8.ValidString(raw) {
					return "", fmt.Errorf("Invalid JSON path expression. Invalid UTF-8 in quoted member name at character %d of %s", openPos, p.src)
				}
				return raw, nil
			}
			return p.decodeJSONString(raw, start)
		}
		if b == '\\' {
			hasEscape = true
			p.pos += 2
			continue
		}
		if b < 0x20 {
			return "", fmt.Errorf("Invalid JSON path expression. Unescaped control character in quoted member name at character %d of %s", p.pos, p.src)
		}
		p.pos++
	}

	return "", fmt.Errorf("Invalid JSON path expression. Unterminated quoted member name at character %d of %s", openPos, p.src)
}

// decodeJSONString validates UTF-8 and decodes RFC 8259 JSON string escape sequences in raw
// (the contents of a quoted or unquoted member name, without surrounding quotes).
func (p *parser) decodeJSONString(raw string, basePos int) (string, error) {
	var sb strings.Builder
	sb.Grow(len(raw))

	for i := 0; i < len(raw); {
		b := raw[i]
		if b == '"' {
			return "", fmt.Errorf("Invalid JSON path expression. Unexpected '\"' in member name at character %d of %s", basePos+i, p.src)
		}
		if b < 0x20 {
			return "", fmt.Errorf("Invalid JSON path expression. Unescaped control character in member name at character %d of %s", basePos+i, p.src)
		}
		if b == '\\' {
			i++
			if i >= len(raw) {
				return "", fmt.Errorf("Invalid JSON path expression. Unterminated escape sequence at character %d of %s", basePos+i, p.src)
			}
			switch raw[i] {
			case '"', '\\', '/':
				sb.WriteByte(raw[i])
				i++
			case 'b':
				sb.WriteByte('\b')
				i++
			case 'f':
				sb.WriteByte('\f')
				i++
			case 'n':
				sb.WriteByte('\n')
				i++
			case 'r':
				sb.WriteByte('\r')
				i++
			case 't':
				sb.WriteByte('\t')
				i++
			case 'u':
				i++
				r1, err := p.parseHex4(raw, i, basePos)
				if err != nil {
					return "", err
				}
				i += 4
				if utf16.IsSurrogate(r1) {
					if r1 < 0xD800 || r1 > 0xDBFF {
						return "", fmt.Errorf("Invalid JSON path expression. Invalid unicode surrogate at character %d of %s", basePos+i, p.src)
					}
					if i+2 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
						return "", fmt.Errorf("Invalid JSON path expression. Missing low surrogate at character %d of %s", basePos+i, p.src)
					}
					i += 2
					r2, err := p.parseHex4(raw, i, basePos)
					if err != nil {
						return "", err
					}
					i += 4
					if r2 < 0xDC00 || r2 > 0xDFFF {
						return "", fmt.Errorf("Invalid JSON path expression. Invalid low surrogate at character %d of %s", basePos+i, p.src)
					}
					sb.WriteRune(utf16.DecodeRune(r1, r2))
				} else {
					sb.WriteRune(r1)
				}
			default:
				return "", fmt.Errorf("Invalid JSON path expression. Invalid escape sequence '\\%c' at character %d of %s", raw[i], basePos+i, p.src)
			}
			continue
		}
		if b < 0x80 {
			sb.WriteByte(b)
			i++
		} else {
			r, size := utf8.DecodeRuneInString(raw[i:])
			if r == utf8.RuneError && size == 1 {
				return "", fmt.Errorf("Invalid JSON path expression. Invalid UTF-8 at character %d of %s", basePos+i, p.src)
			}
			sb.WriteRune(r)
			i += size
		}
	}

	return sb.String(), nil
}

func (p *parser) parseHex4(raw string, offset, basePos int) (rune, error) {
	if offset+4 > len(raw) {
		return 0, fmt.Errorf("Invalid JSON path expression. Incomplete unicode escape at character %d of %s", basePos+offset, p.src)
	}
	var val rune
	for i := 0; i < 4; i++ {
		c := raw[offset+i]
		var d rune
		switch {
		case '0' <= c && c <= '9':
			d = rune(c - '0')
		case 'a' <= c && c <= 'f':
			d = rune(c-'a') + 10
		case 'A' <= c && c <= 'F':
			d = rune(c-'A') + 10
		default:
			return 0, fmt.Errorf("Invalid JSON path expression. Invalid hex digit '%c' at character %d of %s", c, basePos+offset+i, p.src)
		}
		val = (val << 4) | d
	}
	return val, nil
}

func (p *parser) parseUnquotedKey() (string, error) {
	start := p.pos
	hasEscape := false
	for p.pos < len(p.src) {
		b := p.src[p.pos]
		if isASCIIWhitespace(b) || b == '[' || b == '.' || b == '*' {
			break
		}
		if b == '\\' {
			hasEscape = true
		}
		p.pos++
	}
	if p.pos == start {
		return "", fmt.Errorf("Invalid JSON path expression. Expected field name after '.' at character %d of %s", start, p.src)
	}

	key := p.src[start:p.pos]
	if hasEscape {
		var err error
		key, err = p.decodeJSONString(key, start)
		if err != nil {
			return "", err
		}
	}

	if !isECMAScriptIdentifier(key) {
		return "", fmt.Errorf("Invalid JSON path expression. Invalid member name at character %d of %s", start, p.src)
	}
	return key, nil
}

func (p *parser) parseArrayLeg() (pathLeg, error) {
	p.pos++ // consume '['
	p.skipWhitespace()
	if p.pos >= len(p.src) {
		return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
	}

	if p.src[p.pos] == '*' {
		p.pos++
		p.skipWhitespace()
		if p.pos >= len(p.src) {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
		}
		if p.src[p.pos] != ']' {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Expected ']' at character %d of %s", p.pos, p.src)
		}
		p.pos++
		return pathLeg{kind: legArrayWildcard}, nil
	}

	startIdx, err := p.parseArrayIndex()
	if err != nil {
		return pathLeg{}, err
	}

	wsStart := p.pos
	p.skipWhitespace()
	if p.pos >= len(p.src) {
		return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
	}

	if p.src[p.pos] == ']' {
		p.pos++
		return pathLeg{kind: legArrayIndex, start: startIdx}, nil
	}

	if p.pos > wsStart && strings.HasPrefix(p.src[p.pos:], "to") {
		p.pos += 2
		afterTo := p.pos
		p.skipWhitespace()
		if p.pos == afterTo {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Expected whitespace after 'to' at character %d of %s", p.pos, p.src)
		}
		if p.pos >= len(p.src) {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
		}

		endIdx, err := p.parseArrayIndex()
		if err != nil {
			return pathLeg{}, err
		}

		p.skipWhitespace()
		if p.pos >= len(p.src) {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
		}
		if p.src[p.pos] != ']' {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Expected ']' at character %d of %s", p.pos, p.src)
		}
		p.pos++

		// Per MySQL WL#9831 F-4: reject ranges whose start is statically after end.
		if !startIdx.fromEnd && !endIdx.fromEnd && startIdx.offset > endIdx.offset {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Range start cannot be greater than range end in %s", p.src)
		}
		if startIdx.fromEnd && endIdx.fromEnd && startIdx.offset < endIdx.offset {
			return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Range start cannot be greater than range end in %s", p.src)
		}

		return pathLeg{kind: legArrayRange, start: startIdx, end: endIdx}, nil
	}

	return pathLeg{}, fmt.Errorf("Invalid JSON path expression. Expected ']' at character %d of %s", p.pos, p.src)
}

func (p *parser) parseArrayIndex() (arrayIndex, error) {
	if p.pos >= len(p.src) {
		return arrayIndex{}, fmt.Errorf("Invalid JSON path expression. Missing ']'")
	}

	if strings.HasPrefix(p.src[p.pos:], "last") {
		endOfLast := p.pos + 4
		if endOfLast == len(p.src) || !isASCIIIdentPart(p.src[endOfLast]) {
			p.pos = endOfLast
			p.skipWhitespace()
			if p.pos < len(p.src) && p.src[p.pos] == '-' {
				p.pos++
				p.skipWhitespace()
				offset, err := p.parseUint32()
				if err != nil {
					return arrayIndex{}, err
				}
				return arrayIndex{offset: offset, fromEnd: true}, nil
			}
			p.pos = endOfLast
			return arrayIndex{offset: 0, fromEnd: true}, nil
		}
	}

	offset, err := p.parseUint32()
	if err != nil {
		return arrayIndex{}, err
	}
	return arrayIndex{offset: offset, fromEnd: false}, nil
}

func (p *parser) parseUint32() (uint32, error) {
	if p.pos >= len(p.src) {
		return 0, fmt.Errorf("Invalid JSON path expression. Missing ']'")
	}
	if p.src[p.pos] < '0' || p.src[p.pos] > '9' {
		return 0, fmt.Errorf("Invalid JSON path expression. Expected non-negative integer at character %d of %s", p.pos, p.src)
	}
	var val uint64
	start := p.pos
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		val = val*10 + uint64(p.src[p.pos]-'0')
		if val > math.MaxUint32 {
			return 0, fmt.Errorf("Invalid JSON path expression. Array index out of range at character %d of %s", start, p.src)
		}
		p.pos++
	}
	return uint32(val), nil
}

func (p *parser) parseEllipsisLeg() error {
	if p.pos+1 >= len(p.src) || p.src[p.pos+1] != '*' {
		return fmt.Errorf("Invalid JSON path expression. Expected '**' at character %d of %s", p.pos, p.src)
	}
	p.pos += 2
	if p.pos < len(p.src) && p.src[p.pos] == '*' {
		return fmt.Errorf("Invalid JSON path expression. '***' is not allowed at character %d of %s", p.pos, p.src)
	}
	return nil
}

func (p *parser) skipWhitespace() {
	for p.pos < len(p.src) && isASCIIWhitespace(p.src[p.pos]) {
		p.pos++
	}
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

// isECMAScriptIdentifier reports whether name is a valid ECMAScript 5.1 IdentifierName
// (after Unicode escape sequences have been decoded), matching MySQL's is_ecmascript_identifier.
func isECMAScriptIdentifier(name string) bool {
	if len(name) == 0 {
		return false
	}
	for i := 0; i < len(name); {
		b := name[i]
		if b < 0x80 {
			if i == 0 {
				if !isASCIIIdentStart(b) {
					return false
				}
			} else if !isASCIIIdentPart(b) {
				return false
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(name[i:])
		if r == utf8.RuneError && size == 1 {
			return false
		}
		if i == 0 {
			if !isECMAScriptIdentStart(r) {
				return false
			}
		} else if !isECMAScriptIdentPart(r) {
			return false
		}
		i += size
	}
	return true
}

func isASCIIIdentStart(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || b == '_' || b == '$'
}

func isASCIIIdentPart(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || ('0' <= b && b <= '9') || b == '_' || b == '$'
}

func isECMAScriptIdentStart(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.Nl, r)
}

func isECMAScriptIdentPart(r rune) bool {
	return unicode.IsLetter(r) ||
		unicode.Is(unicode.Nl, r) ||
		unicode.Is(unicode.Nd, r) ||
		unicode.Is(unicode.Mn, r) ||
		unicode.Is(unicode.Mc, r) ||
		unicode.Is(unicode.Pc, r) ||
		r == 0x200C || // <ZWNJ>
		r == 0x200D // <ZWJ>
}
