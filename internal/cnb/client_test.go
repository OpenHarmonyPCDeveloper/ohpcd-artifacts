package cnb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeCNB 是制品仓接口的替身：列包、包详情、版本标签三个接口。
type fakeCNB struct {
	pages    map[string][][]map[string]any // 仓库名 → 各页
	recheck  map[string][][]map[string]any // 仓库名 → 同一页第二次起取到的各页；没有就用 pages
	details  map[string]map[string]any     // 包名 → 详情里层的对象
	tags     map[string][]map[string]any   // 包名 → 标签接口的全量标签
	fail     map[string]bool               // 包名 → 详情返回 500
	failPage map[string]int                // 仓库名 → 列包时每次都回答 500 的页码
	pageHit  map[string]int                // 仓库名加页码 → 列包被调用的次数
}

func newFakeCNB() *fakeCNB {
	return &fakeCNB{
		pages: map[string][][]map[string]any{}, recheck: map[string][][]map[string]any{},
		details: map[string]map[string]any{}, tags: map[string][]map[string]any{},
		fail: map[string]bool{}, failPage: map[string]int{}, pageHit: map[string]int{},
	}
}

func (f *fakeCNB) hits(slug string) int {
	n := 0
	for k, v := range f.pageHit {
		if strings.HasPrefix(k, slug+" ") {
			n += v
		}
	}
	return n
}

