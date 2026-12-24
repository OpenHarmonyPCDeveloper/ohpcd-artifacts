package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/fetch"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// fetchSleep 是取数时等待用的函数；测试时换成不等待的实现。
var fetchSleep = time.Sleep

// support 这件事：上游适配清单与 npm 清单每天同步一次，写平台表的映像，末尾做一次热门制品统计。
// 做法、顺序、失败时的处理都照平台后端现在的 collector/support_sync.py 与 collector/hot_packages.py。

// SupportOptions 是 support 这件事的选项。
type SupportOptions struct {
	Only string // 空：两个源都做；python 或 npm：只做其中一个。热门制品统计总会做
}

// ── 解析（纯函数） ──────────────────────────────────────────────────

// PySupportRow 是上游适配清单的一行。
type PySupportRow struct {
	Name        string
	Version     string // 可能是空，也可能是约束写法（如 ">=11.0.0"），原样保存
	Flag        string // 是 | 否
	SuccessDate string // YYYY-MM-DD；不是这个写法时为空
	Category    string // 8 个分类之一，取不到时是 other
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ParseSupportMarkdown 解析上游适配清单的表格：前 5 列逐字（序号、库名、版本号、是否需要迁移、最终成功日期），
// 之后的列不取。跳过表头、分隔行、坏行；同一个库名出现多次时保留第一行。
func ParseSupportMarkdown(md string) []PySupportRow {
	var rows []PySupportRow
	seen := map[string]bool{}
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) < 5 {
			continue
		}
		for i := range cells[:5] {
			cells[i] = strings.TrimSpace(cells[i])
		}
		name, version, flag, sdate := cells[1], cells[2], cells[3], cells[4]
		if name == "" || (flag != "是" && flag != "否") {
			continue
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		if !dateRe.MatchString(sdate) {
			sdate = ""
		}
		rows = append(rows, PySupportRow{Name: name, Version: version, Flag: flag, SuccessDate: sdate, Category: "other"})
	}
	return rows
}

// platformBinaryRe 匹配平台二进制变体包的后缀：-<系统>-<CPU>[-libc…]，
// 如 -openharmony-arm64、-linux-arm-glibc、-linux-x64-glibc、-android-arm64。
var platformBinaryRe = regexp.MustCompile(
	`-(?:openharmony|android|darwin|freebsd|linux|win32|windows|sunos)-` +
		`(?:arm64|x64|ia32|arm|armv7l|armv7|mips|riscv64|loongarch64|ppc64|s390x)` +
		`(?:-[a-z0-9_.]+)*$`)

// LooksPlatformBinary 判断 npm 包名是不是平台二进制变体包。
func LooksPlatformBinary(name string) bool { return platformBinaryRe.MatchString(name) }

// NpmPkgRow 是将要写进 npm_packages 的一行。
type NpmPkgRow struct {
	Name             string
	Version          string
	Type             string // adapted | compatible
	IsPlatformBinary int
	PublishedAt      string
}

