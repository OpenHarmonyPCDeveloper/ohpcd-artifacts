package jobs

import (
	"context"
	"database/sql"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 这一层把制品仓同步的结果写成平台表的映像（py_packages、reg_packages）。
// 写入、更新、删除的规则照平台后端现行的做法（《制品采集独立化 设计》第 5.1 节）。

// pyPackagesInsert 写 python_packages 的一行。固定值与现行代码相同：许可与主页为空，
// 分类是 utilities，状态是 adapted。拉取次数、网页地址、推送者、仓库地址新值为空时保留旧值。
const pyPackagesInsert = `INSERT INTO py_packages
    (name, version, summary, author, license, home_page, project_url, category, status,
     requires_python, requires_dist, tested, ci_status, uploaded_at, blockers,
     created_at, updated_at, registry_address, pull_count, web_url, pusher, synced_at)
  VALUES (?, ?, ?, ?, NULL, NULL, ?, 'utilities', 'adapted',
          NULL, '[]', 0, 'none', ?, '[]',
          ?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), NULLIF(?, ''), ?)
  ON CONFLICT(name, version) DO UPDATE SET
    version = excluded.version,
    summary = excluded.summary,
    author = excluded.author,
    license = excluded.license,
    home_page = excluded.home_page,
    project_url = excluded.project_url,
    category = excluded.category,
    status = excluded.status,
    requires_python = excluded.requires_python,
    requires_dist = excluded.requires_dist,
    tested = excluded.tested,
    ci_status = excluded.ci_status,
    uploaded_at = excluded.uploaded_at,
    blockers = excluded.blockers,
    updated_at = excluded.updated_at,
    registry_address = COALESCE(excluded.registry_address, py_packages.registry_address),
    pull_count = CASE WHEN excluded.pull_count != 0 THEN excluded.pull_count ELSE py_packages.pull_count END,
    web_url = COALESCE(excluded.web_url, py_packages.web_url),
    pusher = COALESCE(excluded.pusher, py_packages.pusher),
    synced_at = excluded.synced_at`

// regPackagesInsertHead 是 reg_packages 的插入语句与更新语句里说明以前的部分（两种写法共用）。
// 许可、主页、依赖列表按现行代码写成空。
const regPackagesInsertHead = `INSERT INTO reg_packages
    (name, version, category, license, homepage, description, deps,
     created_at, updated_at, registry_address, pull_count, web_url, pusher, synced_at)
  VALUES (?, ?, ?, NULL, NULL, ?, '[]', ?, ?, NULLIF(?, ''), ?, NULLIF(?, ''), NULLIF(?, ''), ?)
  ON CONFLICT(name, version) DO UPDATE SET
    category = excluded.category,
    license = excluded.license,
    homepage = excluded.homepage,
    description = `

// regPackagesUpdateTail 是 reg_packages 更新语句里说明以后的部分（两种写法共用）。
const regPackagesUpdateTail = `,
    deps = excluded.deps,
    updated_at = excluded.updated_at,
    registry_address = COALESCE(excluded.registry_address, reg_packages.registry_address),
    pull_count = CASE WHEN excluded.pull_count != 0 THEN excluded.pull_count ELSE reg_packages.pull_count END,
    web_url = COALESCE(excluded.web_url, reg_packages.web_url),
    pusher = COALESCE(excluded.pusher, reg_packages.pusher),
    synced_at = excluded.synced_at`

// regPackagesInsert 写 reg_packages 的一行：制品仓同步用，说明用取到的值改写（与旧采集相同）。
// 拉取次数、网页地址、推送者、仓库地址新值为空时保留旧值。
const regPackagesInsert = regPackagesInsertHead + `excluded.description` + regPackagesUpdateTail

// regPackagesInsertKeepDescription 与 regPackagesInsert 只差说明一列：取到的说明是空（NULL 或空串）时保留原来的值，
// 取到了新的说明才改写。conan 这件事用它——conan 的命令行列不出说明（架构会话第 20 条第三节第 1 点）。
const regPackagesInsertKeepDescription = regPackagesInsertHead +
	`COALESCE(NULLIF(excluded.description, ''), reg_packages.description)` + regPackagesUpdateTail

// WriteRegistryImage 把一个仓库这次同步到的包写进平台表的映像，返回删掉的旧行数。
//
// purge 为假时不删除。为真时（仓库名在删除名单里）仍要过保护：
// 本次列表里的包名数少于映像里不同包名数的 60% 时不删；reg_packages 另有详情取失败的包
// 超过 20% 时不删。reg_packages 只删网页地址里带这个仓库名的行。
func WriteRegistryImage(ctx context.Context, st *store.Store, ccfg cnb.Config, slug string, out cnb.Outcome, purge bool, ts string) (int, error) {
	if len(out.Packages) == 0 {
		return 0, nil
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	seen := map[string]bool{}
	var names []string
	if cnb.TableOfType(out.Result.Type) == "python_packages" {
		rows, _ := cnb.PyRows(ccfg, slug, out.Packages)
		for _, r := range rows {
			if _, err := tx.ExecContext(ctx, pyPackagesInsert,
				r.Name, r.Version, r.Summary, r.Author, r.ProjectURL, ts, ts, ts,
				r.RegistryAddr, r.PullCount, r.WebURL, r.Pusher, ts); err != nil {
				return 0, err
			}
		}
	} else {
		for _, p := range out.Packages {
			if p.Name == "" {
				continue
			}
			row, ok := cnb.MapToRegRow(ccfg, slug, p.ListItem, p.Detail)
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, regPackagesInsert,
				row.Name, row.Version, row.Category, row.Description, ts, ts,
				row.RegistryAddr, row.PullCount, row.WebURL, row.Pusher, ts); err != nil {
				return 0, err
			}
		}
	}
	for _, p := range out.Packages {
		if p.Name != "" && !seen[p.Name] {
			seen[p.Name] = true
			names = append(names, p.Name)
		}
	}
	deleted := 0
	if cnb.TableOfType(out.Result.Type) == "python_packages" {
		deleted, err = purgeImage(ctx, tx, "py_packages", "", names, purge)
	} else {
		allowed := purge && out.Result.Skipped*5 <= out.Result.Pulled
		deleted, err = purgeImage(ctx, tx, "reg_packages", regURLPattern(slug), names, allowed)
	}
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return deleted, nil
}

// regURLPattern 是「网页地址里带这个仓库名」的样式：与旧采集相同（cnb_sync_service 用 %/<仓库名>/%）。
// 地址里仓库名的大小写不定，比较时两边都换成小写。
func regURLPattern(slug string) string { return "%/" + strings.ToLower(slug) + "/%" }

// purgeImage 删掉映像里不在本次列表中的旧行。urlPattern 非空时只看网页地址匹配它的行。
func purgeImage(ctx context.Context, tx *sql.Tx, table, urlPattern string, names []string, allowed bool) (int, error) {
	if !allowed || len(names) == 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE IF NOT EXISTS keep_names (name TEXT PRIMARY KEY)`); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM keep_names`); err != nil {
		return 0, err
	}
	for _, n := range names {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO keep_names (name) VALUES (?)`, n); err != nil {
			return 0, err
		}
	}
	var distinct int
	if urlPattern == "" {
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT name) FROM `+table).Scan(&distinct); err != nil {
			return 0, err
		}
	} else if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT name) FROM `+table+` WHERE lower(web_url) LIKE ?`, urlPattern).Scan(&distinct); err != nil {
		return 0, err
	}
	if float64(len(names)) < 0.6*float64(distinct) {
		return 0, nil
	}
	var res sql.Result
	var err error
	if urlPattern == "" {
		res, err = tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE name NOT IN (SELECT name FROM keep_names)`)
	} else {
		res, err = tx.ExecContext(ctx,
			`DELETE FROM `+table+` WHERE lower(web_url) LIKE ? AND name NOT IN (SELECT name FROM keep_names)`, urlPattern)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
