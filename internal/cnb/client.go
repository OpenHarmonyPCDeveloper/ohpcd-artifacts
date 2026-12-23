// Package cnb 是 CNB 制品仓接口的客户端与同步逻辑，照平台后端现行代码的做法移植：
// ECS/backend/gateway/services/cnb_registry_client.py 与 cnb_sync_service.py。
//
// 与现行代码相同：取包详情、取版本标签失败不中断整个同步，记一条日志并按空结果处理。
// 与现行代码不同：遇到 429、5xx 或连不上时先重试几次（见 get），一次失败不再直接丢掉这一项；
// 列包失败时这一个仓库这一轮不同步（见 ListAllPackagesStrict），不把「没有取到」当成「没有包」。
package cnb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SupportedTypes 是接口接受的包类型。
var SupportedTypes = map[string]bool{"conan": true, "pypi": true, "npm": true, "cargo": true, "maven": true}

// Config 是客户端要的设置。
type Config struct {
	APIBase  string
	Group    string
	WebBase  string
	Username string
	Token    string
	PageSize int
	Timeout  time.Duration
	Sleep    func(time.Duration) // 翻页时的等待；测试里换成不等待
}

// Client 调制品仓的接口。用完调用 CloseIdleConnections。
type Client struct {
	cfg Config
	hc  *http.Client
	log *slog.Logger
}

// New 建一个客户端。
func New(cfg Config, log *slog.Logger) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Sleep == nil {
		cfg.Sleep = time.Sleep
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{
		cfg: cfg,
		hc:  &http.Client{Timeout: cfg.Timeout},
		log: log,
	}
}

// CloseIdleConnections 释放连接。
func (c *Client) CloseIdleConnections() { c.hc.CloseIdleConnections() }

// HasToken 报告有没有配置令牌。没有令牌时请求不带认证信息，同步整个跳过。
func (c *Client) HasToken() bool { return c.cfg.Token != "" }

// get 发一个 GET 请求，返回应答的正文。状态码不是 200 时返回 StatusError。
// 遇到 429（请求太多）、5xx 或连不上时重试：最多 maxAttempts 次，间隔逐次加长（1、2、4、8 秒）；
// 应答在 Retry-After 里给了等待时间时按它等（最多 maxRetryAfter）。其余的状态码不重试。
func (c *Client) get(ctx context.Context, u string) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if err := c.pause(ctx, retryDelay(attempt-1, lastErr)); err != nil {
				return nil, err
			}
		}
		body, err := c.once(ctx, u)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if ctx.Err() != nil || !worthRetry(err) {
			return nil, err
		}
		c.log.Warn("制品仓：请求没有成功，稍后重试", "url", u, "attempt", attempt, "err", err)
	}
	return nil, lastErr
}

// 一次请求最多试几次；等待时间的上限。
const (
	maxAttempts   = 5
	maxBackoff    = 16 * time.Second
	maxRetryAfter = 60 * time.Second
)

// StatusError 是接口返回了不是 200 的状态码。
type StatusError struct {
	Code       int
	RetryAfter time.Duration // 应答的 Retry-After；没有给时是 0
}

func (e StatusError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }

// worthRetry 报告一个错误值不值得再试：429、5xx、连不上算；其余状态码、调用方不再等了不算。
func worthRetry(err error) bool {
	var se StatusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests || se.Code >= 500
	}
	return !errors.Is(err, context.Canceled)
}

// retryDelay 给出第 n 次重试之前等多久：应答给了 Retry-After 时按它等（有上限），否则从 1 秒起逐次加倍。
func retryDelay(n int, cause error) time.Duration {
	var se StatusError
	if errors.As(cause, &se) && se.RetryAfter > 0 {
		return min(se.RetryAfter, maxRetryAfter)
	}
	return min(time.Duration(1<<(n-1))*time.Second, maxBackoff)
}

