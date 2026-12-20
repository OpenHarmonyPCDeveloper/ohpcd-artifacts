package readers

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// 读方结果的对照规则：同一个条目在新旧两批文件里内容相同时，读方读到的内容必须相同；
// 条目的内容变了（数据更新）时，读方读到的内容只允许跟着变，不允许从读得到变成读不到。

// InputEntry 是文件里的一个条目和它的名字。
type InputEntry struct {
	Name  string
	Value any
}

// InputEntries 按原来的顺序列出一份文件里的条目：清单文件是 packages 里的每个条目（名字取条目的 name），
// brew 的签名清单是 payload 里的每个配方（名字取配方的 name），manifest.json 是 packages 对象里
// 每个键对应的值（名字就是键，按字典序）。
func InputEntries(file string, doc map[string]any) []InputEntry {
	var out []InputEntry
	switch file {
	case "manifest.json":
		packages := obj(doc["packages"])
		for _, name := range sortedKeys(packages) {
			out = append(out, InputEntry{name, packages[name]})
		}
	case BrewFile:
		for _, e := range BrewPayload(doc) {
			p := obj(e)
			if p == nil {
				continue
			}
			out = append(out, InputEntry{str(p["name"]), p})
		}
	default:
		for _, e := range arr(doc["packages"]) {
			p := obj(e)
			if p == nil {
				continue
			}
			out = append(out, InputEntry{str(p["name"]), p})
		}
	}
	return out
}

// InputGroups 把一份文件里的条目按名字分组：名字 → 这一组条目的规范化文本（保持原来的顺序）。
// 清单文件与 brew 的签名清单按条目的 name 分组；manifest.json 按 packages 对象的键分组。
func InputGroups(file string, doc map[string]any) map[string]string {
	groups := map[string][]string{}
	for _, e := range InputEntries(file, doc) {
		groups[e.Name] = append(groups[e.Name], Canon(e.Value))
	}
	out := make(map[string]string, len(groups))
	for name, list := range groups {
		out[name] = Canon(list)
	}
	return out
}

// RowsIndex 把读方结果里「带 name 的记录数组」按 name 归组：name → 这几条记录。没有的 name 不在结果里。
// 读方结果不是记录数组时返回空表。
func RowsIndex(out any) map[string]any {
	var rows []any
	dec := json.NewDecoder(bytes.NewReader(mustJSON(out)))
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		return map[string]any{}
	}
	groups := map[string][]any{}
	for _, r := range rows {
		if m := obj(r); m != nil {
			groups[str(m["name"])] = append(groups[str(m["name"])], r)
		}
	}
	index := make(map[string]any, len(groups))
	for name, list := range groups {
		index[name] = list
	}
	return index
}

// KeysIndex 把读方结果里「以名字为键的对象」整理成 name → 值的表。读方结果不是对象时返回空表。
func KeysIndex(out any) map[string]any {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(mustJSON(out)))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return map[string]any{}
	}
	return m
}

func mustJSON(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte("null")
	}
	return raw
}

// Emptified 在形态相同的两个结果里找「旧的有内容、新的成了空串」的字符串，找到时返回它的路径。
// 读方因为取值不合自己的规则而把某个字段置空时（例如下载地址的主机不在白名单里）会出现这种情况。
func Emptified(b, c any) (string, bool) {
	return emptified(plainJSON(b), plainJSON(c), "")
}

// plainJSON 把结果换成通用的 JSON 形态（对象、数组、字符串、数字、布尔、null）。
func plainJSON(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var x any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&x); err != nil {
		return nil
	}
	return x
}

func emptified(b, c any, path string) (string, bool) {
	switch bv := b.(type) {
	case map[string]any:
		cv, ok := c.(map[string]any)
		if !ok {
			return "", false
		}
		for _, k := range sortedKeys(bv) {
			if p, yes := emptified(bv[k], cv[k], joinName(path, k)); yes {
				return p, true
			}
		}
	case []any:
		cv, ok := c.([]any)
		if !ok || len(cv) != len(bv) {
			return "", false
		}
		for i := range bv {
			if p, yes := emptified(bv[i], cv[i], fmt.Sprintf("%s[%d]", path, i)); yes {
				return p, true
			}
		}
	case string:
		if bv != "" {
			if s, ok := c.(string); ok && s == "" {
				if path == "" {
					return "（整体）", true
				}
				return path, true
			}
		}
	}
	return "", false
}

func joinName(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// Shape 把读方结果换成只保留结构的形态：字符串与数字换成 "*"，布尔值换成 true，null 保持 null；
// 数组区分空与非空，非空时列出元素形态的种类（不看个数与顺序）；对象保留键。
// 数据更新（版本号变了、多了一版）不改变形态；读方读不到某个条目时会改变形态。
func Shape(v any) any {
	return shape(plainJSON(v))
}

func shape(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool:
		return true
	case string, json.Number:
		return "*"
	case []any:
		if len(x) == 0 {
			return []any{}
		}
		seen := map[string]bool{}
		var kinds []any
		for _, e := range x {
			s := shape(e)
			c := Canon(s)
			if !seen[c] {
				seen[c] = true
				kinds = append(kinds, s)
			}
		}
		return kinds
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = shape(e)
		}
		return out
	}
	return "*"
}
