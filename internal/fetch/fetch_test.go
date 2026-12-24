package fetch

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestGetRetryRules(t *testing.T) {
	hits := map[string]int{}
	var slept []time.Duration
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		switch r.URL.Path {
		case "/flaky": // 前两次 500，第三次成功
			if hits[r.URL.Path] < 3 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte("ok"))
		case "/limited": // 先 429（Retry-After: 1），再成功
			if hits[r.URL.Path] == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte("fine"))
		case "/always-down":
			w.WriteHeader(http.StatusBadGateway)
		case "/notfound":
			w.WriteHeader(http.StatusNotFound)
		case "/query":
			_, _ = w.Write([]byte(r.URL.Query().Get("text") + "|" + r.URL.Query().Get("from")))
		}
	}))
	defer srv.Close()
	log := slog.New(slog.NewTextHandler(&strings.Builder{}, nil))
	c := New(5*time.Second, log)
	c.Sleep = func(d time.Duration) { slept = append(slept, d) }
	ctx := context.Background()

	body, err := c.Get(ctx, srv.URL+"/flaky", nil)
	if err != nil || string(body) != "ok" || hits["/flaky"] != 3 {
		t.Errorf("5xx 应当重试到成功：%v %q %d", err, body, hits["/flaky"])
	}
	if len(slept) != 2 || slept[0] != time.Second || slept[1] != 2*time.Second {
		t.Errorf("5xx 的间隔应当是 1 秒、2 秒：%v", slept)
	}
	slept = nil
	body, err = c.Get(ctx, srv.URL+"/limited", nil)
	if err != nil || string(body) != "fine" || len(slept) != 1 || slept[0] != 5*time.Second {
		t.Errorf("429 应当等 5 秒再试（Retry-After 更小的不用）：%v %q %v", err, body, slept)
	}
	if _, err := c.Get(ctx, srv.URL+"/always-down", nil); err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("一直 5xx 时应当报带状态码的错误：%v", err)
	}
	if _, err := c.Get(ctx, srv.URL+"/notfound", nil); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("其余 4xx 不重试，直接报错：%v", err)
	}
	if hits["/notfound"] != 1 {
		t.Errorf("404 不应当重试：取了 %d 次", hits["/notfound"])
	}
	q := map[string][]string{"text": {`"@ohos-ports"`}, "from": {"250"}}
	body, err = c.Get(ctx, srv.URL+"/query", q)
	if err != nil || string(body) != `"@ohos-ports"|250` {
		t.Errorf("查询参数不对：%v %q", err, body)
	}
	if _, err := c.Get(ctx, "http://127.0.0.1:1/x", nil); err == nil {
		t.Error("连不上时应当报错")
	}
}

// SetBearer 设的令牌只发给那一个主机：别的主机不带，跳转到别的主机以后的请求也不带；没有设时哪里都不带。
func TestBearerOnlyForOneHost(t *testing.T) {
	type seen struct{ path, auth string }
	var mu sync.Mutex
	var aSeen, bSeen []seen
	record := func(list *[]seen, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		*list = append(*list, seen{r.URL.Path, r.Header.Get("Authorization")})
	}
	var b *httptest.Server
	b = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(&bSeen, r)
		_, _ = w.Write([]byte("b"))
	}))
	defer b.Close()
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record(&aSeen, r)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, b.URL+"/landing", http.StatusFound)
			return
		}
		if r.URL.Path == "/loop" {
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("a"))
	}))
	defer a.Close()
	log := slog.New(slog.NewTextHandler(&strings.Builder{}, nil))
	ctx := context.Background()
	aHost := strings.TrimPrefix(a.URL, "http://")

	c := New(5*time.Second, log)
	c.Sleep = func(time.Duration) {}
	if _, err := c.Get(ctx, a.URL+"/none", nil); err != nil {
		t.Fatal(err)
	}
	c.SetBearer(aHost, "test-gh-0123456789")
	if body, err := c.Get(ctx, a.URL+"/data", nil); err != nil || string(body) != "a" {
		t.Fatalf("带了令牌的请求应当照常成功：%v %q", err, body)
	}
	if _, err := c.Get(ctx, b.URL+"/other", nil); err != nil {
		t.Fatal(err)
	}
	if body, err := c.Get(ctx, a.URL+"/redirect", nil); err != nil || string(body) != "b" {
		t.Fatalf("跟着跳转以后的请求应当成功：%v %q", err, body)
	}
	if _, err := c.Get(ctx, a.URL+"/loop", nil); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Errorf("跳转超过十次应当报错：%v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	wantA := []seen{{"/none", ""}, {"/data", "Bearer test-gh-0123456789"}, {"/redirect", "Bearer test-gh-0123456789"}}
	aData := aSeen[:len(wantA)]
	if len(aSeen) < len(wantA) || fmt.Sprint(aData) != fmt.Sprint(wantA) {
		t.Errorf("第一个主机收到的请求不对：%+v", aSeen)
	}
	if len(bSeen) != 2 {
		t.Errorf("别的主机应收到两个请求（直接访问的与跳转过来的），得到 %d 个", len(bSeen))
	}
	for _, s := range bSeen {
		if s.auth != "" {
			t.Errorf("别的主机（%s）不该收到令牌，得到 %q", s.path, s.auth)
		}
	}
}
