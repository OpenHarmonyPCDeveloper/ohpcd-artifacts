// Package fetch 是带重试的 HTTP GET，规则与平台后端采集脚本里的相同。
package fetch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// 重试的次数与间隔，与平台后端 collector/support_sync.py 里的相同。
const (
	retries     = 3 // 传输层错误与 5xx 一共最多尝试的次数
	rateRetries = 5 // 429 最多再试的次数
	userAgent   = "ohpcd-support-sync/1.0"
	maxBody     = 64 << 20 // 单个应答最多读多少字节
)

// Client 发 GET 请求。Sleep 可以换成别的实现（测试时不等待）。
type Client struct {
	http  *http.Client
	Sleep func(time.Duration)
	log   *slog.Logger
}

// New 建一个客户端。timeout 是单个请求的超时。
func New(timeout time.Duration, log *slog.Logger) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{
		http:  &http.Client{Timeout: timeout},
		Sleep: time.Sleep,
		log:   log,
	}
}

// CloseIdleConnections 释放空闲的连接。
func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

// Get 取一个地址，返回应答体。查询参数放在 query 里。
//
//	传输层错误与 5xx：一共最多尝试 3 次，间隔 1 秒、2 秒。
//	429：最多再试 5 次，间隔 5、15、45、135 秒；应答头 Retry-After 更大时用它。
//	其余 4xx：不重试，直接返回带状态码的错误。
func (c *Client) Get(ctx context.Context, rawURL string, query url.Values) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if len(query) > 0 {
		q := u.Query()
		for k, vs := range query {
			for _, v := range vs {
				q.Add(k, v)
			}
		}
		u.RawQuery = q.Encode()
	}
	rateTries := 0
	for attempt := 1; ; attempt++ {
		status, body, header, err := c.once(ctx, u.String())
		switch {
		case err != nil:
			if attempt < retries {
				c.Sleep(time.Duration(1<<(attempt-1)) * time.Second)
				continue
			}
			return nil, err
		case status == http.StatusTooManyRequests:
			rateTries++
			wait := time.Duration(5) * time.Second
			for i := 1; i < rateTries; i++ {
				wait *= 3
			}
			if ra, err := strconv.Atoi(header.Get("Retry-After")); err == nil {
				if d := time.Duration(ra) * time.Second; d > wait {
					wait = d
				}
			}
			if rateTries >= rateRetries {
				return nil, fmt.Errorf("HTTP 429 限流：%s", u.Path)
			}
			c.log.Warn("429 限流，稍后重试", "url", u.Path, "wait_seconds", int(wait.Seconds()), "try", rateTries)
			c.Sleep(wait)
			attempt-- // 限流的重试不占上面 3 次的名额
			continue
		case status >= 500:
			if attempt < retries {
				c.Sleep(time.Duration(1<<(attempt-1)) * time.Second)
				continue
			}
			return nil, fmt.Errorf("HTTP %d：%s", status, u.Path)
		case status >= 400:
			return nil, fmt.Errorf("HTTP %d：%s", status, u.Path)
		default:
			return body, nil
		}
	}
}

func (c *Client) once(ctx context.Context, u string) (int, []byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, body, resp.Header, nil
}