func (f *fakeCNB) handler(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// /<组>/<仓库名>/-/packages[...]
	if len(parts) >= 4 && parts[2] == "-" && parts[3] == "packages" {
		slug := parts[1]
		if len(parts) == 4 {
			q := r.URL.Query()
			if q.Get("type") != slug {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			page := 1
			fmt.Sscan(q.Get("page"), &page)
			key := fmt.Sprintf("%s %d", slug, page)
			f.pageHit[key]++
			if f.failPage[slug] == page {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			pages := f.pages[slug]
			if _, ok := f.recheck[slug]; ok && f.pageHit[key] >= 2 {
				pages = f.recheck[slug]
			}
			if page > len(pages) {
				fmt.Fprint(w, `{"count":0,"results":[]}`)
				return
			}
			items := pages[page-1]
			b, _ := json.Marshal(map[string]any{"count": len(items), "results": items})
			w.Write(b)
			return
		}
		// 包名里可以带斜杠（openssl/3.3）：从第 6 段起都是包名。
		if len(parts) >= 8 && parts[len(parts)-2] == "-" && parts[len(parts)-1] == "tags" {
			name := strings.Join(parts[5:len(parts)-2], "/")
			b, _ := json.Marshal(map[string]any{parts[4]: f.tags[name]})
			w.Write(b)
			return
		}
		name := strings.Join(parts[5:], "/")
		if f.fail[name] {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		b, _ := json.Marshal(map[string]any{parts[4]: f.details[name]})
		w.Write(b)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func tag(name, pushAt string, pull int) map[string]any {
	return map[string]any{"name": name, "last_pusher": map[string]any{"nickname": "dev-" + name, "push_at": pushAt}, "pull_count": pull}
}

func testConfig(srv *httptest.Server) Config {
	cfg := Config{APIBase: srv.URL, Group: "g", WebBase: "https://cnb.cool", Username: "cnb", Token: "t",
		PageSize: 2, Timeout: 5 * time.Second}
	var slept []time.Duration
	cfg.Sleep = func(d time.Duration) { slept = append(slept, d) }
	return cfg
}

func items(names ...string) []map[string]any {
	var out []map[string]any
	for _, n := range names {
		out = append(out, map[string]any{"name": n, "description": "desc of " + n, "pull_count": 3})
	}
	return out
}

func TestListAllPackages(t *testing.T) {
	cases := []struct {
		name    string
		pages   [][]map[string]any
		recheck [][]map[string]any
		want    []string
		hits    int
	}{
		{"三页，最后一页不足", [][]map[string]any{items("a", "b"), items("c", "d"), items("e")}, nil, []string{"a", "b", "c", "d", "e"}, 4},
		{"第一页就空", [][]map[string]any{items()}, nil, nil, 1},
		{"正好满页后一页为空", [][]map[string]any{items("a", "b"), items()}, nil, []string{"a", "b"}, 4},
		{"短页复核更长", [][]map[string]any{items("a", "b"), items("c")}, [][]map[string]any{items("a", "b"), items("c", "d"), items()}, []string{"a", "b", "c", "d"}, 6},
	}
	for _, c := range cases {
		f := newFakeCNB()
		f.pages["pypi"] = c.pages
		if c.recheck != nil {
			f.recheck["pypi"] = c.recheck
		}
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		cfg := testConfig(srv)
		cfg.PageSize = 2
		client := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
		got := client.ListAllPackages(context.Background(), "pypi", "pypi", 400)
		srv.Close()
		var names []string
		for _, it := range got {
			names = append(names, AsString(it["name"]))
		}
		if !reflect.DeepEqual(names, c.want) {
			t.Errorf("%s: 得到 %v，要是 %v", c.name, names, c.want)
		}
		if f.hits("pypi") != c.hits {
			t.Errorf("%s: 列包被调用 %d 次，要是 %d 次", c.name, f.hits("pypi"), c.hits)
		}
	}
}

func TestListAllPackagesRetriesEmptyPage(t *testing.T) {
	// 第二页第一次取是空的（接口抖动），等一下再取就有了：应当继续翻页，不要把后面的页丢掉。
	f := newFakeCNB()
	f.pages["pypi"] = [][]map[string]any{items("a", "b"), items(), items()}
	f.recheck["pypi"] = [][]map[string]any{items("a", "b"), items("e", "f"), items()}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg := testConfig(srv)
	cfg.PageSize = 2
	client := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	got := client.ListAllPackages(context.Background(), "pypi", "pypi", 400)
	if len(got) != 4 {
		t.Fatalf("得到 %d 个包，要是 4 个（空页重试后应当继续）", len(got))
	}
}

func TestDetailAndTags(t *testing.T) {
	f := newFakeCNB()
	f.pages["pypi"] = [][]map[string]any{items("numpy", "small", "broken")}
	f.details["numpy"] = map[string]any{"package": "numpy", "desc": "numpy desc", "address": "https://pypi.cnb.cool/x",
		"pull_count": 100, "tag_total": 3, "tags": []any{tag("1.0", "2026-01-01T00:00:00Z", 1)}}
	f.tags["numpy"] = []map[string]any{tag("1.0", "2026-01-01T00:00:00Z", 1), tag("2.0", "2026-06-01T00:00:00Z", 5), tag("", "2026-01-15T00:00:00Z", 0)}
	f.details["small"] = map[string]any{"package": "small", "desc": "", "address": "",
		"tag_total": 2, "tags": []any{tag("3.0", "2026-05-01T00:00:00Z", 2), tag("2.0", "2026-05-02T00:00:00Z", 0)}}
	f.fail["broken"] = true
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg := testConfig(srv)
	client := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))

	out, err := SyncRegistry(context.Background(), client, cfg, "pypi", 2)
	if err != nil {
		t.Fatalf("列包不该出错：%v", err)
	}
	if out.Result.Pulled != 3 || out.Result.Skipped != 1 {
		t.Fatalf("结果 %+v：拉取要是 3、跳过要是 1", out.Result)
	}
	byName := map[string]Package{}
	for _, p := range out.Packages {
		byName[p.Name] = p
	}
	if got := len(byName["numpy"].Tags); got != 3 {
		t.Errorf("numpy 的标签应当换成全量的 3 个，得到 %d", got)
	}
	if byName["numpy"].Tags[0]["name"] != "2.0" {
		t.Errorf("标签应当按推送时间从新到旧排，第一个是 %v", byName["numpy"].Tags[0]["name"])
	}
	if got := byName["small"].Tags[0]["name"]; got != "2.0" {
		t.Errorf("small 的最新标签应当是推送时间晚的 2.0，得到 %v", got)
	}
	if len(byName["broken"].Tags) != 0 {
		t.Errorf("详情取失败的包不应当有标签")
	}

	rows, unnamed := PyRows(cfg, "pypi", out.Packages)
	// numpy 有一个没有名字的标签；broken 的详情取失败、也没有版本号：这两种都不写成行。
	if unnamed != 2 {
		t.Errorf("没有名字的标签应当有 2 个，得到 %d", unnamed)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.Name+"@"+r.Version)
	}
	want := []string{"numpy@2.0", "numpy@1.0", "small@2.0", "small@3.0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("行：%v，要是 %v", got, want)
	}
	if rows[0].PullCount != 5 || rows[0].Pusher != "dev-2.0" || rows[0].Summary != "numpy desc" || rows[0].RegistryAddr != "https://pypi.cnb.cool/x" {
		t.Errorf("numpy@2.0 的一行不对：%+v", rows[0])
	}
	if rows[0].WebURL != "https://cnb.cool/g/pypi/-/registries/numpy/-/tag/2.0" {
		t.Errorf("网页地址不对：%s", rows[0].WebURL)
	}
}

func TestSyncConan(t *testing.T) {
	f := newFakeCNB()
	f.pages["conan"] = [][]map[string]any{items("openssl/3.3", "llvm")}
	f.details["openssl/3.3"] = map[string]any{"package": "openssl/3.3", "desc": "tls", "pull_count": 9,
		"tags": []any{tag("3.3.1", "2026-02-01T00:00:00Z", 4)}}
	f.fail["llvm"] = true // 详情取不到的包跳过
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg := testConfig(srv)
	client := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	out, err := SyncRegistry(context.Background(), client, cfg, "conan", 2)
	if err != nil {
		t.Fatalf("列包不该出错：%v", err)
	}
	if out.Result.Pulled != 2 || out.Result.Skipped != 1 {
		t.Fatalf("结果 %+v", out.Result)
	}
	row, ok := MapToRegRow(cfg, "conan", out.Packages[0].ListItem, out.Packages[0].Detail)
	if !ok || row.Name != "openssl/3.3" || row.Version != "3.3.1" || row.Category != "network" || row.PullCount != 9 {
		t.Errorf("reg_packages 的一行不对：%+v ok=%v", row, ok)
	}
	if row.WebURL != "https://cnb.cool/g/Conan/-/registries/openssl/3.3/-/tag/3.3.1" {
		t.Errorf("网页地址不对：%s", row.WebURL)
	}
}

func TestClassify(t *testing.T) {
	cases := map[[2]string]string{
		{"ffmpeg/6.0", ""}:             "multimedia",
		{"llvm", "a compiler toolkit"}: "uncategorized",
		{"", ""}:                       DefaultCategory,
		{"foo", "uses OpenSSL"}:        "network",
		{"CMake", ""}:                  "build",
	}
	for in, want := range cases {
		if got := Classify(in[0], in[1]); got != want {
			t.Errorf("Classify(%q, %q) = %q，要是 %q", in[0], in[1], got, want)
		}
	}
}

func TestNoTokenMeansNoAuth(t *testing.T) {
	var gotAuth bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, gotAuth = r.BasicAuth()
		fmt.Fprint(w, `[]`)
	}))
	defer srv.Close()
	cfg := testConfig(srv)
	cfg.Token = ""
	c := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	c.ListPackages(context.Background(), "pypi", "pypi", 1, 2)
	if gotAuth {
		t.Error("没有令牌时不应当带认证信息")
	}
	if c.HasToken() {
		t.Error("HasToken 应当是假")
	}
}

