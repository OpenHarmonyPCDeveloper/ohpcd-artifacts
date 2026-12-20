// Package schema 是 JSON Schema 的一个子集的解释器，只用来核对发布文件是否符合 distro 仓库里的三份模式文件。
//
// 支持的关键字：$ref（只支持指向同一份模式文件内部的指针）、type、const、enum、required、properties、
// additionalProperties、pattern、items、minimum、minItems。其余关键字（description、title、format、
// default、examples、$schema、$id）只作说明，不参与判定。
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Supported 是本解释器参与判定或明确忽略的关键字。模式文件里出现清单之外的关键字时，
// 由调用方决定是否报错（见 Keywords）。
var Supported = map[string]bool{
	"$ref": true, "type": true, "const": true, "enum": true, "required": true,
	"properties": true, "additionalProperties": true, "pattern": true, "items": true,
	"minimum": true, "minItems": true,
	"$schema": true, "$id": true, "$defs": true, "title": true, "description": true,
	"format": true, "default": true, "examples": true,
}

type Violation struct {
	Path    string `json:"path"`
	Rule    string `json:"rule"`
	Message string `json:"message"`
}

func (v Violation) String() string {
	return fmt.Sprintf("%s [%s] %s", v.Path, v.Rule, v.Message)
}

type Schema struct {
	root map[string]any
	refs map[string]any
	res  map[string]*regexp.Regexp
}

// Compile 读取一份模式文件。文档里的数字按原文保留（json.Number），避免浮点误差。
func Compile(raw []byte) (*Schema, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("模式文件不是合法的 JSON：%w", err)
	}
	m, ok := root.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("模式文件必须是一个 JSON 对象")
	}
	return &Schema{root: m, refs: map[string]any{}, res: map[string]*regexp.Regexp{}}, nil
}

// Decode 按模式文件同样的方式读取一份待核对的数据（数字按原文保留，末尾多余的内容算错误）。
func Decode(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("JSON 文档之后还有多余的内容")
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("必须是一个 JSON 对象")
	}
	return m, nil
}

// Validate 返回全部不符合的地方；没有则返回空。
func (s *Schema) Validate(v any) []Violation {
	return s.validate(s.root, v, "", nil)
}

// Keywords 收集模式文件里出现过的关键字（不把 properties 下的属性名算进去）。
func (s *Schema) Keywords() map[string]int {
	out := map[string]int{}
	s.keywords(s.root, out)
	return out
}

func (s *Schema) keywords(node any, out map[string]int) {
	m, ok := node.(map[string]any)
	if !ok {
		return
	}
	for k, v := range m {
		out[k]++
		switch k {
		case "properties", "$defs":
			if subs, ok := v.(map[string]any); ok {
				for _, sub := range subs {
					s.keywords(sub, out)
				}
			}
		case "items", "additionalProperties", "not":
			s.keywords(v, out)
		}
	}
}

