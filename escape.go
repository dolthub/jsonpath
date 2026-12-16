// Copyright 2026 DoltHub, Inc.
//
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file or at
// https://opensource.org/licenses/MIT.

package jsonpath

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const firstNonControlByte = 0x20

func parseHex4String(s string) (rune, bool) {
	if len(s) != 4 {
		return 0, false
	}
	var val rune
	for i := 0; i < 4; i++ {
		c := s[i]
		val <<= 4
		switch {
		case c >= '0' && c <= '9':
			val |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			val |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			val |= rune(c-'A') + 10
		default:
			return 0, false
		}
	}
	return val, true
}

func parseHex4Bytes(b []byte) (rune, bool) {
	if len(b) != 4 {
		return 0, false
	}
	var val rune
	for i := 0; i < 4; i++ {
		c := b[i]
		val <<= 4
		switch {
		case c >= '0' && c <= '9':
			val |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			val |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			val |= rune(c-'A') + 10
		default:
			return 0, false
		}
	}
	return val, true
}

// UnescapeMemberName unescapes a quoted JSON path member name (the content
// between surrounding double quotes) according to RFC 8259 / MySQL JSON path
// string rules. It rejects unescaped control characters (< 0x20), unknown
// escape sequences, malformed \uXXXX escapes, and lone UTF-16 surrogates.
func UnescapeMemberName(raw string) (string, error) {
	hasEscape := false
	for i := 0; i < len(raw); i++ {
		if raw[i] < firstNonControlByte {
			return "", fmt.Errorf("unescaped control character 0x%02x in quoted member name", raw[i])
		}
		if raw[i] == '\\' {
			hasEscape = true
			break
		}
	}
	if !hasEscape {
		return raw, nil
	}

	var builder strings.Builder
	builder.Grow(len(raw))
	for i := 0; i < len(raw); {
		c := raw[i]
		if c < firstNonControlByte {
			return "", fmt.Errorf("unescaped control character 0x%02x in quoted member name", c)
		}
		if c != '\\' {
			builder.WriteByte(c)
			i++
			continue
		}
		if i+1 >= len(raw) {
			return "", fmt.Errorf("unterminated escape sequence")
		}
		i++
		switch raw[i] {
		case '"', '\\', '/':
			builder.WriteByte(raw[i])
			i++
		case 'b':
			builder.WriteByte('\b')
			i++
		case 'f':
			builder.WriteByte('\f')
			i++
		case 'n':
			builder.WriteByte('\n')
			i++
		case 'r':
			builder.WriteByte('\r')
			i++
		case 't':
			builder.WriteByte('\t')
			i++
		case 'u':
			if i+5 > len(raw) {
				return "", fmt.Errorf("invalid unicode escape sequence")
			}
			r1, ok := parseHex4String(raw[i+1 : i+5])
			if !ok {
				return "", fmt.Errorf("invalid unicode escape sequence")
			}
			i += 5
			if r1 >= 0xD800 && r1 <= 0xDBFF {
				if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
					return "", fmt.Errorf("invalid unicode surrogate pair")
				}
				r2, ok := parseHex4String(raw[i+2 : i+6])
				if !ok || r2 < 0xDC00 || r2 > 0xDFFF {
					return "", fmt.Errorf("invalid unicode surrogate pair")
				}
				builder.WriteRune(utf16.DecodeRune(r1, r2))
				i += 6
			} else if r1 >= 0xDC00 && r1 <= 0xDFFF {
				return "", fmt.Errorf("unexpected low unicode surrogate")
			} else {
				builder.WriteRune(r1)
			}
		default:
			return "", fmt.Errorf("invalid escape sequence '\\%c'", raw[i])
		}
	}
	return builder.String(), nil
}

// UnescapeMemberNameBytes unescapes a quoted JSON path member name byte slice
// (the content between surrounding double quotes) according to RFC 8259 / MySQL
// JSON path string rules. When raw contains no escape sequences, it returns raw
// directly without allocating.
func UnescapeMemberNameBytes(raw []byte) ([]byte, error) {
	hasEscape := false
	for i := 0; i < len(raw); i++ {
		if raw[i] < firstNonControlByte {
			return nil, fmt.Errorf("unescaped control character 0x%02x in quoted member name", raw[i])
		}
		if raw[i] == '\\' {
			hasEscape = true
			break
		}
	}
	if !hasEscape {
		return raw, nil
	}

	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		c := raw[i]
		if c < firstNonControlByte {
			return nil, fmt.Errorf("unescaped control character 0x%02x in quoted member name", c)
		}
		if c != '\\' {
			out = append(out, c)
			i++
			continue
		}
		if i+1 >= len(raw) {
			return nil, fmt.Errorf("unterminated escape sequence")
		}
		i++
		switch raw[i] {
		case '"', '\\', '/':
			out = append(out, raw[i])
			i++
		case 'b':
			out = append(out, '\b')
			i++
		case 'f':
			out = append(out, '\f')
			i++
		case 'n':
			out = append(out, '\n')
			i++
		case 'r':
			out = append(out, '\r')
			i++
		case 't':
			out = append(out, '\t')
			i++
		case 'u':
			if i+5 > len(raw) {
				return nil, fmt.Errorf("invalid unicode escape sequence")
			}
			r1, ok := parseHex4Bytes(raw[i+1 : i+5])
			if !ok {
				return nil, fmt.Errorf("invalid unicode escape sequence")
			}
			i += 5
			if r1 >= 0xD800 && r1 <= 0xDBFF {
				if i+6 > len(raw) || raw[i] != '\\' || raw[i+1] != 'u' {
					return nil, fmt.Errorf("invalid unicode surrogate pair")
				}
				r2, ok := parseHex4Bytes(raw[i+2 : i+6])
				if !ok || r2 < 0xDC00 || r2 > 0xDFFF {
					return nil, fmt.Errorf("invalid unicode surrogate pair")
				}
				out = utf8.AppendRune(out, utf16.DecodeRune(r1, r2))
				i += 6
			} else if r1 >= 0xDC00 && r1 <= 0xDFFF {
				return nil, fmt.Errorf("unexpected low unicode surrogate")
			} else {
				out = utf8.AppendRune(out, r1)
			}
		default:
			return nil, fmt.Errorf("invalid escape sequence '\\%c'", raw[i])
		}
	}
	return out, nil
}
