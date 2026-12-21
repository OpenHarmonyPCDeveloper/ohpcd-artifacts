// Package pipindex 读制品仓 pip 索引的文件列表页：每个包一页，列出这个包的全部文件名与 SHA-256。
//
// 页面是 PEP 503 的简单索引页：<a href="…#sha256=…">文件名</a>。这个页面不带文件大小。
package pipindex

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
	"golang.org/x/net/html"
)

// Entry 是文件列表页上的一个文件。
type Entry struct {
	Filename       string
	Href           string
	SHA256         string
	RequiresPython string
}

// Client 取文件列表页。
type Client struct {
	Base string // 索引的基地址（到 simple 为止）
	hc   *http.Client
	log  *slog.Logger
}

// NewClient 建一个客户端。timeout 是单个请求的超时。
func NewClient(base string, timeout time.Duration, log *slog.Logger) *Client {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{Base: strings.TrimSuffix(base, "/"), hc: &http.Client{Timeout: timeout}, log: log}
}

// CloseIdleConnections 释放连接。
func (c *Client) CloseIdleConnections() { c.hc.CloseIdleConnections() }

// Sleep 是重试之前等待用的函数；测试时换成不等待的实现。
var Sleep = time.Sleep

const (
	maxAttempts   = 5 // 一个页面最多请求几次
	maxBackoff    = 16 * time.Second
	maxRetryAfter = 60 * time.Second
)

// StatusError 是状态码不是 200 的应答。RetryAfter 是应答要求等待的时间，没有要求时是 0。
type StatusError struct {
	Code       int
	RetryAfter time.Duration
}

func (e StatusError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// PageURL 给出一个包的文件列表页的地址。
func PageURL(base, name string) string {
	return strings.TrimSuffix(base, "/") + "/" + url.PathEscape(NormalizeName(name)) + "/"
}

// Fetch 取一个包的文件列表页。遇到 429、5xx 或连不上时重试，最多 5 次，间隔逐次加长，
// 应答给了 Retry-After 时按它等；其余状态码不重试。最后仍不成时返回错误，错误里带着状态码。
func (c *Client) Fetch(ctx context.Context, name string) ([]Entry, error) {
	u := PageURL(c.Base, name)
	for attempt := 1; ; attempt++ {
		entries, retry, wait, err := c.get(ctx, u)
		if err == nil {
			return entries, nil
		}
		if !retry || attempt >= maxAttempts {
			return nil, err
		}
		Sleep(backoff(attempt, wait))
	}
}

// get 请求一个页面。要重试时 retry 是 true，wait 是应答要求等待的时间（没有要求时是 0）。
func (c *Client) get(ctx context.Context, u string) (entries []Entry, retry bool, wait time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, 0, err
	}
	req.Header.Set("User-Agent", "ohpcd-artifacts (file listing)")
	resp, err := c.hc.Do(req)
	if err != nil {
		// 连不上、超时等要重试；调用方已经取消了的不再重试。
		return nil, ctx.Err() == nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		se := StatusError{Code: resp.StatusCode, RetryAfter: retryAfter(resp)}
		retry = se.Code == http.StatusTooManyRequests || se.Code >= 500
		return nil, retry, se.RetryAfter, se
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, false, 0, err
	}
	return Parse(string(body)), false, 0, nil
}

// backoff 给出第 attempt 次失败之后等多久：应答给了 Retry-After 时按它（最多 60 秒），否则 1、2、4、8 秒。
func backoff(attempt int, retryAfter time.Duration) time.Duration {
	if retryAfter > 0 {
		return min(retryAfter, maxRetryAfter)
	}
	return min(time.Duration(1<<(attempt-1))*time.Second, maxBackoff)
}

// retryAfter 读应答的 Retry-After（秒）。
func retryAfter(resp *http.Response) time.Duration {
	secs, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || secs <= 0 {
		return 0
	}
	return time.Duration(secs) * time.Second
}

// Parse 从一个文件列表页里取出全部文件。
func Parse(page string) []Entry {
	var out []Entry
	tok := html.NewTokenizer(strings.NewReader(page))
	for {
		switch tok.Next() {
		case html.ErrorToken:
			return out
		case html.StartTagToken:
			token := tok.Token()
			if token.Data != "a" {
				continue
			}
			var entry Entry
			for _, a := range token.Attr {
				switch a.Key {
				case "href":
					entry.Href = a.Val
				case "data-requires-python":
					entry.RequiresPython = a.Val
				}
			}
			if i := strings.LastIndex(entry.Href, "#sha256="); i >= 0 {
				entry.SHA256 = strings.ToLower(entry.Href[i+len("#sha256="):])
			}
			// 文件名取链接的文字；没有文字时取地址里最后一段。
			if text := anchorText(tok); text != "" {
				entry.Filename = text
			} else if u, err := url.Parse(entry.Href); err == nil {
				entry.Filename = u.Path[strings.LastIndex(u.Path, "/")+1:]
			}
			if entry.Filename != "" {
				out = append(out, entry)
			}
		}
	}
}

// anchorText 读完这个链接里的文字。
func anchorText(tok *html.Tokenizer) string {
	depth := 0
	var b strings.Builder
	for {
		switch tok.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			if depth == 0 {
				b.WriteString(string(tok.Text()))
			}
		case html.StartTagToken:
			depth++
		case html.EndTagToken:
			if depth == 0 {
				return b.String()
			}
			depth--
		}
	}
}

// NormalizeName 按 PyPI 的规则归一包名：不分大小写，连字符、下划线、点等同。
func NormalizeName(name string) string { return wheel.NormalizeName(name) }
