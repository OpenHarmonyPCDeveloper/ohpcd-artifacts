package pipindex

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const samplePage = `<!DOCTYPE html>
<html><head><meta charset="UTF-8"><title>links for numpy</title></head>
<body>
<h1>links for numpy</h1>
<a href="../../packages/25/e4/0d027/numpy-2.2.0-cp312-cp312-ohos_aarch64.whl#sha256=681b95e95462fae13dca09739f3085fec1323e8dd2b184b103086fa15a366020">numpy-2.2.0-cp312-cp312-ohos_aarch64.whl</a><br>
<a href="../../packages/aa/bb/numpy-2.2.6-cp313-cp313-ohos_aarch64.whl#sha256=A206D40B77D8E165EFF60944A10098C6C08EF7B5ABDB86B19C0DAF1BF65A7D96" data-requires-python="&gt;=3.7">numpy-2.2.6-cp313-cp313-ohos_aarch64.whl</a><br>
<a href="../../packages/cc/dd/numpy-2.2.6.tar.gz#sha256=1111">numpy-2.2.6.tar.gz</a><br>
<a href="../numpy/">numpy</a>
</body></html>`

func TestParse(t *testing.T) {
	got := Parse(samplePage)
	if len(got) != 4 {
		t.Fatalf("解析出 %d 个文件，要是 4 个：%+v", len(got), got)
	}
	first := got[0]
	if first.Filename != "numpy-2.2.0-cp312-cp312-ohos_aarch64.whl" ||
		first.SHA256 != "681b95e95462fae13dca09739f3085fec1323e8dd2b184b103086fa15a366020" ||
		first.RequiresPython != "" {
		t.Errorf("第一个文件不对：%+v", first)
	}
	if got[1].SHA256 != "a206d40b77d8e165eff60944a10098c6c08ef7b5abdb86b19c0daf1bf65a7d96" || got[1].RequiresPython != ">=3.7" {
		t.Errorf("第二个文件不对：%+v", got[1])
	}
	if got[3].Filename != "numpy" || got[3].SHA256 != "" {
		t.Errorf("没有校验值的链接也要列出来：%+v", got[3])
	}
}

func TestFetch(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.HasPrefix(r.URL.Path, "/simple/numpy/") {
			_, _ = w.Write([]byte(samplePage))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/simple/zope-interface/") {
			_, _ = w.Write([]byte("<html><body><a href=\"x#sha256=ab\">zope.interface-7.2.zip</a></body></html>"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := NewClient(srv.URL+"/simple", 0, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	entries, err := c.Fetch(context.Background(), "NumPy")
	if err != nil || len(entries) != 4 {
		t.Fatalf("取 numpy：%v，%d 个文件", err, len(entries))
	}
	// 包名按 PyPI 的规则归一后放进地址。
	entries, err = c.Fetch(context.Background(), "Zope.Interface")
	if err != nil || len(entries) != 1 || entries[0].Filename != "zope.interface-7.2.zip" || entries[0].SHA256 != "ab" {
		t.Fatalf("取 zope.interface：%v，%+v", err, entries)
	}
	if _, err := c.Fetch(context.Background(), "missing"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("没有这个包时应当报带状态码的错误，得到 %v", err)
	}
	if paths[0] != "/simple/numpy/" || paths[1] != "/simple/zope-interface/" {
		t.Errorf("请求的地址不对：%v", paths)
	}
}

func TestFetchServerDown(t *testing.T) {
	noSleep(t) // 连不上时会重试；测试里不等待
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()
	c := NewClient(url, 0, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	if _, err := c.Fetch(context.Background(), "x"); err == nil || errors.Is(err, nil) {
		t.Fatalf("连不上时应当报错")
	}
}