// ListPackagesStrict 在接口失败时把错误交给调用的地方；ListPackages 照旧返回空的一页。
func TestListPackagesStrict(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := New(testConfig(srv), slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	if _, err := c.ListPackagesStrict(context.Background(), "pypi", "pypi", 1, 100); err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Errorf("应答 401 时应当返回带状态码的错误，得到 %v", err)
	}
	if n, res := c.ListPackages(context.Background(), "pypi", "pypi", 1, 100); n != 0 || res != nil {
		t.Errorf("ListPackages 照旧返回空的一页：%d %v", n, res)
	}
	if _, err := c.ListPackagesStrict(context.Background(), "pypi", "nope", 1, 100); err == nil {
		t.Error("不支持的类型也是错误")
	}
}

// 列包失败不能当成「仓库里没有包」。接口回答 401（令牌过期或不正确）时：严格的取法返回带状态码的错误，
// SyncRegistry 的结果里不带有任何包、写明列包失败；ListAllPackages 照旧返回空（它只给不把结果写成数据的地方用）。
func TestSyncRegistryListingUnauthorized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	cfg := testConfig(srv)
	c := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))
	out, err := SyncRegistry(context.Background(), c, cfg, "pypi", 2)
	var se StatusError
	if err == nil || !errors.As(err, &se) || se.Code != http.StatusUnauthorized {
		t.Fatalf("列包回答 401 时应当返回带状态码的错误，得到 %v", err)
	}
	if out.Result.Pulled != 0 || len(out.Packages) != 0 || !strings.HasPrefix(out.Result.Error, "list failed: ") {
		t.Errorf("结果里不该带有包，并且要写明列包失败：%+v，带了 %d 个包", out.Result, len(out.Packages))
	}
	if got := c.ListAllPackages(context.Background(), "pypi", "pypi", 400); got != nil {
		t.Errorf("ListAllPackages 照旧返回空，得到 %v", got)
	}
}

