package fetch

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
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
