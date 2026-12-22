package cnb

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 字段形状：只有字段名与类型；数组的各项合起来，字段在多少项里有记下来；写出的 JSON 里没有任何值。
func TestShapeOf(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(`{"pypi": {"name": "VALUE-NAME", "count": 12, "ok": true, "note": null, "tags": [],
		"files": [{"name": "VALUE-FILE", "size": 12345678, "created_at": "2001-01-01T00:00:00+08:00"},
		          {"name": "VALUE-FILE-2", "size": 1, "extra": {"a": "x"}}]}}`), &v); err != nil {
		t.Fatal(err)
	}
	s := ShapeOf(v)
	if s.Type != "object" || len(s.Fields) != 1 || s.Fields["pypi"].Type != "object" {
		t.Fatalf("顶层与 pypi 应当是对象：%+v", s)
	}
	top := s.Fields["pypi"].Fields
	for field, typ := range map[string]string{"name": "string", "count": "number", "ok": "boolean", "note": "null",
		"tags": "array", "files": "array"} {
		if top[field] == nil || top[field].Type != typ {
			t.Errorf("pypi.%s 的类型应当是 %s，得到 %+v", field, typ, top[field])
		}
	}
	if tags := top["tags"]; tags.Count != 0 || tags.Items != nil {
		t.Errorf("空数组不应当有各项的形状：%+v", tags)
	}
	files := top["files"]
	if files.Count != 2 || files.Items == nil || files.Items.Type != "object" {
		t.Fatalf("files 应当是两项的数组：%+v", files)
	}
	f := files.Items.Fields
	// 三个字段两项里都有；created_at 只在前一项里；extra 是嵌套的对象，也只在后一项里。
	if f["name"].Type != "string" || f["name"].Present != 2 || f["size"].Type != "number" || f["size"].Present != 2 {
		t.Errorf("各项都有的字段：得到 %+v", f)
	}
	if f["created_at"].Type != "string" || f["created_at"].Present != 1 {
		t.Errorf("只在一项里有的字段：得到 %+v", f)
	}
	if f["extra"].Type != "object" || f["extra"].Fields["a"] == nil || f["extra"].Fields["a"].Type != "string" {
		t.Errorf("嵌套的对象：得到 %+v", f["extra"])
	}
	// 写出的 JSON 按字母顺序，里面没有应答里的值。
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, value := range []string{"VALUE-", "12345678", "2001-01-01", `"x"`} {
		if strings.Contains(got, value) {
			t.Errorf("字段形状里不应当有应答的值 %q：%s", value, got)
		}
	}
	for _, want := range []string{`"files":{"type":"array","count":2,"items":{"type":"object","fields":{`,
		`"created_at":{"type":"string","present":1}`, `"name":{"type":"string","present":2}`,
		`"note":{"type":"null"}`} {
		if !strings.Contains(got, want) {
			t.Errorf("字段形状里应当有 %s：%s", want, got)
		}
	}
	// 顶层是数组、类型混在一起、空值与别的类型合在一起。
	s = ShapeOf([]any{"a", 3, nil, true})
	if s.Type != "array" || s.Count != 4 || s.Items == nil || s.Items.Type != "mixed" {
		t.Errorf("类型不一样的数组：%+v", s)
	}
	s = ShapeOf([]any{nil, map[string]any{"k": "v"}})
	if s.Items.Type != "object" || s.Items.Fields["k"].Type != "string" {
		t.Errorf("空值不应当改变类型：%+v", s)
	}
	// 只有一项的数组不记「在多少项里」。
	s = ShapeOf([]any{map[string]any{"k": "v"}})
	if f := s.Items.Fields["k"]; f.Present != 0 {
		t.Errorf("只有一项时不应当记出现次数：%+v", f)
	}
}

// 版本详情接口：地址是 /{组}/{仓库名}/-/packages/{类型}/{包名}/{版本}，带认证，应答原样解码；
// 不是 200 时返回 StatusError，不是 JSON 时报错。
func TestVersionDetail(t *testing.T) {
	var gotPath, gotQuery string
	var gotUser, gotPass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.RawQuery
		gotUser, gotPass, _ = r.BasicAuth()
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/broken") {
			w.Write([]byte("<html>not json</html>"))
			return
		}
		w.Write([]byte(`{"pypi": {"name": "numpy", "version": "2.2.6", "files": [{"name": "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "size": 7}]}}`))
	}))
	defer srv.Close()
	client := New(testConfig(srv), slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	v, err := client.VersionDetail(context.Background(), "pypi", "pypi", "numpy", "2.2.6")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/g/pypi/-/packages/pypi/numpy/-/tag/2.2.6" || gotQuery != "" {
		t.Errorf("地址不对：%s?%s", gotPath, gotQuery)
	}
	if gotUser != "cnb" || gotPass != "t" {
		t.Errorf("应当带认证：%q %q", gotUser, gotPass)
	}
	shape := ShapeOf(v)
	files := shape.Fields["pypi"].Fields["files"]
	if files == nil || files.Count != 1 || files.Items.Fields["size"].Type != "number" {
		t.Errorf("应答应当原样解码：%s", mustJSON(t, shape))
	}
	if _, err := client.VersionDetail(context.Background(), "pypi", "pypi", "numpy", "missing"); err == nil {
		t.Error("接口返回 404 时应当报错")
	} else {
		var se StatusError
		if !errors.As(err, &se) || se.Code != 404 {
			t.Errorf("应当是 StatusError(40)：%v", err)
		}
	}
	if _, err := client.VersionDetail(context.Background(), "pypi", "pypi", "numpy", "broken"); err == nil || !strings.Contains(err.Error(), "不是 JSON") {
		t.Errorf("应答不是 JSON 时应当报错：%v", err)
	}
	if _, err := client.VersionDetail(context.Background(), "pypi", "docker", "numpy", "1.0"); err == nil {
		t.Error("不支持的类型应当报错")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