// ParseNPMSearchPage 解析 npm 搜索接口的一页：objects[].package = {name, version, date}。
func ParseNPMSearchPage(data []byte) ([]NpmPkgRow, int) {
	var page struct {
		Total   int `json:"total"`
		Objects []struct {
			Package struct {
				Name    string `json:"name"`
				Version string `json:"version"`
				Date    string `json:"date"`
			} `json:"package"`
		} `json:"objects"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, 0
	}
	rows := make([]NpmPkgRow, 0, len(page.Objects))
	for _, o := range page.Objects {
		name := strings.TrimSpace(o.Package.Name)
		if name == "" {
			continue
		}
		binary := 0
		if LooksPlatformBinary(name) {
			binary = 1
		}
		rows = append(rows, NpmPkgRow{Name: name, Version: o.Package.Version, Type: "adapted",
			IsPlatformBinary: binary, PublishedAt: o.Package.Date})
	}
	return rows, page.Total
}

// NameVersion 是无需适配清单里的一个包。
type NameVersion struct {
	Name    string
	Version string
}

// ParseJSONLPackages 解析无需适配清单的一个文件：每行 {"name":"a","version":"4.0.8"}。同一个文件里重名时保留第一个。
func ParseJSONLPackages(text string) []NameVersion {
	var out []NameVersion
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var obj struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			continue
		}
		name := strings.TrimSpace(obj.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, NameVersion{Name: name, Version: obj.Version})
	}
	return out
}

// ── 取数 ────────────────────────────────────────────────────────────

var categoryKeys = []string{"ai-ml", "data-science", "database", "dev-test", "office", "other", "system-cloud", "web-network"}

// FetchCategoryMap 取 8 个分类文件，合成「包名 → 分类」。单个文件取不到只记一条警告并跳过。
func FetchCategoryMap(ctx context.Context, c *fetch.Client, base string, log *slog.Logger) map[string]string {
	mapping := map[string]string{}
	for _, cat := range categoryKeys {
		body, err := c.Get(ctx, base+"/"+cat+".json", nil)
		if err == nil {
			var entries []struct {
				Name string `json:"name"`
			}
			if err = json.Unmarshal(body, &entries); err == nil {
				for _, e := range entries {
					if e.Name != "" {
						mapping[e.Name] = cat
					}
				}
			}
		}
		if err != nil {
			log.Warn("分类文件取不到，跳过", "category", cat, "err", err)
		}
		c.Sleep(300 * time.Millisecond)
	}
	return mapping
}

const (
	npmPageSize    = 250
	npmMaxPages    = 100
	npmSearchText  = `"@ohos-ports"`
	npmScopePrefix = "@ohos-ports/"
)

// FetchNPMAdapted 翻页取 npm 搜索接口的全部结果，只留 @ohos-ports/ 这个范围的包。
func FetchNPMAdapted(ctx context.Context, c *fetch.Client, searchURL string, log *slog.Logger) ([]NpmPkgRow, error) {
	var rows []NpmPkgRow
	seen := map[string]bool{}
	for page := 0; page < npmMaxPages; page++ {
		q := url.Values{"text": {npmSearchText}, "size": {strconv.Itoa(npmPageSize)}, "from": {strconv.Itoa(page * npmPageSize)}}
		body, err := c.Get(ctx, searchURL, q)
		if err != nil {
			return nil, err
		}
		got, total := ParseNPMSearchPage(body)
		for _, r := range got {
			// 引号搜索仍会混进别的包，这里只认 @ohos-ports/ 开头的。
			if !strings.HasPrefix(r.Name, npmScopePrefix) || seen[r.Name] {
				continue
			}
			seen[r.Name] = true
			rows = append(rows, r)
		}
		if len(got) == 0 || (page+1)*npmPageSize >= total {
			break
		}
		if page+1 >= npmMaxPages {
			log.Warn("npm 搜索到了页数上限，提前停止", "pages", npmMaxPages)
			break
		}
		c.Sleep(800 * time.Millisecond)
	}
	return rows, nil
}

// FetchNPMCompatible 取无需适配清单：先取目录列表，再逐个取里面的 .jsonl 文件。跨文件去重。
func FetchNPMCompatible(ctx context.Context, c *fetch.Client, contentsURL, rawBase string) ([]NameVersion, error) {
	body, err := c.Get(ctx, contentsURL, nil)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Name        string `json:"name"`
		Type        string `json:"type"`
		DownloadURL string `json:"download_url"`
	}
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("无需适配清单的目录列表读不了: %w", err)
	}
	var out []NameVersion
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Type != "file" || !strings.HasSuffix(e.Name, ".jsonl") {
			continue
		}
		u := e.DownloadURL
		if u == "" {
			u = rawBase + "/" + e.Name
		}
		raw, err := c.Get(ctx, u, nil)
		if err != nil {
			return nil, err
		}
		for _, nv := range ParseJSONLPackages(string(raw)) {
			if !seen[nv.Name] {
				seen[nv.Name] = true
				out = append(out, nv)
			}
		}
	}
	return out, nil
}

// ── 写平台表的映像 ──────────────────────────────────────────────────

const (
	StatePythonLastSync = "python_last_sync_at"
	StateNPMLastSync    = "npm_last_sync_at"
)

func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// UpsertPythonSupport 按包名写入 python_support 的映像。已有行的来源是上报接口（api_report）时，
// 「是否需要迁移」与「最终成功日期」不被覆盖；成功日期变了时把旧值记进 prev_success_date；
// 分类新值是 other 时保留旧值。
func UpsertPythonSupport(ctx context.Context, st *store.Store, rows []PySupportRow, now string) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO py_support
            (name, version, flag, success_date, category, first_seen, last_seen)
          VALUES (?, ?, ?, ?, ?, ?, ?)
          ON CONFLICT(name) DO UPDATE SET
            version = excluded.version,
            flag = CASE WHEN py_support.source = 'api_report' THEN py_support.flag ELSE excluded.flag END,
            prev_success_date = CASE
                WHEN py_support.source != 'api_report' AND excluded.success_date IS NOT NULL
                 AND py_support.success_date IS NOT NULL
                 AND excluded.success_date != py_support.success_date
                THEN py_support.success_date ELSE py_support.prev_success_date END,
            success_date = CASE WHEN py_support.source = 'api_report' THEN py_support.success_date ELSE excluded.success_date END,
            category = CASE WHEN excluded.category != 'other' THEN excluded.category ELSE py_support.category END,
            last_seen = excluded.last_seen`,
			r.Name, nullString(r.Version), r.Flag, nullString(r.SuccessDate), r.Category, now, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MergeRegistryOnly 把「制品仓里有、上游清单里没有」的包补进 python_support 的映像（来源记成 registry_only），
// 再删掉制品仓里已经没有的补充行。返回补进去的行数。
func MergeRegistryOnly(ctx context.Context, st *store.Store, catMap map[string]string, now string) (int, error) {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT pp.name, pp.version FROM py_packages pp
	    WHERE NOT EXISTS (SELECT 1 FROM py_support ps WHERE ps.name = pp.name)`)
	if err != nil {
		return 0, err
	}
	type nv struct{ name, version string }
	var missing []nv
	for rows.Next() {
		var v sql.NullString
		var n nv
		if err := rows.Scan(&n.name, &v); err != nil {
			rows.Close()
			return 0, err
		}
		n.version = v.String
		missing = append(missing, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, m := range missing {
		cat := catMap[m.name]
		if cat == "" {
			cat = "other"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO py_support
            (name, version, flag, success_date, category, source, first_seen, last_seen)
          VALUES (?, ?, '是', NULL, ?, 'registry_only', ?, ?)
          ON CONFLICT(name) DO UPDATE SET version = excluded.version, last_seen = excluded.last_seen`,
			m.name, nullString(m.version), cat, now, now); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM py_support WHERE source = 'registry_only'
	    AND name NOT IN (SELECT name FROM py_packages)`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(missing), nil
}

// inRegistrySQL 是「在制品仓里」的判据，与查询侧相同：python_packages 里有同名的行，
// 且上传时间或仓库地址至少一个非空。
const inRegistrySQL = `EXISTS (SELECT 1 FROM py_packages pp WHERE pp.name = ps.name
    AND (pp.uploaded_at IS NOT NULL OR pp.registry_address IS NOT NULL))`

// WritePythonDaily 重算并覆盖当日的快照，只统计今天见到过的行。日期取世界时。
func WritePythonDaily(ctx context.Context, st *store.Store, today string) (map[string]int, error) {
	_, err := st.DB().ExecContext(ctx, `INSERT INTO py_support_daily
        (date, total, native, pure, in_progress, new_rows, newly_succeeded)
      SELECT ?,
        COUNT(*),
        COALESCE(SUM(CASE WHEN ps.flag = '是' AND `+inRegistrySQL+` THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN ps.flag = '否' THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN ps.flag = '是' AND NOT `+inRegistrySQL+` THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN ps.first_seen >= ? THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN ps.flag = '是' AND ps.success_date = ? THEN 1 ELSE 0 END), 0)
      FROM py_support ps WHERE ps.last_seen >= ?
      ON CONFLICT(date) DO UPDATE SET total = excluded.total, native = excluded.native,
        pure = excluded.pure, in_progress = excluded.in_progress,
        new_rows = excluded.new_rows, newly_succeeded = excluded.newly_succeeded`,
		today, today, today, today)
	if err != nil {
		return nil, err
	}
	return dailyRow(ctx, st, `SELECT total, native, pure, in_progress, new_rows, newly_succeeded
	    FROM py_support_daily WHERE date = ?`, today,
		"total", "native", "pure", "in_progress", "new_rows", "newly_succeeded")
}

// UpsertNPMPackages 按包名写入 npm_packages 的映像：同名时后写的优先（适配包后写）；
// 发布时间新值为空时保留旧值。写完以后删掉不在 @ohos-ports/ 范围里的「适配」行。
func UpsertNPMPackages(ctx context.Context, st *store.Store, rows []NpmPkgRow, now string) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO npm_packages
            (name, version, type, is_platform_binary, published_at, first_seen, last_seen)
          VALUES (?, ?, ?, ?, ?, ?, ?)
          ON CONFLICT(name) DO UPDATE SET
            version = excluded.version,
            type = excluded.type,
            is_platform_binary = excluded.is_platform_binary,
            published_at = COALESCE(excluded.published_at, npm_packages.published_at),
            last_seen = excluded.last_seen`,
			r.Name, nullString(r.Version), r.Type, r.IsPlatformBinary, nullString(r.PublishedAt), now, now); err != nil {
			return err
		}
	}
	// 大小写要分清，所以不用 LIKE（SQLite 的 LIKE 不分大小写）。
	if _, err := tx.ExecContext(ctx, `DELETE FROM npm_packages
	    WHERE type = 'adapted' AND substr(name, 1, ?) <> ?`, len(npmScopePrefix), npmScopePrefix); err != nil {
		return err
	}
	return tx.Commit()
}

