package readers

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// 读方结果的对照规则：同一个条目在新旧两批文件里内容相同时，读方读到的内容必须相同；
// 条目的内容变了（数据更新）时，读方读到的内容只允许跟着变，不允许从读得到变成读不到。

// InputGroups 把一份文件里的条目按名字分组：名字 → 这一组条目的规范化文本（保持原来的顺序）。
// 清单文件按 packages 里每个条目的 name 分组；manifest.json 按 packages 对象的键分组。
func InputGroups(file string, doc map[string]any) map[string]string {
	groups := map[string][]string{}
	if file == "manifest.json" {
		for name, pkg := range obj(doc["packages"]) {
			groups[name] = append(groups[name], Canon(pkg))
		}
	} else {
		for _, e := range arr(doc["packages"]) {
			p := obj(e)
			if p == nil {
				continue
			}
			name := str(p["name"])
			groups[name] = append(groups[name], Canon(p))
		}
	}
	out := make(map[string]string, len(groups))
	for name, list := range groups {
		out[name] = Canon(list)
	}
	return out
}

// RowsPart 从「带 name 的记录数组」里取出 name 相同的记录；没有时返回 nil。
func RowsPart(out any, name string) any {
	raw, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	var rows []any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&rows); err != nil {
		return nil
	}
	var found []any
	for _, r := range rows {
		if m := obj(r); m != nil && str(m["name"]) == name {
			found = append(found, r)
		}
	}
	return found
}

// KeyPart 从「以名字为键的对象」里取出一个名字对应的值；没有这个键时返回 nil。
func KeyPart(out any, name string) any {
	raw, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil
	}
	return m[name]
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
