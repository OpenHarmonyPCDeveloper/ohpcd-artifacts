package jsonorder

import (
	"strings"
	"testing"
)

func TestParseAndEncodePythonStyle(t *testing.T) {
	in := `{"b": [1, 2.5, "x"], "a": {"z": true, "y": null, "e": {}, "f": []}, "c": "<&>", "n": 1e-05, "u": "\u4e2d\u6587"}`
	obj, err := Parse([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(obj.Keys, ",") != "b,a,c,n,u" {
		t.Fatalf("键的顺序不对：%v", obj.Keys)
	}
	want := `{
  "b": [
    1,
    2.5,
    "x"
  ],
  "a": {
    "z": true,
    "y": null,
    "e": {},
    "f": []
  },
  "c": "<&>",
  "n": 1e-05,
  "u": "中文"
}`
	if got := string(EncodeIndent(obj)); got != want {
		t.Errorf("输出的写法与 Python 的不同：\n得到：\n%s\n要是：\n%s", got, want)
	}

	// 已有的键原位改写，新键加在末尾；整数、小数照常写成数字。
	obj.Set("c", "改了")
	obj.Set("i", 3)
	obj.Set("f", 0.5)
	if strings.Join(obj.Keys, ",") != "b,a,c,n,u,i,f" {
		t.Errorf("改写后键的顺序不对：%v", obj.Keys)
	}
	if v, _ := obj.Get("c"); v != "改了" {
		t.Errorf("改写没有生效：%v", v)
	}
	out := string(EncodeIndent(obj))
	if !strings.Contains(out, "\"i\": 3") || !strings.Contains(out, "\"f\": 0.5") {
		t.Errorf("数字的写法不对：\n%s", out)
	}
}

func TestParseErrors(t *testing.T) {
	for _, bad := range []string{`[1, 2]`, `{"a": 1} {"b": 2}`, `{"a": 1,}`, ``, `abc`} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%q 应该读不出来", bad)
		}
	}
	// 重复的键：位置取第一次的，值取最后一次的（与 Python 相同）。
	obj, err := Parse([]byte(`{"a": 1, "b": 2, "a": 3}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(obj.Keys, ",") != "a,b" {
		t.Errorf("重复的键：%v", obj.Keys)
	}
	if v, _ := obj.Get("a"); v.(interface{ String() string }).String() != "3" {
		t.Errorf("重复的键的值：%v", v)
	}
}