// WriteNPMDaily 重算并覆盖当日的 npm 快照，只统计今天见到过的行。
func WriteNPMDaily(ctx context.Context, st *store.Store, today string) (map[string]int, error) {
	_, err := st.DB().ExecContext(ctx, `INSERT INTO npm_daily
        (date, adapted_total, adapted_main, adapted_platform, compatible, new_adapted)
      SELECT ?,
        COALESCE(SUM(CASE WHEN type = 'adapted' THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN type = 'adapted' AND is_platform_binary = 0 THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN type = 'adapted' AND is_platform_binary = 1 THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN type = 'compatible' THEN 1 ELSE 0 END), 0),
        COALESCE(SUM(CASE WHEN type = 'adapted' AND is_platform_binary = 0 AND first_seen >= ? THEN 1 ELSE 0 END), 0)
      FROM npm_packages WHERE last_seen >= ?
      ON CONFLICT(date) DO UPDATE SET adapted_total = excluded.adapted_total,
        adapted_main = excluded.adapted_main, adapted_platform = excluded.adapted_platform,
        compatible = excluded.compatible, new_adapted = excluded.new_adapted`,
		today, today, today)
	if err != nil {
		return nil, err
	}
	return dailyRow(ctx, st, `SELECT adapted_total, adapted_main, adapted_platform, compatible, new_adapted
	    FROM npm_daily WHERE date = ?`, today, "adapted_total", "adapted_main", "adapted_platform", "compatible", "new_adapted")
}

