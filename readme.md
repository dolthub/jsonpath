# jsonpath

A Go implementation of [MySQL's JSON path syntax](https://dev.mysql.com/doc/refman/8.4/en/json.html#json-path-syntax).

## Usage

```go
import (
    "encoding/json"
    "github.com/dolthub/jsonpath"
)

var data interface{}
_ = json.Unmarshal([]byte(`{"store":{"book":[{"price":8.95},{"price":12.99}]}}`), &data)

res, err := jsonpath.JsonPathLookup(data, "$.store.book[0].price")

// Or compile once and reuse:
pat, err := jsonpath.Compile("$.store.book[*].price")
res, err = pat.Lookup(data)
```

## Supported Syntax

| Syntax | Description |
| --- | --- |
| `$` | Root of the JSON document. |
| `.key` / `."key"` | Named object member (unquoted ECMAScript identifier or double-quoted JSON string). |
| `.*` | All member values of an object (sorted by key length, then lexicographically). |
| `[N]` | Zero-based array element (`0 <= N <= 4294967295`). Auto-wraps non-arrays for `[0]`. |
| `[last]` / `[last-N]` | Array element relative to the rightmost element. Auto-wraps non-arrays for `[last]` / `[last-0]`. |
| `[M to N]` | Inclusive array slice (`M` and `N` may use `last` / `last-K`). Auto-wraps non-arrays. |
| `[*]` | All elements of an array (does not auto-wrap non-arrays). |
| `prefix**suffix` | Recursive descent matching zero or more intermediate legs. |