// pause 等一段时间；等待中调用方不再等了时返回它的错误。
func (c *Client) pause(ctx context.Context, d time.Duration) error {
	done := make(chan struct{})
	go func() {
		c.cfg.Sleep(d)
		close(done)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

// once 发一次请求。命令的参数与日志里不出现令牌：令牌只放在认证头里。
func (c *Client) once(ctx context.Context, u string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if c.cfg.Token != "" {
		req.SetBasicAuth(c.cfg.Username, c.cfg.Token)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		se := StatusError{Code: resp.StatusCode}
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
			se.RetryAfter = time.Duration(secs) * time.Second
		}
		return nil, se
	}
	return body, nil
}

func (c *Client) base() string {
	return strings.TrimSuffix(c.cfg.APIBase, "/") + "/" + strings.Trim(c.cfg.Group, "/")
}

func decodeJSON(body []byte) (any, error) {
	var v any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// ListPackages 列出一个仓库里的包（单页）。失败时返回空的一页。
func (c *Client) ListPackages(ctx context.Context, slug, typ string, page, pageSize int) (count int, results []map[string]any) {
	count, results, err := c.listPackages(ctx, slug, typ, page, pageSize)
	if err != nil {
		c.warnList(slug, typ, page, err)
		return 0, nil
	}
	return count, results
}

// warnList 记一条列包失败的告警。
func (c *Client) warnList(slug, typ string, page int, err error) {
	if errors.Is(err, errUnsupportedType) {
		c.log.Warn("制品仓：不支持的类型", "type", typ)
		return
	}
	c.log.Warn("制品仓：列包失败", "registry", slug, "page", page, "err", err)
}

// ListPackagesStrict 与 ListPackages 取同一页，但失败时把错误返回给调用的地方。
// 要把「取到的包」写成数据的地方用它：没有取到不能当成「没有包」
// （2026-12-21 在测试机上试运行时，热门制品统计没有带制品仓的凭据，两个仓库都列不到包，写进去的是 0）。
func (c *Client) ListPackagesStrict(ctx context.Context, slug, typ string, page, pageSize int) ([]map[string]any, error) {
	_, results, err := c.listPackages(ctx, slug, typ, page, pageSize)
	return results, err
}

var errUnsupportedType = errors.New("不支持的包类型")

func (c *Client) listPackages(ctx context.Context, slug, typ string, page, pageSize int) (count int, results []map[string]any, err error) {
	if !SupportedTypes[typ] {
		return 0, nil, fmt.Errorf("%w：%s", errUnsupportedType, typ)
	}
	if pageSize <= 0 {
		pageSize = c.cfg.PageSize
	}
	u := fmt.Sprintf("%s/%s/-/packages?type=%s&page=%d&page_size=%d", c.base(), url.PathEscape(slug),
		url.QueryEscape(typ), page, pageSize)
	body, err := c.get(ctx, u)
	if err != nil {
		return 0, nil, err
	}
	v, err := decodeJSON(body)
	if err != nil {
		return 0, nil, err
	}
	switch data := v.(type) {
	case []any:
		return len(data), toMaps(data), nil
	case map[string]any:
		results := firstList(data, "results", "data", "items")
		count := len(results)
		if n, ok := firstNumber(data, "count", "total"); ok {
			count = n
		}
		return count, toMaps(results), nil
	}
	return 0, nil, nil
}

// ListAllPackages 翻页取一个仓库里的全部包。任何一页取不到时，这一页按空的处理：调用方拿到的是残缺的清单，
// 或者什么也没有，分不出仓库里是真的没有包。要把取到的包写成数据的地方用 ListAllPackagesStrict。
//
// 与现行代码相同的几道保护：页数不超过 maxPages；第一页之后遇到空页，等 1 秒再取，最多重试 2 次；
// 某页不足一页时，等 0.5 秒再取一次同一页，结果更长就用新结果继续翻页。
func (c *Client) ListAllPackages(ctx context.Context, slug, typ string, maxPages int) []map[string]any {
	all, _ := c.listAllPackages(ctx, slug, typ, maxPages, false)
	return all
}

// ListAllPackagesStrict 与 ListAllPackages 取同样的几页，只是任何一页取不到时返回错误，不把「没有取到」当成「没有包」。
// 第一页取不到、或者第一页以后的某一页重试后仍取不到，都算错：这时手里的清单是残缺的，调用方不能把它当成仓库里全部的包
// （例如不能拿它去判断哪些行已经不在仓库里）。
func (c *Client) ListAllPackagesStrict(ctx context.Context, slug, typ string, maxPages int) ([]map[string]any, error) {
	return c.listAllPackages(ctx, slug, typ, maxPages, true)
}

func (c *Client) listAllPackages(ctx context.Context, slug, typ string, maxPages int, strict bool) ([]map[string]any, error) {
	var all []map[string]any
	seenPages := 0
	ps := c.cfg.PageSize
	// fetchPage 取第 n 页。strict 时取不到就返回错误；不然与 ListPackages 相同：记一条告警，按空的一页处理。
	fetchPage := func(n int) ([]map[string]any, error) {
		_, results, err := c.listPackages(ctx, slug, typ, n, ps)
		if err != nil {
			if strict {
				return nil, err
			}
			c.warnList(slug, typ, n, err)
			return nil, nil
		}
		return results, nil
	}
	for page := 1; page <= maxPages; page++ {
		results, err := fetchPage(page)
		if err != nil {
			return nil, err
		}
		if len(results) == 0 {
			if seenPages == 0 {
				break
			}
			ok := false
			for range 2 {
				c.cfg.Sleep(time.Second)
				if results, err = fetchPage(page); err != nil {
					return nil, err
				}
				if len(results) > 0 {
					ok = true
					break
				}
			}
			if !ok {
				break
			}
		}
		if len(results) < ps {
			c.cfg.Sleep(500 * time.Millisecond)
			recheck, err := fetchPage(page)
			if err != nil {
				return nil, err
			}
			if len(recheck) > len(results) {
				results = recheck
			} else {
				all = append(all, results...)
				break
			}
		}
		all = append(all, results...)
		seenPages++
	}
	return all, nil
}

// GetPackageDetail 取一个包的详情。详情接口在应答外面套了一层 {<类型>: {...}}，这里去掉外层。失败时返回空。
func (c *Client) GetPackageDetail(ctx context.Context, slug, typ, name string) map[string]any {
	d, err := c.PackageDetail(ctx, slug, typ, name)
	if err != nil {
		c.log.Warn("制品仓：取包详情失败", "registry", slug, "name", name, "err", err)
		return nil
	}
	return d
}

// PackageDetail 取一个包的详情，失败时返回错误（接口返回 404 时是 StatusError，调用方据此判断制品仓里有没有这个包）。
func (c *Client) PackageDetail(ctx context.Context, slug, typ, name string) (map[string]any, error) {
	if !SupportedTypes[typ] {
		return nil, fmt.Errorf("不支持的仓库类型 %s", typ)
	}
	u := fmt.Sprintf("%s/%s/-/packages/%s/%s", c.base(), url.PathEscape(slug), typ, url.PathEscape(name))
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	v, err := decodeJSON(body)
	if err != nil {
		return nil, fmt.Errorf("包详情的应答不是 JSON: %w", err)
	}
	data, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("包详情的应答不是一个对象")
	}
	if inner, ok := data[typ].(map[string]any); ok {
		return inner, nil
	}
	return data, nil
}

// VersionDetail 取一个包的一个版本的详情（版本详情接口「获取制品标签详情」：/{仓库名}/-/packages/{类型}/{包名}/-/tag/{版本}）。
// 应答的 JSON 原样解码后返回（外面套着 {<类型>: {...}} 时也不去掉），调用的地方自己看里面有什么字段。
// 接口返回不是 200 时返回 StatusError。
func (c *Client) VersionDetail(ctx context.Context, slug, typ, name, version string) (any, error) {
	if !SupportedTypes[typ] {
		return nil, fmt.Errorf("不支持的仓库类型 %s", typ)
	}
	u := fmt.Sprintf("%s/%s/-/packages/%s/%s/-/tag/%s", c.base(), url.PathEscape(slug), typ, url.PathEscape(name), url.PathEscape(version))
	body, err := c.get(ctx, u)
	if err != nil {
		return nil, err
	}
	v, err := decodeJSON(body)
	if err != nil {
		return nil, fmt.Errorf("版本详情的应答不是 JSON: %w", err)
	}
	return v, nil
}

// GetPackageTags 翻页取一个包的全部版本标签（详情只给前几个，这个接口给全量）。最多 100 页，每页 100 个。
func (c *Client) GetPackageTags(ctx context.Context, slug, typ, name string) []map[string]any {
	if !SupportedTypes[typ] {
		return nil
	}
	var all []map[string]any
	const pageSize = 100
	for page := 1; page <= 100; page++ {
		u := fmt.Sprintf("%s/%s/-/packages/%s/%s/-/tags?page=%d&page_size=%d",
			c.base(), url.PathEscape(slug), typ, url.PathEscape(name), page, pageSize)
		body, err := c.get(ctx, u)
		if err != nil {
			c.log.Warn("制品仓：取版本标签失败", "registry", slug, "name", name, "page", page, "err", err)
			break
		}
		v, err := decodeJSON(body)
		if err != nil {
			c.log.Warn("制品仓：版本标签的应答不是 JSON", "registry", slug, "name", name, "err", err)
			break
		}
		data, ok := v.(map[string]any)
		if !ok {
			break
		}
		tags := toMaps(anySlice(data[typ]))
		if len(tags) == 0 {
			break
		}
		all = append(all, tags...)
		if len(tags) < pageSize {
			break
		}
	}
	return all
}

// BuildWebURL 拼出网页端制品详情的地址。仓库名 conan 在网页地址里写成 Conan。
func BuildWebURL(cfg Config, slug, name, version string) string {
	display := slug
	if slug == "conan" {
		display = "Conan"
	}
	u := strings.TrimSuffix(cfg.WebBase, "/") + "/" + strings.Trim(cfg.Group, "/") + "/" + display + "/-/registries/" + name
	if version != "" {
		u += "/-/tag/" + version
	}
	return u
}

func toMaps(items []any) []map[string]any {
	var out []map[string]any
	for _, it := range items {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func anySlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// firstList 依次取各个键，返回第一个非空的列表。
func firstList(data map[string]any, keys ...string) []any {
	for _, k := range keys {
		if s := anySlice(data[k]); len(s) > 0 {
			return s
		}
	}
	return nil
}

// firstNumber 依次取各个键，返回第一个能当作整数的值。
func firstNumber(data map[string]any, keys ...string) (int, bool) {
	for _, k := range keys {
		if n, ok := AsInt(data[k]); ok && n != 0 {
			return n, true
		}
	}
	return 0, false
}

// AsInt 按现行代码的 int(x or 0) 取整数：数字直接取，字符串按十进制解析；都不是时 ok 为假。
func AsInt(v any) (int, bool) {
	switch n := v.(type) {
	case nil:
		return 0, false
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			f, ferr := n.Float64()
			if ferr != nil {
				return 0, false
			}
			return int(f), true
		}
		return int(i), true
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	case string:
		if strings.TrimSpace(n) == "" {
			return 0, false
		}
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil
	}
	return 0, false
}

// AsString 按现行代码的 str(x) 取文字；空值是空串。
func AsString(v any) string {
	switch s := v.(type) {
	case nil:
		return ""
	case string:
		return s
	case json.Number:
		return s.String()
	case bool:
		if s {
			return "True"
		}
		return "False"
	}
	return fmt.Sprint(v)
}

// AsMap 取一个对象；不是对象时返回空。
func AsMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}
