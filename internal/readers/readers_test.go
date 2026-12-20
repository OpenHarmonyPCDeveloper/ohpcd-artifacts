package readers

import (
	"encoding/json"
	"strings"
	"testing"
)

func doc(pairs string) map[string]any {
	dec := json.NewDecoder(strings.NewReader(pairs))
	dec.UseNumber()
	var v map[string]any
	if err := dec.Decode(&v); err != nil {
		panic(err)
	}
	return v
}

func TestURLRules(t *testing.T) {
	cases := []struct {
		url         string
		devbox, pol bool
	}{
		{"https://raw.atomgit.com/OpenHarmonyPCDeveloper/distro/blobs/abc/manifest.json", true, true},
		{"https://pypi.cnb.cool/org/repo/pypi/-/packages/simple", true, true},
		{"https://artifacts-cn-beijing.volces.com/repository/ophcd.pkg/bootstrap.sh", false, true},
		{"https://gitcode.com/OpenHarmonyPCDeveloper/ohpcd-brew.git", false, false},
		{"https://pypi.tuna.tsinghua.edu.cn/simple/", true, true},
		{"https://mirrors.tuna.tsinghua.edu.cn/simple/", true, true},
		{"https://mirrors.tsinghua.edu.cn/simple/", false, true},
		{"https://example.com/x", false, false},
		{"http://pypi.org/simple", false, false},
		{"https://registry.npmjs.org/a b", false, true},
	}
	for _, c := range cases {
		if got := DevBoxValidURL(c.url); got != c.devbox {
			t.Errorf("DevBoxValidURL(%q) 应为 %v，实际 %v", c.url, c.devbox, got)
		}
		if got := PolarisURLOk(c.url); got != c.pol {
			t.Errorf("PolarisURLOk(%q) 应为 %v，实际 %v", c.url, c.pol, got)
		}
	}
}

func TestHostOf(t *testing.T) {
	cases := map[string]string{
		"https://Raw.Atomgit.com/a/b?x=1":     "raw.atomgit.com",
		"https://user:pw@host.example:8443/p": "host.example",
		"not a url":                           "",
	}
	for u, want := range cases {
		if got := HostOf(u); got != want {
			t.Errorf("HostOf(%q) 应为 %q，实际 %q", u, want, got)
		}
	}
}

func TestInputGroups(t *testing.T) {
	cat := InputGroups("python-status.json.gz", doc(`{"packages":[{"name":"b","version":"1"},{"name":"a","version":"1"},{"name":"b","version":"2"}]}`))
	if len(cat) != 2 {
		t.Fatalf("应当按名字分成 2 组，实际 %d", len(cat))
	}
	if cat["b"] != `["{\"name\":\"b\",\"version\":\"1\"}","{\"name\":\"b\",\"version\":\"2\"}"]` {
		t.Fatalf("同一名字的条目应按原顺序排列，实际 %s", cat["b"])
	}
	man := InputGroups("manifest.json", doc(`{"packages":{"x":{"versions":{}},"y":{}}}`))
	if len(man) != 2 || man["x"] != `["{\"versions\":{}}"]` {
		t.Fatalf("manifest 应按包名分组，实际 %v", man)
	}
}

func TestShape(t *testing.T) {
	a := Shape([]map[string]string{{"name": "x", "version": "1"}, {"name": "y", "version": "2"}})
	b := Shape([]map[string]string{{"name": "x", "version": "9"}})
	if Canon(a) != Canon(b) {
		t.Fatalf("版本号变了、少了一条，形态应当相同：%s 与 %s", Canon(a), Canon(b))
	}
	if Canon(Shape([]map[string]string{})) == Canon(a) {
		t.Fatal("空数组与非空数组的形态应当不同")
	}
	if Canon(Shape(nil)) != "null" {
		t.Fatalf("null 的形态应当是 null，实际 %s", Canon(Shape(nil)))
	}
	m := Shape(map[string]any{"versions": []string{"1"}, "sha256": "abc", "n": 3, "ok": false})
	if Canon(m) != `{"n":"*","ok":true,"sha256":"*","versions":["*"]}` {
		t.Fatalf("对象的形态应当保留键、把值换成占位，实际 %s", Canon(m))
	}
}

func TestEmptified(t *testing.T) {
	b := map[string]any{"ver": "1.0", "url": "https://a.example/x", "list": []any{"a"}}
	c := map[string]any{"ver": "2.0", "url": "", "list": []any{"b"}}
	if p, yes := Emptified(b, c); !yes || p != "url" {
		t.Fatalf("应当发现 url 被置成空串，实际 %q %v", p, yes)
	}
	if _, yes := Emptified(b, map[string]any{"ver": "2.0", "url": "https://b.example/y", "list": []any{"b"}}); yes {
		t.Fatal("取值变了但没有置空的，不应当报")
	}
}

func TestStabilize(t *testing.T) {
	v := Stabilize(map[string]any{
		"updatedAt": "2026-12-20T09:00:07Z",
		"blobShas":  map[string]string{"a.json.gz": "0123456789abcdef0123456789abcdef01234567"},
		"url":       "https://raw.atomgit.com/o/r/blobs/0123456789abcdef0123456789abcdef01234567/manifest.json",
		"sha256":    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	})
	want := `{"blobShas":{"a.json.gz":"<blob>"},"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","url":"https://raw.atomgit.com/o/r/blobs/<blob>/manifest.json"}`
	if Canon(v) != want {
		t.Fatalf("期望 %s，实际 %s", want, Canon(v))
	}
}