func dailyRow(ctx context.Context, st *store.Store, query, date string, keys ...string) (map[string]int, error) {
	out := map[string]int{}
	cols := make([]any, len(keys))
	ptrs := make([]any, len(keys))
	for i := range keys {
		ptrs[i] = &cols[i]
	}
	if err := st.DB().QueryRowContext(ctx, query, date).Scan(ptrs...); err != nil {
		return nil, err
	}
	for i, v := range cols {
		if n, ok := v.(int64); ok {
			out[keys[i]] = int(n)
		}
	}
	return out, nil
}

// SetSyncState 写 support_sync_state 的映像里的一个键。
func SetSyncState(ctx context.Context, st *store.Store, key, value string) error {
	_, err := st.DB().ExecContext(ctx, `INSERT INTO support_sync_state (key, value) VALUES (?, ?)
	    ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// syncStateNow 是写进 support_sync_state 的时刻，写法与旧采集相同：Python 的 str(datetime)，
// 如 2026-12-20 18:12:20.259348+00:00（微秒是 0 时不写）。这一列是文字，接口把原样带给前端，
// 所以接管前后写法要一样。
func syncStateNow() string {
	now := time.Now().UTC()
	s := now.Format("2006-01-02 15:04:05")
	if us := now.Nanosecond() / 1000; us != 0 {
		s += fmt.Sprintf(".%06d", us)
	}
	return s + "+00:00"
}

// ── 热门制品 ────────────────────────────────────────────────────────

const (
	hotTopN        = 50
	hotCNBPageSize = 100

	// npm 下载量的成批查询。npm 的接口对逐个包的连续请求限流（被拒时回答 429）；成批查询一次请求可以带
	// 最多 128 个包名（npm 官方文档写明的上限，带范围的包名不支持），所以几千个包只要几十次请求。
	npmBulkMaxNames  = 128              // 一批最多带多少个包名
	npmBulkMaxURL    = 4000             // 一批的包名连同分隔逗号合计最多多少字节（地址太长会被拒绝）
	npmBulkInterval  = time.Second      // 相邻两批请求之间等多久
	npmBulkAttempts  = 5                // 一批被拒或出错时最多请求几次，每次比前一次等得久
	npmBulkRetryWait = 30 * time.Second // 第 2 次请求以前等多久；以后每次加倍
)

// CollectHotPackages 采集三个仓的统计并写 hot_packages_stats 的映像：pypi 与 conan 取制品仓的列包接口，
// npm 逐个包取上个月的下载次数。返回写进去的三段统计。
func CollectHotPackages(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store, c *fetch.Client, log *slog.Logger) (map[string]any, error) {
	ccfg := cnb.Config{
		APIBase: cfg.Registry.APIBase, Group: cfg.Registry.Group, WebBase: cfg.Registry.WebBase,
		Username: firstNonEmpty(sec.RegistryUser, cfg.Registry.Username), Token: sec.RegistryToken, Timeout: 30 * time.Second,
	}
	client := cnb.New(ccfg, log)
	defer client.CloseIdleConnections()

	// 列包失败时返回错误，不把「没有取到」写成「没有包」（2026-12-21 在测试机上试运行时发现：
	// 没有带制品仓的凭据，两个仓库都列不到包，统计里写的是 0）。
	listCNB := func(slug, typ string) (ordered, error) {
		var items []map[string]any
		for page := 1; page <= 200; page++ {
			batch, err := client.ListPackagesStrict(ctx, slug, typ, page, hotCNBPageSize)
			if err != nil {
				return nil, fmt.Errorf("制品仓 %s 的第 %d 页没有取到：%w", slug, page, err)
			}
			if len(batch) == 0 {
				break
			}
			items = append(items, batch...)
			// 列包接口的 count 是当前页的条数，所以按「不足一页」判断结束。
			if len(batch) < hotCNBPageSize {
				break
			}
		}
		total, withDownloads := 0, 0
		for _, it := range items {
			n, _ := cnb.AsInt(it["pull_count"])
			total += n
			if n > 0 {
				withDownloads++
			}
		}
		return ordered{{"total_packages", len(items)}, {"packages_with_downloads", withDownloads},
			{"total_downloads", total}, {"top50", hotTop(items)}}, nil
	}
	pypi, err := listCNB("pypi", "pypi")
	if err != nil {
		return nil, err
	}
	conan, err := listCNB("Conan", "conan")
	if err != nil {
		return nil, err
	}
	npm, err := collectNPMDownloads(ctx, cfg.Support.NpmDownloadsBase, st, c, log)
	if err != nil {
		return nil, err
	}

	generated := store.UTC(time.Now())
	statsDate := time.Now().Format("2006-01-02") // 服务器本地的日期，与现在相同
	out := map[string]any{"generated_at": generated, "pypi": pypi, "conan": conan, "npm": npm}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, repo := range []string{"pypi", "conan", "npm"} {
		if _, err := tx.ExecContext(ctx, `INSERT INTO hot_packages_stats (repo, stats_date, payload, generated_at)
		    VALUES (?, ?, ?, ?) ON CONFLICT(repo) DO UPDATE SET stats_date = excluded.stats_date,
		    payload = excluded.payload, generated_at = excluded.generated_at`,
			repo, statsDate, pythonJSON(out[repo]), generated); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	log.Info("热门制品统计已写")
	return out, nil
}

// hotTop 按拉取次数从多到少取前 50 个；次数相同的保持原来的顺序。
func hotTop(items []map[string]any) []ordered {
	sorted := append([]map[string]any(nil), items...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, _ := cnb.AsInt(sorted[i]["pull_count"])
		b, _ := cnb.AsInt(sorted[j]["pull_count"])
		return a > b
	})
	if len(sorted) > hotTopN {
		sorted = sorted[:hotTopN]
	}
	out := make([]ordered, 0, len(sorted))
	for _, it := range sorted {
		n, _ := cnb.AsInt(it["pull_count"])
		out = append(out, ordered{{"name", cnb.AsString(it["name"])}, {"downloads", n}})
	}
	return out
}

// ordered 是保持顺序的键值对：写成 JSON 时键的顺序与 Python 的字典相同。
type ordered []struct {
	Key   string
	Value any
}

// pythonJSON 按 Python 的 json.dumps(ensure_ascii=False) 的样子输出：键与值之间是「, 」，没有别的空格。
func pythonJSON(v any) string {
	var b strings.Builder
	writePythonJSON(&b, v)
	return b.String()
}

func writePythonJSON(b *strings.Builder, v any) {
	switch x := v.(type) {
	case ordered:
		b.WriteByte('{')
		for i, kv := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writePythonJSON(b, kv.Key)
			b.WriteString(": ")
			writePythonJSON(b, kv.Value)
		}
		b.WriteByte('}')
	case []ordered:
		b.WriteByte('[')
		for i, val := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writePythonJSON(b, val)
		}
		b.WriteByte(']')
	case []any:
		b.WriteByte('[')
		for i, val := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writePythonJSON(b, val)
		}
		b.WriteByte(']')
	case string:
		enc, _ := json.Marshal(x)
		b.Write(enc)
	default:
		enc, _ := json.Marshal(x)
		b.Write(enc)
	}
}

// collectNPMDownloads 取 npm 上个月的下载次数。查的是每个适配包对应的上游包（名字去掉 @ohos-ports/ 前缀），
// 与平台原来的做法相同：适配包自己的下载次数很少，热门程度看的是上游包。
//
// 用 npm 的成批查询：一次请求带最多 128 个包名（上游包名不带范围，成批查询支持；带范围的包名 npm 不支持成批）。
// 逐个包去查会被 npm 的接口限流（2026-12-24 第一次完整运行时 4,867 个包用了两个半小时）。应答里没有数据的包
// 是 null；一批只有 1 个包时 npm 回的是单个包的写法，这个包没有数据时回 404。
//
// 一批被拒（429）或出错时等一会儿再试，每次等得比前一次久；等过几次仍不行，这一批这一次就没有数据。
// npm 认为请求本身不对时（例如地址太长），把这一批拆成两半分别再取；拆到只剩 1 个包还取不到，这个包当它没有数据。
func collectNPMDownloads(ctx context.Context, base string, st *store.Store, c *fetch.Client, log *slog.Logger) (ordered, error) {
	rows, err := st.DB().QueryContext(ctx, `SELECT name FROM npm_packages WHERE type = 'adapted' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, strings.TrimPrefix(n, npmScopePrefix))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	detail := map[string]int{}
	var requests int
	var fetch func(batch []string)
	fetch = func(batch []string) {
		if len(batch) == 0 {
			return
		}
		escaped := make([]string, len(batch))
		for i, n := range batch {
			escaped[i] = url.PathEscape(n)
		}
		u := base + "/" + strings.Join(escaped, ",")
		var status int
		var body []byte
		var err error
		retry := false // 这一次的失败是不是等一会儿再试就有用的那一种
		c.Sleep(npmBulkInterval)
		for attempt := 1; ; attempt++ {
			requests++
			status, body, err = c.GetOnce(ctx, u)
			if err == nil && status == http.StatusOK {
				addNPMDownloads(body, batch, detail)
				return
			}
			// 被拒或出错：等一会儿再试。别的回答（请求本身不对）不重试，去拆这一批。
			retry = err != nil || status == http.StatusTooManyRequests || status >= 500
			if !retry || attempt >= npmBulkAttempts {
				break
			}
			log.Warn("npm 下载量这一批没有取到，等一会儿再试", "packages", len(batch), "status", status, "attempt", attempt, "err", err)
			c.Sleep(npmBulkRetryWait << (attempt - 1))
		}
		if retry || len(batch) == 1 {
			log.Warn("npm 下载量这一批没有取到，这一次不记这些包", "packages", len(batch), "status", status, "err", err)
			return
		}
		log.Warn("npm 下载量这一批的请求被拒绝，拆成两半再取", "packages", len(batch), "status", status)
		half := len(batch) / 2
		fetch(batch[:half])
		fetch(batch[half:])
	}
	// 按包名的个数与合计的长度分批。
	var batch []string
	size := 0
	for _, n := range names {
		if len(batch) >= npmBulkMaxNames || size+len(n)+1 > npmBulkMaxURL {
			fetch(batch)
			batch, size = nil, 0
		}
		batch = append(batch, n)
		size += len(n) + 1
	}
	fetch(batch)
	if log != nil {
		log.Info("npm 下载量已取", "packages", len(names), "with_data", len(detail), "requests", requests)
	}
	monthTotal := 0
	for _, d := range detail {
		monthTotal += d
	}
	// 按下载次数从多到少取前 50 个；次数相同的按包名。
	type kv struct {
		name  string
		count int
	}
	var pairs []kv
	for n, d := range detail {
		pairs = append(pairs, kv{n, d})
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		if pairs[i].count != pairs[j].count {
			return pairs[i].count > pairs[j].count
		}
		return pairs[i].name < pairs[j].name
	})
	if len(pairs) > hotTopN {
		pairs = pairs[:hotTopN]
	}
	top := make([]ordered, 0, len(pairs))
	for _, p := range pairs {
		top = append(top, ordered{{"name", p.name}, {"downloads", p.count}})
	}
	return ordered{
		{"total_packages", len(names)}, {"month_total", monthTotal},
		{"coverage", fmt.Sprintf("%d/%d", len(detail), len(names))}, {"top50", top},
		{"note", "下载量来自 registry.npmjs.org 官方统计（npm 不提供全时段累计，以近 30 天为口径；" +
			"compatible 清单约 4.5 万个为纯 JS 上游包，非我方发布，不计入）"},
	}, nil
}

