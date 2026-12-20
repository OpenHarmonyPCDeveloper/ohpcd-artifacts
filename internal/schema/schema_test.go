package schema

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func mustCompile(t *testing.T, raw string) *Schema {
	t.Helper()
	s, err := Compile([]byte(raw))
	if err != nil {
		t.Fatalf("模式文件编译失败：%v", err)
	}
	return s
}

// problems 把不符合的地方写成「路径[规则]」，方便与期望比较。
func problems(t *testing.T, schemaRaw, dataRaw string) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(dataRaw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("数据读不了：%v", err)
	}
	var out []string
	for _, p := range mustCompile(t, schemaRaw).Validate(v) {
		out = append(out, p.Path+"["+p.Rule+"]")
	}
	return out
}

func TestRules(t *testing.T) {
	cases := []struct {
		name   string
		schema string
		data   string
		want   []string
	}{
		{"type：种类不对", `{"type":"object"}`, `[]`, []string{"[type]"}},
		{"type：数字写成字符串", `{"type":"integer"}`, `"2"`, []string{"[type]"}},
		{"type：小数不是整数", `{"type":"integer"}`, `1.5`, []string{"[type]"}},
		{"type：整数值的小数写法算整数", `{"type":"integer"}`, `2.0`, nil},
		{"type：多种种类", `{"type":["string","null"]}`, `null`, nil},
		{"type：多种种类都不符", `{"type":["string","null"]}`, `1`, []string{"[type]"}},
		{"const：取值不同", `{"const":2}`, `3`, []string{"[const]"}},
		{"const：数字按数值比较", `{"const":2}`, `2.0`, nil},
		{"enum：不在清单里", `{"enum":["a","b"]}`, `"c"`, []string{"[enum]"}},
		{"enum：在清单里", `{"enum":["a","b"]}`, `"b"`, nil},
		{"required：缺必填的键", `{"required":["x"]}`, `{}`, []string{"[required]"}},
		{"properties：下一层的路径", `{"properties":{"a":{"type":"string"}}}`, `{"a":1}`, []string{"a[type]"}},
		{"additionalProperties：不允许额外的键", `{"properties":{"a":{}},"additionalProperties":false}`, `{"a":1,"b":2}`, []string{"b[additionalProperties]"}},
		{"additionalProperties：额外的键按给定的模式核对", `{"additionalProperties":{"type":"integer"}}`, `{"a":"x"}`, []string{"a[type]"}},
		{"pattern：不符合", `{"pattern":"^a"}`, `"ba"`, []string{"[pattern]"}},
		{"pattern：只核对字符串", `{"pattern":"^a"}`, `5`, nil},
		{"items：逐项核对", `{"items":{"type":"integer"}}`, `[1,"x"]`, []string{"[1][type]"}},
		{"minimum：小于下限", `{"minimum":3}`, `2`, []string{"[minimum]"}},
		{"minimum：只核对数字", `{"minimum":3}`, `"2"`, nil},
		{"minItems：项数不够", `{"minItems":2}`, `[1]`, []string{"[minItems]"}},
		{"$ref：指向内部定义", `{"$defs":{"p":{"type":"string"}},"properties":{"a":{"$ref":"#/$defs/p"}}}`, `{"a":1}`, []string{"a[type]"}},
		{"$ref：指向别的文件不支持", `{"properties":{"a":{"$ref":"other.json#/p"}}}`, `{"a":1}`, []string{"a[$ref]"}},
		{"说明性的关键字不参与判定", `{"title":"t","description":"d","format":"date-time","default":1,"examples":[1],"$schema":"x"}`, `{"any":true}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := problems(t, c.schema, c.data)
			if strings.Join(got, " ") != strings.Join(c.want, " ") {
				t.Fatalf("期望 %v，实际 %v", c.want, got)
			}
		})
	}
}

func TestDecodeRejectsTrailingData(t *testing.T) {
	if _, err := Decode([]byte(`{} {}`)); err == nil {
		t.Fatal("JSON 文档之后还有内容时应当报错")
	}
	if _, err := Decode([]byte(`[]`)); err == nil {
		t.Fatal("不是对象时应当报错")
	}
	v, err := Decode([]byte(`{"a":1}`))
	if err != nil || fmt.Sprint(v["a"]) != "1" {
		t.Fatalf("应当读出对象，数字按原文保留；实际 %v，%v", v, err)
	}
}

func TestKeywordsFindsUnsupportedOnes(t *testing.T) {
	k := mustCompile(t, `{"not":{},"properties":{"a":{"type":"string"}},"items":{"minItems":1}}`).Keywords()
	for _, name := range []string{"not", "type", "minItems", "properties", "items"} {
		if k[name] == 0 {
			t.Fatalf("应当找到关键字 %s，实际 %v", name, k)
		}
	}
	if _, counted := k["a"]; counted {
		t.Fatalf("properties 下的属性名不是关键字：%v", k)
	}
}
