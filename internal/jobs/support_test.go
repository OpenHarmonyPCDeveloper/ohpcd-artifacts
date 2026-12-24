package jobs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/fetch"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

const supportListMD = `# 适配清单

| 序号 | 库名 | 版本号 | 是否需要迁移 | 最终成功日期 | 已适配 Python 版本 |
|---|---|---|---|---|---|
| 1 | numpy | 2.2.6 | 是 | 2026-01-02 | 3.12 |
| 2 | requests | 2.34.2 | 否 |  |  |
| 3 | numpy | 3.0 | 是 | 2027-01-01 |  |
| 4 | bad | 1.0 | maybe | 2026-01-01 |  |
| 5 | weird-date | 1.0 | 是 | 2026/01/01 |  |
| 6 | lxml | 5.0 | 是 | 2026-03-04 |  |
| 7 | reported | 1.0 | 是 | 2026-02-02 |  |
`

// newWebFake 是支持列表这一路用到的几个公开接口的替身。
type webFake struct {
	srv        *httptest.Server
	list       string // 上游清单的内容，测试里可以改
	searchHits int
	mu         sync.Mutex
	auth       map[string]string // 每个路径最近一次收到的 Authorization 头（没有就是空的）
}

func newWebFake(t *testing.T) *webFake {
	w := &webFake{list: supportListMD, auth: map[string]string{}}
	w.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		w.mu.Lock()
		w.auth[p] = r.Header.Get("Authorization")
		w.mu.Unlock()
		switch {
		case p == "/support_list.md":
			_, _ = rw.Write([]byte(w.list))
		case strings.HasPrefix(p, "/categories/"):
			switch strings.TrimPrefix(p, "/categories/") {
			case "ai-ml.json":
				_, _ = rw.Write([]byte(`[{"name":"numpy"},{"name":"not-in-list"}]`))
			case "web-network.json":
				_, _ = rw.Write([]byte(`[{"name":"requests"}]`))
			case "office.json":
				rw.WriteHeader(http.StatusInternalServerError) // 单个分类文件取不到：跳过
			default:
				_, _ = rw.Write([]byte(`[]`))
			}
		case p == "/search":
			w.searchHits++
			// total 写 1：翻完第一页就该停。
			_, _ = rw.Write([]byte(`{"total": 1, "objects": [
				{"package": {"name": "@ohos-ports/foo", "version": "1.0.0", "date": "2026-05-01T00:00:00Z"}},
				{"package": {"name": "@ohos-ports/bar-linux-arm-glibc", "version": "2.0.0", "date": "2026-05-02T00:00:00Z"}},
				{"package": {"name": "other-pkg", "version": "9.9.9", "date": "2026-05-03T00:00:00Z"}},
				{"package": {"name": ""}}
			]}`))
		case p == "/contents":
			_, _ = rw.Write([]byte(`[{"name":"README.md","type":"file"},
				{"name":"0-9.jsonl","type":"file","download_url":"` + w.srv.URL + `/data/0-9.jsonl"}]`))
		case p == "/data/0-9.jsonl":
			_, _ = rw.Write([]byte("{\"name\":\"left-pad\",\"version\":\"1.3.0\"}\nnot json\n{\"name\":\"@ohos-ports/foo\",\"version\":\"0.0.1\"}\n{\"name\":\"left-pad\",\"version\":\"2.0\"}\n"))
		case strings.HasPrefix(p, "/downloads/point/last-month/"):
			// 与 npm 的接口写法相同：一批只有 1 个包时回这个包自己的对象，没有数据时回 404；
			// 一批有多个包时按包名回一个对象，没有数据的包记为 null。
			names := strings.Split(strings.TrimPrefix(p, "/downloads/point/last-month/"), ",")
			if len(names) == 1 {
				if names[0] == "foo" {
					_, _ = rw.Write([]byte(`{"downloads": 10, "start": "2026-11-24", "end": "2026-12-23", "package": "foo"}`))
				} else {
					rw.WriteHeader(http.StatusNotFound)
				}
				break
			}
			parts := make([]string, 0, len(names))
			for _, n := range names {
				if n == "foo" {
					parts = append(parts, `"foo": {"downloads": 10, "package": "foo"}`)
				} else {
					parts = append(parts, strconv.Quote(n)+`: null`)
				}
			}
			_, _ = rw.Write([]byte("{" + strings.Join(parts, ",") + "}"))
		default:
			rw.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(w.srv.Close)
	return w
}

func TestParseSupportMarkdown(t *testing.T) {
	rows := ParseSupportMarkdown(supportListMD)
	if len(rows) != 5 {
		t.Fatalf("解析出 %d 行，要是 5 行（重名的 numpy、坏行 bad 不算）", len(rows))
	}
	if rows[0] != (PySupportRow{Name: "numpy", Version: "2.2.6", Flag: "是", SuccessDate: "2026-01-02", Category: "other"}) {
		t.Errorf("第一行不对：%+v", rows[0])
	}
	if rows[1].Name != "requests" || rows[1].SuccessDate != "" || rows[2].Name != "weird-date" || rows[2].SuccessDate != "" {
		t.Errorf("日期的写法不对时应当留空：%+v %+v", rows[1], rows[4])
	}
	if len(ParseSupportMarkdown("| 序号 | 库名 |\n|---|---|\n")) != 0 {
		t.Error("没有有效的行时应当是空的")
	}
}

// 上游页面在「已适配 Python 版本」之后又多了一列：只取前 5 列，多出的列不采集；
// 仍是旧写法（正好 5 列）的行照常解析；列数不够的行跳过。
// 上游 2026-12 加过一次列，平台后端只认正好 5 列的写法时同步因此失败了十天。
func TestParseSupportMarkdownWithOneMoreColumn(t *testing.T) {
	md := `| 序号 | 库名 | 版本号 | 是否需要迁移 | 最终成功日期 | 已适配 Python 版本 | 维护者 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | argon2-cffi-bindings | 25.1.0 | 是 | 2026-06-06 | 3.12 | someone |
| 2 | some-pkg | 1.0.0 | 否 |  | 3.12, 3.13 |  |
| 3 | old-shape | 2.0.0 | 是 | 2026-01-02 | | |
| 4 | too-few-cells | 1.0.0 | 是 |
`
	rows := ParseSupportMarkdown(md)
	want := []PySupportRow{
		{Name: "argon2-cffi-bindings", Version: "25.1.0", Flag: "是", SuccessDate: "2026-06-06", Category: "other"},
		{Name: "some-pkg", Version: "1.0.0", Flag: "否", Category: "other"},
		{Name: "old-shape", Version: "2.0.0", Flag: "是", SuccessDate: "2026-01-02", Category: "other"},
	}
	if len(rows) != len(want) {
		t.Fatalf("解析出 %d 行，要是 %d 行：%+v", len(rows), len(want), rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Errorf("第 %d 行不对：得到 %+v，要是 %+v", i+1, rows[i], want[i])
		}
	}
}

func TestNpmParsing(t *testing.T) {
	rows, total := ParseNPMSearchPage([]byte(`{"total": 7, "objects": [
		{"package": {"name": " @ohos-ports/a ", "version": "1.0.0", "date": "2026-05-01T00:00:00Z"}},
		{"package": {"name": "@ohos-ports/b-linux-arm-glibc", "version": "1"}},
		{"package": {"name": "x"}}]}`))
	if total != 7 || len(rows) != 3 {
		t.Fatalf("total=%d rows=%d", total, len(rows))
	}
	if rows[0].Name != "@ohos-ports/a" || rows[0].IsPlatformBinary != 0 || rows[0].PublishedAt != "2026-05-01T00:00:00Z" {
		t.Errorf("第一行不对：%+v", rows[0])
	}
	if rows[1].IsPlatformBinary != 1 || rows[1].Type != "adapted" || rows[2].Version != "" {
		t.Errorf("平台二进制包要认出来：%+v %+v", rows[1], rows[2])
	}
	if rows, total := ParseNPMSearchPage([]byte(`[]`)); rows != nil || total != 0 {
		t.Error("应答不是对象时按空页处理")
	}
	nv := ParseJSONLPackages("{\"name\":\"a\",\"version\":\"1\"}\n{\"name\":\"a\",\"version\":\"2\"}\n{\"version\":\"3\"}\nbad\n")
	if len(nv) != 1 || nv[0] != (NameVersion{Name: "a", Version: "1"}) {
		t.Errorf("jsonl 解析不对：%+v", nv)
	}
	for name, want := range map[string]bool{
		"@ohos-ports/xxx-linux-arm-glibc":   true,
		"@ohos-ports/xxx-openharmony-arm64": true,
		"@ohos-ports/xxx-linux-x64-glibc":   true,
		"@ohos-ports/xxx":                   false,
		"@ohos-ports/linux-arm64":           false, // 前面没有连字符
	} {
		if got := LooksPlatformBinary(name); got != want {
			t.Errorf("%s: 得到 %v，要是 %v", name, got, want)
		}
	}
}

func TestRunSupportEndToEnd(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	cfg := f.config()
	cfg.Support.ListURL = w.srv.URL + "/support_list.md"
	cfg.Support.CategoryBase = w.srv.URL + "/categories"
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = w.srv.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6"), pkg("gsd", "5.0.1")}

	// 先准备平台表的映像：制品仓里有 3 个包，其中 orphan 不在上游清单里；reported 是上报接口写进去的行。
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	old_ts := "2026-01-01T00:00:00Z"
	for _, r := range []struct{ name, version, uploaded, addr string }{
		{"numpy", "2.2.6", old_ts, ""},
		{"lxml", "5.0", "", "https://pypi.cnb.cool/x"},
		{"orphan", "1.0", old_ts, ""},
	} {
		if _, err := st.DB().Exec(`INSERT INTO py_packages (name, version, category, uploaded_at, registry_address, created_at, updated_at)
			VALUES (?, ?, 'utilities', NULLIF(?, ''), NULLIF(?, ''), ?, ?)`, r.name, r.version, r.uploaded, r.addr, old_ts, old_ts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DB().Exec(`INSERT INTO py_support (name, version, flag, category, source, first_seen, last_seen)
		VALUES ('reported', '0.1', '否', 'other', 'api_report', ?, ?)`, old_ts, old_ts); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO npm_packages (name, version, type, first_seen, last_seen)
		VALUES ('stale-pkg', '1.0', 'adapted', ?, ?)`, old_ts, old_ts); err != nil {
		t.Fatal(err)
	}
	st.Close()

	report, err := RunSupport(context.Background(), cfg, config.Secrets{RegistryToken: "t"}, f.paths, SupportOptions{}, f.log)
	if err != nil {
		t.Fatalf("support 出错：%v %v", err, report)
	}
	if report["ok"] != true || report["python_error"] != nil || report["npm_error"] != nil || report["hot_error"] != nil {
		t.Fatalf("三路都应当成功：%v", report)
	}
	py := report["python"].(map[string]int)
	if py["pulled"] != 5 || py["registry_only"] != 1 {
		t.Errorf("上游清单 5 行、补充 1 行：%v", py)
	}
	// 当日快照：6 行都是今天见到的；在制品仓里的是 numpy、lxml、orphan；无需迁移的是 requests、reported。
	if py["total"] != 6 || py["native"] != 3 || py["pure"] != 2 || py["in_progress"] != 1 || py["new_rows"] != 5 {
		t.Errorf("当日快照不对：%v", py)
	}

	st, err = OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	type row struct {
		version, flag, sdate, prev, cat, source string
	}
	want := map[string]row{
		"numpy":      {"2.2.6", "是", "2026-01-02", "", "ai-ml", "support_list"},
		"requests":   {"2.34.2", "否", "", "", "web-network", "support_list"},
		"weird-date": {"1.0", "是", "", "", "other", "support_list"},
		"lxml":       {"5.0", "是", "2026-03-04", "", "other", "support_list"},
		"reported":   {"1.0", "否", "", "", "other", "api_report"}, // 上报接口的行：标记与成功日期不被覆盖
		"orphan":     {"1.0", "是", "", "", "other", "registry_only"},
	}
	rows, err := st.DB().Query(`SELECT name, COALESCE(version,''), flag, COALESCE(success_date,''), COALESCE(prev_success_date,''), category, source
	    FROM py_support ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]row{}
	for rows.Next() {
		var name string
		var r row
		if err := rows.Scan(&name, &r.version, &r.flag, &r.sdate, &r.prev, &r.cat, &r.source); err != nil {
			t.Fatal(err)
		}
		got[name] = r
	}
	rows.Close()
	for name, w := range want {
		if got[name] != w {
			t.Errorf("%s: 得到 %+v，要是 %+v", name, got[name], w)
		}
	}
	if len(got) != len(want) {
		t.Errorf("python_support 的映像应当有 %d 行，得到 %d 行：%v", len(want), len(got), got)
	}

	// 成功日期变了：旧值记进 prev_success_date（第二次运行时把清单里的日期改掉）。
	npm := report["npm"].(map[string]int)
	if npm["pulled"] != 2 || npm["compatible_pulled"] != 2 || npm["adapted_total"] != 2 || npm["adapted_main"] != 1 ||
		npm["adapted_platform"] != 1 || npm["compatible"] != 1 || npm["new_adapted"] != 1 {
		t.Errorf("npm 的结果不对：%v", npm)
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM npm_packages WHERE type = 'adapted' AND name = 'stale-pkg'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("不在 @ohos-ports/ 范围里的适配行应当删掉：%v %d", err, n)
	}
	var version, typ string
	if err := st.DB().QueryRow(`SELECT COALESCE(version,''), type FROM npm_packages WHERE name = '@ohos-ports/foo'`).Scan(&version, &typ); err != nil || version != "1.0.0" || typ != "adapted" {
		t.Errorf("同一个包先按无需适配写入、再按适配写入，应当是适配的那一行：%v %s %s", err, version, typ)
	}
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM hot_packages_stats`).Scan(&n); err != nil || n != 3 {
		t.Errorf("热门制品统计应当写 3 行：%v %d", err, n)
	}
	var payload string
	if err := st.DB().QueryRow(`SELECT payload FROM hot_packages_stats WHERE repo = 'pypi'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(payload, `{"total_packages": 2, "packages_with_downloads": 2, "total_downloads": 4, "top50": [{"name": "numpy", "downloads": 2}`) {
		t.Errorf("pypi 的统计不对（键的顺序与写法要与 Python 的相同）：%s", payload)
	}
	if err := st.DB().QueryRow(`SELECT payload FROM hot_packages_stats WHERE repo = 'npm'`).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload, `"total_packages": 2, "month_total": 10, "coverage": "1/2"`) || !strings.Contains(payload, `"top50": [{"name": "foo", "downloads": 10}]`) {
		t.Errorf("npm 的统计不对：%s", payload)
	}
	if w.searchHits != 1 {
		t.Errorf("npm 搜索只取一页，取了 %d 次", w.searchHits)
	}
	var keys int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM support_sync_state WHERE key IN ('python_last_sync_at', 'npm_last_sync_at') AND value <> ''`).Scan(&keys); err != nil || keys != 2 {
		t.Errorf("两个状态键都应当写了：%v %d", err, keys)
	}
	last, err := st.LastRun("support")
	if err != nil || last.Status != "ok" {
		t.Errorf("运行记录不对：%v %+v", err, last)
	}

	// 第二次运行：orphan 已从制品仓下架，补充行随之删掉；清单里 numpy 的成功日期变了，旧值记进 prev_success_date。
	if _, err := st.DB().Exec(`DELETE FROM py_packages WHERE name = 'orphan'`); err != nil {
		t.Fatal(err)
	}
	st.Close()
	w.list = strings.Replace(supportListMD, "2026-01-02", "2026-06-07", 1)
	if _, err := RunSupport(context.Background(), cfg, config.Secrets{RegistryToken: "t"}, f.paths, SupportOptions{Only: "python"}, f.log); err != nil {
		t.Fatalf("第二次运行出错：%v", err)
	}
	st, err = OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM py_support WHERE source = 'registry_only'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("制品仓里没有的包，补充行应当删掉：%v %d", err, n)
	}
	var sdate, prev string
	if err := st.DB().QueryRow(`SELECT COALESCE(success_date,''), COALESCE(prev_success_date,'') FROM py_support WHERE name = 'numpy'`).
		Scan(&sdate, &prev); err != nil || sdate != "2026-06-07" || prev != "2026-01-02" {
		t.Errorf("成功日期变化时旧值要记下来：得到 %q %q（%v）", sdate, prev, err)
	}
}

func TestRunSupportFailures(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	cfg := f.config()
	// 上游清单取不到：这一路失败；npm 这一路照做；热门制品统计失败只记日志。整次运行记成失败。
	cfg.Support.ListURL = w.srv.URL + "/missing.md"
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = w.srv.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	report, err := RunSupport(context.Background(), cfg, config.Secrets{}, f.paths, SupportOptions{}, f.log)
	if err == nil || report["ok"] != false {
		t.Fatalf("清单取不到时这次运行应当失败：%v %v", err, report)
	}
	if report["python_error"] == nil || report["npm"] == nil {
		t.Errorf("清单这一路失败不影响 npm 这一路：%v", report)
	}
	st, _ := OpenStore(f.paths)
	defer st.Close()
	last, _ := st.LastRun("support")
	if last.Status != "failed" {
		t.Errorf("运行记录应当是失败：%+v", last)
	}
}

// 流水线把 GitHub 自动提供的令牌交给 support：列「无需适配清单」的目录（GitHub 的接口）时带上它，
// 访问别的地址（上游清单、分类文件、npm 的接口、清单的数据文件）时不带；没有给令牌时哪里都不带。
func TestRunSupportGitHubTokenOnlyToContentsHost(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	// 目录列表放在另一个主机上；清单的数据文件照旧从 w.srv 取。
	var mu sync.Mutex
	var apiAuth []string
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		mu.Lock()
		apiAuth = append(apiAuth, r.URL.Path+"|"+r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = rw.Write([]byte(`[{"name":"0-9.jsonl","type":"file","download_url":"` + w.srv.URL + `/data/0-9.jsonl"}]`))
	}))
	defer api.Close()
	cfg := f.config()
	cfg.Support.ListURL = w.srv.URL + "/support_list.md"
	cfg.Support.CategoryBase = w.srv.URL + "/categories"
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = api.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	run := func(sec config.Secrets) {
		t.Helper()
		if report, err := RunSupport(context.Background(), cfg, sec, f.paths, SupportOptions{}, f.log); err != nil {
			t.Fatalf("support 出错：%v %v", err, report)
		}
	}
	run(config.Secrets{RegistryToken: "t", GitHubToken: "test-gh-0123456789"})
	run(config.Secrets{RegistryToken: "t"})

	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/contents|Bearer test-gh-0123456789", "/contents|"}; strings.Join(apiAuth, ";") != strings.Join(want, ";") {
		t.Errorf("目录列表那一个主机收到的 Authorization 不对：%q", apiAuth)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var paths []string
	for p, a := range w.auth {
		paths = append(paths, p)
		if a != "" {
			t.Errorf("别的地址不该收到令牌：%s 收到 %q", p, a)
		}
	}
	for _, p := range []string{"/support_list.md", "/search", "/data/0-9.jsonl"} {
		if _, ok := w.auth[p]; !ok {
			t.Errorf("应当访问过 %s；访问过的路径：%v", p, paths)
		}
	}
}

// 上游页面一行都解析不出（页面的结构变了）：这一路以失败结束，不把「0 行」当成一次成功；
// npm 这一路照做；库里的行不动；状态文件里记成失败并带出原因。
func TestRunSupportEmptyListFails(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	cfg := f.config()
	cfg.Support.ListURL = w.srv.URL + "/support_list.md"
	cfg.Support.CategoryBase = w.srv.URL + "/categories"
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = w.srv.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	if _, err := RunSupport(context.Background(), cfg, config.Secrets{}, f.paths, SupportOptions{Only: "python"}, f.log); err != nil {
		t.Fatalf("先正常同步一次：%v", err)
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var before int
	// 上游清单的行来源记成 support_list（补充行记成 registry_only、上报的行记成 api_report）。
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM py_support WHERE source = 'support_list'`).Scan(&before); err != nil || before == 0 {
		t.Fatalf("先数一遍上游清单的行：%v %d", err, before)
	}

	// 页面换了一种表格：列数不够，一行都解析不出来。
	w.list = "| 库名 | 版本号 |\n|---|---|\n| numpy | 2.2.6 |\n"
	report, err := RunSupport(context.Background(), cfg, config.Secrets{}, f.paths, SupportOptions{}, f.log)
	if err == nil || report["ok"] != false {
		t.Fatalf("一行都解析不出时这次运行应当失败：%v %v", err, report)
	}
	if e, _ := report["python_error"].(string); !strings.Contains(e, "解析结果为空") {
		t.Errorf("失败的原因应当写明解析结果为空，得到 %q", e)
	}
	if report["npm"] == nil {
		t.Errorf("这一路失败不影响 npm 那一路：%v", report)
	}
	var after int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM py_support WHERE source = 'support_list'`).Scan(&after); err != nil || after != before {
		t.Errorf("失败的运行不应当改动库里的行：之前 %d 行，之后 %d 行（%v）", before, after, err)
	}
	last, _ := st.LastRun("support")
	if last.Status != "failed" {
		t.Errorf("运行记录应当是失败：%+v", last)
	}
	status, err := os.ReadFile(f.paths.StatusPath())
	if err != nil || !strings.Contains(string(status), `"last_result": "failed"`) {
		t.Errorf("状态文件里应当记成失败：%v %s", err, status)
	}
}

// 制品仓列不到包（例如没有带凭据，应答 401）：热门制品统计这一次不写，上一次的统计原样留着，
// 报告里写明原因；不把「没有取到」写成 0（2026-12-21 在测试机上试运行时发现的）。
func TestRunSupportHotListingFailsKeepsPreviousStats(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	f.listStatus = http.StatusUnauthorized
	cfg := f.config()
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = w.srv.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`INSERT INTO hot_packages_stats (repo, stats_date, payload, generated_at)
		VALUES ('pypi', '2026-12-20', '{"total_packages": 2}', '2026-12-20T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	st.Close()

	report, err := RunSupport(context.Background(), cfg, config.Secrets{}, f.paths, SupportOptions{Only: "npm"}, f.log)
	if err != nil || report["ok"] != true {
		t.Fatalf("热门制品统计失败只记进报告，这次运行本身照旧成功：%v %v", err, report)
	}
	if e, _ := report["hot_error"].(string); !strings.Contains(e, "制品仓 pypi 的第 1 页没有取到") || !strings.Contains(e, "HTTP 401") {
		t.Errorf("报告里应当写明哪一页没有取到：%q", report["hot_error"])
	}
	if report["hot"] != nil {
		t.Errorf("没有写统计时不应当有统计结果：%v", report["hot"])
	}
	st, err = OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var n int
	var payload string
	if err := st.DB().QueryRow(`SELECT COUNT(*), COALESCE(MAX(payload), '') FROM hot_packages_stats`).Scan(&n, &payload); err != nil || n != 1 || payload != `{"total_packages": 2}` {
		t.Errorf("上一次的统计应当原样留着、不添新行：%v %d %s", err, n, payload)
	}
}

// ── npm 下载量的成批查询 ──────────────────────────────────────────────

// npmDownloadsFake 是 npm 下载量接口的替身：记下每次请求带了几个包名，按 answer 回答。
type npmDownloadsFake struct {
	srv     *httptest.Server
	mu      sync.Mutex
	batches []int // 每次请求带的包名个数，按请求的先后
	calls   int
	answer  func(call int, names []string) (int, string)
}

func newNPMDownloadsFake(t *testing.T, answer func(call int, names []string) (int, string)) *npmDownloadsFake {
	f := &npmDownloadsFake{answer: answer}
	f.srv = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var names []string
		for _, n := range strings.Split(strings.TrimPrefix(r.URL.Path, "/downloads/point/last-month/"), ",") {
			if u, err := url.PathUnescape(n); err == nil {
				names = append(names, u)
			}
		}
		f.mu.Lock()
		f.calls++
		f.batches = append(f.batches, len(names))
		status, body := f.answer(f.calls, names)
		f.mu.Unlock()
		if status != http.StatusOK {
			rw.WriteHeader(status)
		}
		if body != "" {
			_, _ = rw.Write([]byte(body))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// npmAnswer 按 pkg-编号 回答（与 npm 的接口写法相同）：编号是偶数的包有数据，下载次数是 1000 - 编号；
// 奇数的没有数据。一批只有 1 个包时回这个包自己的对象，没有数据时回 404；一批有多个包时按包名回，没有数据的记为 null。
func npmAnswer(names []string) (int, string) {
	index := func(n string) int {
		i, err := strconv.Atoi(strings.TrimPrefix(n, "pkg-"))
		if err != nil {
			return 1
		}
		return i
	}
	if len(names) == 1 {
		if index(names[0])%2 == 0 {
			return http.StatusOK, fmt.Sprintf(`{"downloads": %d, "package": %q}`, 1000-index(names[0]), names[0])
		}
		return http.StatusNotFound, ""
	}
	parts := make([]string, 0, len(names))
	for _, n := range names {
		if index(n)%2 == 0 {
			parts = append(parts, fmt.Sprintf(`%q: {"downloads": %d, "package": %q}`, n, 1000-index(n), n))
		} else {
			parts = append(parts, fmt.Sprintf("%q: null", n))
		}
	}
	return http.StatusOK, "{" + strings.Join(parts, ",") + "}"
}

// runCollectNPMDownloads 准备一个库，里面有 n 个适配包（@ohos-ports/pkg-000 起），对 f 取一次下载量。
// 返回结果、记录下来的每一次等待。
func runCollectNPMDownloads(t *testing.T, f *npmDownloadsFake, n int) (ordered, []time.Duration) {
	t.Helper()
	fx := newFixture(t)
	st, err := OpenStore(fx.paths)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]NpmPkgRow, 0, n)
	for i := 0; i < n; i++ {
		rows = append(rows, NpmPkgRow{Name: npmScopePrefix + fmt.Sprintf("pkg-%03d", i), Version: "1.0.0", Type: "adapted"})
	}
	if err := UpsertNPMPackages(context.Background(), st, rows, store.UTC(time.Now())); err != nil {
		t.Fatal(err)
	}
	st.Close()

	c := fetch.New(30*time.Second, nil)
	var sleeps []time.Duration
	c.Sleep = func(d time.Duration) { sleeps = append(sleeps, d) }
	res, err := collectNPMDownloads(context.Background(), f.srv.URL+"/downloads/point/last-month", openStore(t, fx), c, fx.log)
	if err != nil {
		t.Fatal(err)
	}
	return res, sleeps
}

func openStore(t *testing.T, fx *fixture) *store.Store {
	t.Helper()
	st, err := OpenStore(fx.paths)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func orderedValue(o ordered, key string) any {
	for _, kv := range o {
		if kv.Key == key {
			return kv.Value
		}
	}
	return nil
}

// 几千个包只要几十次请求：每批最多 128 个包名，批与批之间等 1 秒；没有数据的包不计入。
func TestCollectNPMDownloadsUsesBulkQueries(t *testing.T) {
	f := newNPMDownloadsFake(t, func(_ int, names []string) (int, string) { return npmAnswer(names) })
	res, sleeps := runCollectNPMDownloads(t, f, 300)
	if got := fmt.Sprint(f.batches); got != "[128 128 44]" {
		t.Errorf("300 个包应当分成 128、128、44 个的三批：%s", got)
	}
	if got := orderedValue(res, "coverage"); got != "150/300" {
		t.Errorf("偶数编号的 150 个包有数据，coverage 应当是 150/300：%v", got)
	}
	want := 0
	for i := 0; i < 300; i += 2 {
		want += 1000 - i
	}
	if got := orderedValue(res, "month_total"); got != want {
		t.Errorf("month_total 应当是 %d：%v（类型 %T）", want, got, got)
	}
	top, _ := orderedValue(res, "top50").([]ordered)
	if len(top) != hotTopN {
		t.Fatalf("top50 应当有 %d 项：%d", hotTopN, len(top))
	}
	if first := fmt.Sprint(top[0]); first != "[{name pkg-000} {downloads 1000}]" {
		t.Errorf("排第一的应当是 pkg-000（下载次数 1000），名字不带范围：%s", first)
	}
	if last := fmt.Sprint(top[49]); last != "[{name pkg-098} {downloads 902}]" {
		t.Errorf("排第 50 的应当是 pkg-098（下载次数 902）：%s", last)
	}
	if len(sleeps) != 3 {
		t.Fatalf("三批请求以前各等一次，共 3 次：%v", sleeps)
	}
	for _, d := range sleeps {
		if d != npmBulkInterval {
			t.Errorf("没有被拒时只应当等批与批之间的 1 秒：%v", sleeps)
		}
	}
}

// 被拒（429）时等一会儿再试，每次等得比前一次久；取到以后数据是全的。
func TestCollectNPMDownloadsRetriesWhenRateLimited(t *testing.T) {
	f := newNPMDownloadsFake(t, func(call int, names []string) (int, string) {
		if call <= 2 {
			return http.StatusTooManyRequests, `{"error": "too many requests"}`
		}
		return npmAnswer(names)
	})
	res, sleeps := runCollectNPMDownloads(t, f, 3)
	if got := orderedValue(res, "coverage"); got != "2/3" {
		t.Errorf("前两次被拒、第三次取到，coverage 应当是 2/3：%v", got)
	}
	if f.calls != 3 {
		t.Errorf("应当一共请求 3 次：%d", f.calls)
	}
	want := []time.Duration{time.Second, 30 * time.Second, 60 * time.Second}
	if fmt.Sprint(sleeps) != fmt.Sprint(want) {
		t.Errorf("等待应当是批前 1 秒、被拒后 30 秒、再被拒后 60 秒：%v", sleeps)
	}
}

// 一直被拒：试满次数以后这一批这一次不记，不再往下拆（拆小了也一样被拒），也不会没完没了地等。
func TestCollectNPMDownloadsGivesUpAfterRetries(t *testing.T) {
	f := newNPMDownloadsFake(t, func(_ int, _ []string) (int, string) { return http.StatusTooManyRequests, "" })
	res, sleeps := runCollectNPMDownloads(t, f, 2)
	if got := orderedValue(res, "coverage"); got != "0/2" {
		t.Errorf("一直被拒时没有数据，coverage 应当是 0/2：%v", got)
	}
	if f.calls != npmBulkAttempts || fmt.Sprint(f.batches) != "[2 2 2 2 2]" {
		t.Errorf("应当对同一批请求 %d 次、不拆批：%d 次，各次带的包数 %v", npmBulkAttempts, f.calls, f.batches)
	}
	want := []time.Duration{time.Second, 30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second}
	if fmt.Sprint(sleeps) != fmt.Sprint(want) {
		t.Errorf("每次被拒后的等待应当加倍：%v", sleeps)
	}
}

// npm 认为请求本身不对（这里用 400 代表）：不重试，把这一批拆成两半分别再取；
// 拆到只剩 1 个包还取不到（404）时，这个包当它没有数据，别的包照常有数据。
func TestCollectNPMDownloadsSplitsRejectedBatch(t *testing.T) {
	f := newNPMDownloadsFake(t, func(_ int, names []string) (int, string) {
		hasPoison := false
		for _, n := range names {
			hasPoison = hasPoison || n == "poison"
		}
		if hasPoison && len(names) > 1 {
			return http.StatusBadRequest, `{"error": "scoped packages are not currently supported in bulk lookups"}`
		}
		return npmAnswer(names)
	})
	fx := newFixture(t)
	st := openStore(t, fx)
	rows := []NpmPkgRow{
		{Name: npmScopePrefix + "pkg-000", Type: "adapted"}, {Name: npmScopePrefix + "pkg-001", Type: "adapted"},
		{Name: npmScopePrefix + "pkg-002", Type: "adapted"}, {Name: npmScopePrefix + "pkg-004", Type: "adapted"},
		{Name: npmScopePrefix + "poison", Type: "adapted"},
	}
	if err := UpsertNPMPackages(context.Background(), st, rows, store.UTC(time.Now())); err != nil {
		t.Fatal(err)
	}
	c := fetch.New(30*time.Second, nil)
	var sleeps []time.Duration
	c.Sleep = func(d time.Duration) { sleeps = append(sleeps, d) }
	res, err := collectNPMDownloads(context.Background(), f.srv.URL+"/downloads/point/last-month", st, c, fx.log)
	if err != nil {
		t.Fatal(err)
	}
	// pkg-000、pkg-002、pkg-004 有数据；pkg-001 是 null；poison 拆到单独一个时是 404。
	if got := fmt.Sprint(f.batches); got != "[5 2 3 1 2 1 1]" {
		t.Errorf("被拒的批次应当拆成两半再取，各次请求带的包数应当是 [5 2 3 1 2 1 1]：%s", got)
	}
	if got := orderedValue(res, "coverage"); got != "3/5" {
		t.Errorf("coverage 应当是 3/5：%v", got)
	}
	if got := orderedValue(res, "month_total"); got != 1000+998+996 {
		t.Errorf("month_total 应当是 %d：%v", 1000+998+996, got)
	}
	for _, d := range sleeps {
		if d != npmBulkInterval {
			t.Errorf("请求本身不对时不重试，只有每次请求以前的 1 秒：%v", sleeps)
		}
	}
}

// 只有 1 个适配包时一批只有 1 个包名，npm 回的是这个包自己的对象（不是按包名的映射）。
func TestCollectNPMDownloadsSinglePackage(t *testing.T) {
	f := newNPMDownloadsFake(t, func(_ int, names []string) (int, string) { return npmAnswer(names) })
	res, _ := runCollectNPMDownloads(t, f, 1)
	if got := orderedValue(res, "coverage"); got != "1/1" || orderedValue(res, "month_total") != 1000 {
		t.Errorf("单个包的应答是它自己的对象，应当读出 1/1 与 1000：coverage %v，month_total %v", got, orderedValue(res, "month_total"))
	}
}