// addNPMDownloads 把成批查询的应答里的下载次数记进 detail。应答里没有的包、记为 null 的包、次数不是整数的包都不记
// （当它没有数据）。一批只有 1 个包时 npm 回的是这个包自己的对象，不是按包名的映射。
func addNPMDownloads(body []byte, batch []string, detail map[string]int) {
	if len(batch) == 1 {
		var one struct {
			Downloads *int64 `json:"downloads"`
		}
		if json.Unmarshal(body, &one) == nil && one.Downloads != nil {
			detail[batch[0]] = int(*one.Downloads)
		}
		return
	}
	var all map[string]json.RawMessage
	if json.Unmarshal(body, &all) != nil {
		return
	}
	for _, n := range batch {
		raw, ok := all[n]
		if !ok {
			continue
		}
		var one struct {
			Downloads *int64 `json:"downloads"`
		}
		if json.Unmarshal(raw, &one) == nil && one.Downloads != nil {
			detail[n] = int(*one.Downloads)
		}
	}
}

// ── 编排 ────────────────────────────────────────────────────────────

// syncPython 做上游适配清单这一路：取清单与分类、写映像、补制品仓里有的包、写当日快照与状态键。
func syncPython(ctx context.Context, c *fetch.Client, cfg config.Config, st *store.Store, log *slog.Logger) (map[string]int, error) {
	body, err := c.Get(ctx, cfg.Support.ListURL, nil)
	if err != nil {
		return nil, err
	}
	rows := ParseSupportMarkdown(string(body))
	if len(rows) == 0 {
		return nil, errors.New("支持列表解析结果为空（上游页面结构变了？）")
	}
	catMap := FetchCategoryMap(ctx, c, cfg.Support.CategoryBase, log)
	if len(catMap) > 0 {
		for i := range rows {
			rows[i].Category = catMap[rows[i].Name]
			if rows[i].Category == "" {
				rows[i].Category = "other"
			}
		}
	}
	now := store.UTC(time.Now())
	if err := UpsertPythonSupport(ctx, st, rows, now); err != nil {
		return nil, err
	}
	registryOnly, err := MergeRegistryOnly(ctx, st, catMap, now)
	if err != nil {
		return nil, err
	}
	daily, err := WritePythonDaily(ctx, st, todayUTC())
	if err != nil {
		return nil, err
	}
	if err := SetSyncState(ctx, st, StatePythonLastSync, syncStateNow()); err != nil {
		return nil, err
	}
	log.Info("python_support 同步完成", "pulled", len(rows), "registry_only", registryOnly,
		"new_rows", daily["new_rows"], "native", daily["native"], "pure", daily["pure"], "in_progress", daily["in_progress"])
	out := map[string]int{"pulled": len(rows), "registry_only": registryOnly}
	for k, v := range daily {
		out[k] = v
	}
	return out, nil
}

