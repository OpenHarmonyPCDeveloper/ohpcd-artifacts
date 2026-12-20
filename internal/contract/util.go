package contract

import (
	"encoding/base64"
	"encoding/json"
	"sort"
)

var base64URL = base64.RawURLEncoding

func sortStrings(s []string) { sort.Strings(s) }

// jsonEqual 比较两个 JSON 值是否相同（数字按数值比较）。
func jsonEqual(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok && bok {
		x, e1 := an.Float64()
		y, e2 := bn.Float64()
		return e1 == nil && e2 == nil && x == y
	}
	return jsonKind(a) == jsonKind(b) && mustJSON(a) == mustJSON(b)
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "object"
	case []any:
		return "array"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	}
	return "other"
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "?"
	}
	return string(b)
}