func (s *Schema) validate(node any, v any, path string, out []Violation) []Violation {
	sm, ok := node.(map[string]any)
	if !ok {
		return out
	}
	if ref, ok := sm["$ref"].(string); ok {
		target, err := s.resolve(ref)
		if err != nil {
			return append(out, Violation{path, "$ref", err.Error()})
		}
		return s.validate(target, v, path, out)
	}
	if t, ok := sm["type"]; ok && !typeMatches(t, v) {
		out = append(out, Violation{path, "type", fmt.Sprintf("应为 %s，实际是 %s", describe(t), Kind(v))})
	}
	if c, ok := sm["const"]; ok && !equal(c, v) {
		out = append(out, Violation{path, "const", fmt.Sprintf("应恒为 %s", describe(c))})
	}
	if list, ok := sm["enum"].([]any); ok {
		found := false
		for _, x := range list {
			if equal(x, v) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, Violation{path, "enum", fmt.Sprintf("不在取值清单 %s 里", describe(list))})
		}
	}
	if p, ok := sm["pattern"].(string); ok {
		if str, isStr := v.(string); isStr && !s.re(p).MatchString(str) {
			out = append(out, Violation{path, "pattern", fmt.Sprintf("不符合 %s", p)})
		}
	}
	if min, ok := number(sm["minimum"]); ok {
		if n, isNum := v.(json.Number); isNum {
			if f, err := n.Float64(); err == nil && f < min {
				out = append(out, Violation{path, "minimum", fmt.Sprintf("不能小于 %v", min)})
			}
		}
	}
	obj, isObj := v.(map[string]any)
	if isObj {
		if req, ok := sm["required"].([]any); ok {
			for _, r := range req {
				if key, ok := r.(string); ok {
					if _, has := obj[key]; !has {
						out = append(out, Violation{path, "required", fmt.Sprintf("缺少必填的键 %q", key)})
					}
				}
			}
		}
		props, _ := sm["properties"].(map[string]any)
		if props != nil {
			for key, sub := range props {
				if val, has := obj[key]; has {
					out = s.validate(sub, val, join(path, key), out)
				}
			}
		}
		for key, val := range obj {
			if props != nil {
				if _, defined := props[key]; defined {
					continue
				}
			}
			switch ap := sm["additionalProperties"].(type) {
			case bool:
				if !ap {
					out = append(out, Violation{join(path, key), "additionalProperties", "模式文件没有定义这个键，且不允许额外的键"})
				}
			case map[string]any:
				out = s.validate(ap, val, join(path, key), out)
			}
		}
	}
	arr, isArr := v.([]any)
	if isArr {
		if items, ok := sm["items"].(map[string]any); ok {
			for i, e := range arr {
				out = s.validate(items, e, fmt.Sprintf("%s[%d]", path, i), out)
			}
		}
		if min, ok := number(sm["minItems"]); ok && float64(len(arr)) < min {
			out = append(out, Violation{path, "minItems", fmt.Sprintf("至少要有 %v 项", min)})
		}
	}
	return out
}

func (s *Schema) re(p string) *regexp.Regexp {
	r, ok := s.res[p]
	if !ok {
		r = regexp.MustCompile(p)
		s.res[p] = r
	}
	return r
}

func (s *Schema) resolve(ref string) (any, error) {
	if target, ok := s.refs[ref]; ok {
		return target, nil
	}
	if !strings.HasPrefix(ref, "#/") {
		return nil, fmt.Errorf("只支持指向同一份模式文件内部的 $ref，实际是 %q", ref)
	}
	var node any = s.root
	for _, seg := range strings.Split(ref[2:], "/") {
		seg = strings.ReplaceAll(seg, "~1", "/")
		seg = strings.ReplaceAll(seg, "~0", "~")
		m, ok := node.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("$ref %q 指不到", ref)
		}
		node, ok = m[seg]
		if !ok {
			return nil, fmt.Errorf("$ref %q 指不到", ref)
		}
	}
	s.refs[ref] = node
	return node, nil
}

func typeMatches(t any, v any) bool {
	switch x := t.(type) {
	case string:
		return kindIs(x, v)
	case []any:
		for _, e := range x {
			if s, ok := e.(string); ok && kindIs(s, v) {
				return true
			}
		}
		return false
	}
	return false
}

func kindIs(kind string, v any) bool {
	switch kind {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "null":
		return v == nil
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && f == math.Trunc(f)
	}
	return false
}

// Kind 返回数据的种类名，用在提示里。
func Kind(v any) string {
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
	return fmt.Sprintf("%T", v)
}

func number(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

// equal 比较两个 JSON 值；两个数字按数值比较（1 与 1.0 相等）。
func equal(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok && bok {
		x, e1 := an.Float64()
		y, e2 := bn.Float64()
		return e1 == nil && e2 == nil && x == y
	}
	if aok != bok {
		return false
	}
	return fmt.Sprint(a) == fmt.Sprint(b) && Kind(a) == Kind(b)
}

func describe(v any) string {
	switch x := v.(type) {
	case string:
		return strconv.Quote(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, describe(e))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return fmt.Sprint(v)
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}