// syncNPM 做npm 这一路：先写无需适配清单，再写适配包（同名时适配包优先），然后写当日快照与状态键。
func syncNPM(ctx context.Context, c *fetch.Client, cfg config.Config, st *store.Store, log *slog.Logger) (map[string]int, error) {
	compatible, err := FetchNPMCompatible(ctx, c, cfg.Support.GhContentsURL, cfg.Support.GhRawBase)
	if err != nil {
		return nil, err
	}
	adapted, err := FetchNPMAdapted(ctx, c, cfg.Support.NpmSearchURL, log)
	if err != nil {
		return nil, err
	}
	if len(adapted) == 0 {
		return nil, errors.New("npm 适配包的搜索结果为空（上游接口变了？）")
	}
	now := store.UTC(time.Now())
	compatRows := make([]NpmPkgRow, 0, len(compatible))
	for _, nv := range compatible {
		compatRows = append(compatRows, NpmPkgRow{Name: nv.Name, Version: nv.Version, Type: "compatible"})
	}
	if err := UpsertNPMPackages(ctx, st, compatRows, now); err != nil {
		return nil, err
	}
	if err := UpsertNPMPackages(ctx, st, adapted, now); err != nil {
		return nil, err
	}
	daily, err := WriteNPMDaily(ctx, st, todayUTC())
	if err != nil {
		return nil, err
	}
	if err := SetSyncState(ctx, st, StateNPMLastSync, syncStateNow()); err != nil {
		return nil, err
	}
	log.Info("npm 同步完成", "adapted", daily["adapted_total"], "main", daily["adapted_main"],
		"platform", daily["adapted_platform"], "compatible", daily["compatible"], "new_adapted", daily["new_adapted"])
	out := map[string]int{"pulled": len(adapted), "compatible_pulled": len(compatible)}
	for k, v := range daily {
		out[k] = v
	}
	return out, nil
}

