package cnb

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// retryClient 建一个客户端：请求发给 handler，等待的时长依次记进返回的切片。
func retryClient(t *testing.T, handler http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	cfg := Config{APIBase: srv.URL, Group: "g", Username: "cnb", Token: "t", PageSize: 2, Timeout: 5 * time.Second}
	var slept []time.Duration
	cfg.Sleep = func(d time.Duration) { slept = append(slept, d) }
	return New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil))), &slept
}

func TestGetRetriesThenSucceeds(t *testing.T) {
	hits := 0
	c, slept := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch hits {
		case 1:
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"pypi":{"package":"numpy","tags":[]}}`))
		}
	})
	d, err := c.PackageDetail(context.Background(), "pypi", "pypi", "numpy")
	if err != nil || d["package"] != "numpy" {
		t.Fatalf("重试之后应当取到：%v %v", err, d)
	}
	if hits != 3 {
		t.Fatalf("应当一共请求 3 次，得到 %d", hits)
	}
	// 第一次按应答给的 3 秒等，第二次按逐次加长的 2 秒等。
	if len(*slept) != 2 || (*slept)[0] != 3*time.Second || (*slept)[1] != 2*time.Second {
		t.Fatalf("等待的时间不对：%v", *slept)
	}
}

func TestGetGivesUpAfterMaxAttempts(t *testing.T) {
	hits := 0
	c, slept := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusTooManyRequests)
	})
	_, err := c.PackageDetail(context.Background(), "pypi", "pypi", "numpy")
	var se StatusError
	if !errors.As(err, &se) || se.Code != http.StatusTooManyRequests {
		t.Fatalf("应当以最后一次的状态码报错，得到 %v", err)
	}
	if hits != maxAttempts {
		t.Fatalf("应当一共请求 %d 次，得到 %d", maxAttempts, hits)
	}
	want := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
	if len(*slept) != len(want) {
		t.Fatalf("应当等 %d 次，得到 %v", len(want), *slept)
	}
	for i := range want {
		if (*slept)[i] != want[i] {
			t.Fatalf("等待的时间不对：%v", *slept)
		}
	}
}

func TestGetDoesNotRetryOtherCodes(t *testing.T) {
	hits := 0
	c, slept := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := c.PackageDetail(context.Background(), "pypi", "pypi", "numpy")
	var se StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound || hits != 1 || len(*slept) != 0 {
		t.Fatalf("404 不应当重试：%v，请求 %d 次，等待 %v", err, hits, *slept)
	}
	if _, err := FetchPackage(context.Background(), c, "pypi", "numpy"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("制品仓里没有这个包时应当是 ErrNotFound，得到 %v", err)
	}
}

// 版本详情接口回答 401、403（令牌或权限不对）时不重试：只请求一次，以状态码报错。
func TestVersionDetailDoesNotRetryUnauthorized(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		hits := 0
		c, slept := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
			hits++
			w.WriteHeader(code)
		})
		_, err := c.VersionDetail(context.Background(), "pypi", "pypi", "numpy", "2.2.6")
		var se StatusError
		if !errors.As(err, &se) || se.Code != code || hits != 1 || len(*slept) != 0 {
			t.Errorf("接口回答 %d 时不应当重试：%v，请求 %d 次，等待 %v", code, err, hits, *slept)
		}
	}
}

func TestFetchPackageTakesAllTags(t *testing.T) {
	c, _ := retryClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/-/tags") {
			_, _ = w.Write([]byte(`{"pypi":[{"name":"3.0"},{"name":"2.0"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"pypi":{"package":"numpy","tag_total":3,"tags":[{"name":"1.0","last_pusher":{"push_at":"2026-01-01T00:00:00Z"}}]}}`))
	})
	p, err := FetchPackage(context.Background(), c, "pypi", "numpy")
	if err != nil {
		t.Fatal(err)
	}
	// 详情里给的标签不全（3 个里只给了 1 个）：再取全量标签。
	names := make([]string, 0, len(p.Tags))
	for _, tg := range p.Tags {
		names = append(names, AsString(tg["name"]))
	}
	if len(names) != 2 || names[0] != "3.0" || names[1] != "2.0" {
		t.Fatalf("版本标签不对：%v", names)
	}
}