// 翻页到一半某一页取不到：严格的取法在重试用完以后返回错误，不交出手里残缺的清单；
// 不严格的取法照旧把这一页当成空的，交出前面的页。
func TestListAllPackagesStrictStopsAtFailedPage(t *testing.T) {
	f := newFakeCNB()
	f.pages["pypi"] = [][]map[string]any{items("a", "b"), items("c", "d"), items("e")}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	cfg := testConfig(srv)
	cfg.PageSize = 2
	client := New(cfg, slog.New(slog.NewTextHandler(&strings.Builder{}, nil)))

	// 都取得到时，两种取法的结果相同。
	strict, err := client.ListAllPackagesStrict(context.Background(), "pypi", "pypi", 400)
	if err != nil || len(strict) != 5 {
		t.Fatalf("都取得到时严格的取法应给出 5 个包：%v，%d 个", err, len(strict))
	}
	if loose := client.ListAllPackages(context.Background(), "pypi", "pypi", 400); len(loose) != 5 {
		t.Fatalf("不严格的取法应给出 5 个包，得到 %d 个", len(loose))
	}

	// 第 2 页每次都回答 500。
	f.failPage["pypi"] = 2
	before := f.pageHit["pypi 2"]
	got, err := client.ListAllPackagesStrict(context.Background(), "pypi", "pypi", 400)
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Fatalf("某一页重试后仍取不到时应当返回错误，得到 %v", err)
	}
	if got != nil {
		t.Errorf("出错时不该交出残缺的清单，得到 %v", got)
	}
	if tries := f.pageHit["pypi 2"] - before; tries != maxAttempts {
		t.Errorf("第 2 页应试满 %d 次才放弃，试了 %d 次", maxAttempts, tries)
	}
	if loose := client.ListAllPackages(context.Background(), "pypi", "pypi", 400); len(loose) != 2 {
		t.Errorf("不严格的取法照旧把取不到的一页当成空的，应给出前面的 2 个包，得到 %d 个", len(loose))
	}
}