func todayUTC() string { return time.Now().UTC().Format("2006-01-02") }

// RunSupport 做一次 support 这件事。两个源各自处理失败：一个失败不影响另一个，
// 但只要有一个失败这次运行就记成失败。热门制品统计失败只记日志。
// 设置里 platform.write 为真时，写完映像再把涉及的几张表写进平台的表。
func RunSupport(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts SupportOptions, log *slog.Logger) (report map[string]any, err error) {
	err = WithRun(ctx, p, "support", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		report, err = support(ctx, cfg, sec, st, opts, log)
		// 一个源失败时另一个源的行已经写进映像：与旧采集一样，它们照写进平台的表。
		pres, perr := writePlatform(ctx, cfg, sec, st, supportTargets(), log)
		return Outcome{Result: report, Details: report}, errors.Join(err, addPlatformResult(report, pres, perr))
	})
	if report == nil {
		report = map[string]any{"ok": false}
	}
	return report, err
}

func support(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store, opts SupportOptions, log *slog.Logger) (map[string]any, error) {
	c := fetch.New(time.Duration(cfg.Support.TimeoutSeconds)*time.Second, log)
	c.Sleep = fetchSleep
	defer c.CloseIdleConnections()
	// 列「无需适配清单」的目录用的是 GitHub 的接口：带令牌时按仓库计限额（每小时 1,000 次），不带时按出口地址计
	// （每小时 60 次，流水线运行机的出口地址多人共用，容易用完）。流水线把 GitHub 自动提供的令牌交给这一件事；
	// 令牌只发给设置里写的这一个主机。
	if sec.GitHubToken != "" {
		if u, err := url.Parse(cfg.Support.GhContentsURL); err == nil {
			c.SetBearer(u.Host, sec.GitHubToken)
		}
	}
	report := map[string]any{"ok": true}
	ok := true
	if opts.Only != "npm" {
		if res, err := syncPython(ctx, c, cfg, st, log); err != nil {
			log.Error("python 支持列表同步失败", "err", err)
			report["python_error"] = err.Error()
			ok = false
		} else {
			report["python"] = res
		}
	}
	if opts.Only != "python" {
		if res, err := syncNPM(ctx, c, cfg, st, log); err != nil {
			log.Error("npm 清单同步失败", "err", err)
			report["npm_error"] = err.Error()
			ok = false
		} else {
			report["npm"] = res
		}
	}
	if res, err := CollectHotPackages(ctx, cfg, sec, st, c, log); err != nil {
		log.Error("热门制品统计失败", "err", err)
		report["hot_error"] = err.Error()
	} else {
		report["hot"] = res
	}
	report["ok"] = ok
	if !ok {
		return report, errors.New("支持列表或 npm 清单的同步没有全部成功")
	}
	return report, nil
}
