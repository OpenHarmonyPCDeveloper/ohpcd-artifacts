package pipindex

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// noSleep 让重试时不再等待，返回记下每次等待时长的切片。
func noSleep(t *testing.T) *[]time.Duration {
	t.Helper()
	old := Sleep
	var slept []time.Duration
	Sleep = func(d time.Duration) { slept = append(slept, d) }
	t.Cleanup(func() { Sleep = old })
	return &slept
}

func quietLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(&strings.Builder{}, nil))
}

func TestFetchRetriesThenSucceeds(t *testing.T) {
	slept := noSleep(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch hits {
		case 1:
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = w.Write([]byte(samplePage))
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL+"/simple", 0, quietLog())
	entries, err := c.Fetch(context.Background(), "numpy")
	if err != nil || len(entries) != 4 {
		t.Fatalf("重试之后应当取到：%v，%d 个文件", err, len(entries))
	}
	if hits != 3 {
		t.Fatalf("应当一共请求 3 次，得到 %d", hits)
	}
	// 第一次按应答给的 3 秒等，第二次按逐次加长的 2 秒等。
	if len(*slept) != 2 || (*slept)[0] != 3*time.Second || (*slept)[1] != 2*time.Second {
		t.Fatalf("等待的时间不对：%v", *slept)
	}
}

func TestFetchGivesUpAfterMaxAttempts(t *testing.T) {
	slept := noSleep(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := NewClient(srv.URL+"/simple", 0, quietLog())
	_, err := c.Fetch(context.Background(), "numpy")
	var se StatusError
	if !errors.As(err, &se) || se.Code != http.StatusServiceUnavailable {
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

func TestFetchDoesNotRetryOtherCodes(t *testing.T) {
	slept := noSleep(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := NewClient(srv.URL+"/simple", 0, quietLog())
	_, err := c.Fetch(context.Background(), "missing")
	var se StatusError
	if !errors.As(err, &se) || se.Code != http.StatusNotFound || hits != 1 || len(*slept) != 0 {
		t.Fatalf("404 不应当重试：%v，请求 %d 次，等待 %v", err, hits, *slept)
	}
}

func TestBackoffCaps(t *testing.T) {
	if got := backoff(1, 90*time.Second); got != maxRetryAfter {
		t.Errorf("Retry-After 太长时最多等 %v，得到 %v", maxRetryAfter, got)
	}
	if got := backoff(9, 0); got != maxBackoff {
		t.Errorf("逐次加长最多 %v，得到 %v", maxBackoff, got)
	}
}
