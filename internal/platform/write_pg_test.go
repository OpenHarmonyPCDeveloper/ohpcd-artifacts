package platform

// 带真数据库的测试：环境变量 OHPCD_TEST_PG_HOST 给了 PostgreSQL 的地址（或套接字目录）时才运行。
// 在本机的 WSL 里起一个临时的 PostgreSQL 来跑（做法见仓库 README 的「测试」），连接不带任何凭据。
// 在测试机上运行时带口令：从环境变量 OHPCD_TEST_PG_PASSWORD 读（见 testDSN）。
// 平台与测试机上是 PostgreSQL 16，这里的写法不依赖版本。

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	host := os.Getenv("OHPCD_TEST_PG_HOST")
	if host == "" {
		t.Skip("没有设置 OHPCD_TEST_PG_HOST，跳过带数据库的测试")
	}
	port := os.Getenv("OHPCD_TEST_PG_PORT")
	if port == "" {
		port = "5432"
	}
	dsn := testDSN(host, port, envOr("OHPCD_TEST_PG_USER", "ohpcd_test"), envOr("OHPCD_TEST_PG_NAME", "ohpcd_artifacts_test"))
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Ping(); err != nil {
		db.Close()
		t.Fatalf("连不上测试用的数据库：%v", err)
	}
	t.Cleanup(func() { db.Close() })
	resetSchema(t, db)
	return db
}

// testDSN 拼测试库的连接串。口令从环境变量 OHPCD_TEST_PG_PASSWORD 来：测试机上它由凭据文件放进进程的环境，
// 不进命令的参数、不显示；没有设置时不带口令（本机临时的 PostgreSQL 不需要）。口令里的特殊字符按地址的写法转义。
func testDSN(host, port, user, name string) string {
	u := url.User(user)
	if pw := os.Getenv("OHPCD_TEST_PG_PASSWORD"); pw != "" {
		u = url.UserPassword(user, pw)
	}
	return fmt.Sprintf("postgres://%s@/%s?host=%s&port=%s&sslmode=disable", u.String(), name, host, port)
}

// 连接串里的口令要转义；没有口令时不带。
// 在测试机上运行时进程的环境里带着 OHPCD_TEST_PG_PASSWORD（见 testDSN），所以「没有口令」的一例先把它清掉。
func TestTestDSN(t *testing.T) {
	const host, port = "127.0.0.1", "5432"
	t.Setenv("OHPCD_TEST_PG_PASSWORD", "")
	if got, want := testDSN(host, port, "u1", "d1"), "postgres://u1@/d1?host=127.0.0.1&port=5432&sslmode=disable"; got != want {
		t.Errorf("没有口令：得到 %s，要是 %s", got, want)
	}
	t.Setenv("OHPCD_TEST_PG_PASSWORD", "p@ss:w/rd ?#")
	if got, want := testDSN(host, port, "u1", "d1"),
		"postgres://u1:p%40ss%3Aw%2Frd%20%3F%23@/d1?host=127.0.0.1&port=5432&sslmode=disable"; got != want {
		t.Errorf("带口令：得到 %s，要是 %s", got, want)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// resetSchema 按平台的建表语句重建这 9 张表。
func resetSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	ddl := readSchema(t)
	drop := "DROP TABLE IF EXISTS hot_packages_stats, support_sync_state, npm_daily, npm_packages, python_support_daily," +
		" python_support, python_wheels, python_packages, reg_packages, users CASCADE"
	if _, err := db.Exec(drop); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
}

func namedTable(t *testing.T, name string) Table {
	t.Helper()
	tb, ok := TableByName(name)
	if !ok {
		t.Fatalf("没有表 %s", name)
	}
	return tb
}

// platformRows 读平台表里的全部行。
func platformRows(t *testing.T, ctx context.Context, db *sql.DB, name string) []Row {
	t.Helper()
	cols, err := Columns(ctx, db, name)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := LoadRows(ctx, db, name, cols)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// one 在行里找某一列的值是 key 的那一行。
func one(t *testing.T, rows []Row, col, key string) Row {
	t.Helper()
	for _, r := range rows {
		if fmt.Sprint(r[col]) == key {
			return r
		}
	}
	t.Fatalf("平台表里找不到 %s = %s", col, key)
	return nil
}

func count(t *testing.T, ctx context.Context, db *sql.DB, table string, where string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+Quote(table)+" WHERE "+where, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// 每一张有映像的表：写进去的内容与映像相同（时间列除外），再写一遍不变。
func TestApplyWritesEveryMirrorTable(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	ts := "2026-12-21T02:30:14Z"
	mirrors := map[string][]Row{
		"python_support": {
			{"name": "a", "version": "1.0", "flag": "否", "success_date": nil, "category": "web-network", "source": "support_list", "first_seen": ts, "last_seen": ts},
			{"name": "b", "version": "2.0", "flag": "是", "success_date": nil, "category": "other", "source": "registry_only", "first_seen": ts, "last_seen": ts},
			{"name": "中文包", "version": ">=1", "flag": "是", "success_date": "2026-12-20", "category": "database", "source": "support_list", "first_seen": ts, "last_seen": ts},
		},
		"python_support_daily": {{"date": "2026-12-21", "total": "10", "native": int64(4), "pure": int64(5), "in_progress": int64(1), "new_rows": int64(2), "newly_succeeded": int64(0)}},
		"npm_packages": {
			{"name": "@ohos-ports/x", "version": "1.2.3", "type": "adapted", "is_platform_binary": int64(1), "published_at": "2024-01-02T03:04:05.000Z", "first_seen": ts, "last_seen": ts},
			{"name": "lodash", "version": nil, "type": "compatible", "is_platform_binary": int64(0), "published_at": nil, "first_seen": ts, "last_seen": ts},
		},
		"npm_daily":          {{"date": "2026-12-21", "adapted_total": int64(5043), "adapted_main": int64(4841), "adapted_platform": int64(202), "compatible": int64(79662), "new_adapted": int64(3)}},
		"support_sync_state": {{"key": "python_last_sync_at", "value": ts}, {"key": "npm_last_sync_at", "value": nil}},
		"hot_packages_stats": {{"repo": "pypi", "stats_date": "2026-12-21", "payload": `{"total_packages": 2, "top50": []}`, "generated_at": ts}},
		"python_packages": {
			{"name": "numpy", "version": "2.2.6", "summary": "数组", "author": "a", "license": nil, "home_page": nil, "project_url": "https://cnb.cool/x",
				"category": "utilities", "status": "adapted", "requires_python": nil, "requires_dist": "[]", "tested": int64(0), "ci_status": "none",
				"uploaded_at": ts, "blockers": "[]", "pull_count": int64(12), "web_url": "https://cnb.cool/x", "pusher": "p", "registry_address": "r", "synced_at": ts},
			{"name": "nile", "version": "1.0", "summary": "", "author": nil, "license": nil, "home_page": nil, "project_url": nil,
				"category": "utilities", "status": "adapted", "requires_python": nil, "requires_dist": "[]", "tested": int64(0), "ci_status": "none",
				"uploaded_at": ts, "blockers": "[]", "pull_count": int64(0), "web_url": nil, "pusher": nil, "registry_address": nil, "synced_at": ts},
		},
		"reg_packages": {
			{"name": "zlib", "version": "1.3.1", "category": "compression", "license": nil, "homepage": nil, "description": "d", "deps": "[]",
				"registry_address": nil, "pull_count": int64(0), "web_url": "https://cnb.cool/OpenHarmonyPCDeveloper/Conan/-/registries/zlib", "pusher": nil, "synced_at": ts},
			{"name": "from-collector", "version": "3.0", "category": "ui", "license": nil, "homepage": nil, "description": nil, "deps": "[]",
				"registry_address": nil, "pull_count": int64(0), "web_url": nil, "pusher": nil, "synced_at": ts},
		},
	}
	for name, mirror := range mirrors {
		t.Run(name, func(t *testing.T) {
			tb := namedTable(t, name)
			// b 是制品仓补充行：删除规则只动制品仓里没有的补充行。写 python_support 之前把它放进 python_packages，
			// 写 python_packages 之前再拿走，免得两张表的子测试互相影响。
			if name == "python_support" {
				exec(t, db, `INSERT INTO python_packages (name, version, category) VALUES ('b', '2.0', 'utilities')`)
			} else {
				exec(t, db, `DELETE FROM python_packages WHERE name = 'b'`)
			}
			res, err := Apply(ctx, db, tb, mirror, ApplyOptions{})
			if err != nil {
				t.Fatalf("写 %s 出错：%v", name, err)
			}
			if res.Rows != len(mirror) || res.Deleted != 0 {
				t.Fatalf("结果不对：%+v", res)
			}
			compared, _ := CommonColumns(append(append([]string{}, tb.Keys...), InsertColumns(name)...))
			got := CompareRows(tb, compared, mirror, platformRows(t, ctx, db, name))
			if got.Unexplained() != 0 {
				t.Fatalf("写进去的内容与映像不同：%+v", got)
			}
			// 再写一遍：内容不变。
			if _, err := Apply(ctx, db, tb, mirror, ApplyOptions{}); err != nil {
				t.Fatalf("第二遍写 %s 出错：%v", name, err)
			}
			if got := CompareRows(tb, compared, mirror, platformRows(t, ctx, db, name)); got.Unexplained() != 0 {
				t.Fatalf("第二遍写完内容变了：%+v", got)
			}
		})
	}
}

// python_support：上报接口写的行（source 是 api_report）不改 flag 与 success_date；制品仓补充行只改 version、
// last_seen；制品仓里已经没有的补充行被删掉；其余的行照上游改写，prev_success_date 按平台里原来的 success_date 算。
func TestApplyPythonSupportRules(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "python_support")
	ts := "2026-12-21T02:30:14Z"
	exec(t, db, `INSERT INTO python_support (name, version, flag, success_date, category, source) VALUES
	    ('reported', '0.9', '是', '2026-01-01', 'other', 'api_report'),
	    ('gone', '1.0', '是', NULL, 'other', 'registry_only'),
	    ('listed', '1.0', '否', NULL, 'other', 'support_list')`)
	mirror := []Row{
		{"name": "reported", "version": "1.5", "flag": "否", "success_date": nil, "category": "ai-ml", "source": "support_list", "first_seen": ts, "last_seen": ts},
		{"name": "gone", "version": "1.1", "flag": "是", "success_date": nil, "category": "other", "source": "registry_only", "first_seen": ts, "last_seen": ts},
		{"name": "listed", "version": "1.1", "flag": "是", "success_date": "2026-12-20", "category": "web-network", "source": "support_list", "first_seen": ts, "last_seen": ts},
		{"name": "kept", "version": "2.0", "flag": "是", "success_date": nil, "category": "other", "source": "registry_only", "first_seen": ts, "last_seen": ts},
	}
	// kept 在 python_packages 里，gone 不在：删除只动 gone。
	exec(t, db, `INSERT INTO python_packages (name, version, category) VALUES ('kept', '2.0', 'utilities')`)
	res, err := Apply(ctx, db, tb, mirror, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 {
		t.Fatalf("应当删掉 gone 这 1 行：%+v", res)
	}
	rows := platformRows(t, ctx, db, "python_support")
	r := one(t, rows, "name", "reported")
	if r["flag"] != "是" || cell(r, "success_date") != "2026-01-01" || r["category"] != "ai-ml" || r["version"] != "1.5" || r["source"] != "api_report" {
		t.Fatalf("上报接口写的行不对：%v", r)
	}
	if lt, ok := r["last_seen"].(time.Time); !ok || !lt.Equal(time.Date(2026, 12, 21, 2, 30, 14, 0, time.UTC)) {
		t.Fatalf("last_seen 应当改成映像里的时间：%v", r)
	}
	if got := count(t, ctx, db, "python_support", "name = 'gone'"); got != 0 {
		t.Fatal("gone 应当被删掉")
	}
	r = one(t, rows, "name", "kept")
	if r["flag"] != "是" || r["version"] != "2.0" {
		t.Fatalf("制品仓补充行不对：%v", r)
	}
	r = one(t, rows, "name", "listed")
	if r["flag"] != "是" || cell(r, "success_date") != "2026-12-20" || r["category"] != "web-network" {
		t.Fatalf("上游清单里的行不对：%v", r)
	}
}

// cell 把平台读出来的一个值写成文字；日期列只写日期。
func cell(r Row, col string) string { return normalizeCol(r[col], false, isDateColumn(col)) }

func exec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%s 出错：%v", q, err)
	}
}

// python_packages：仓库名在删除名单里时，包名不在映像里的行、版本写作 latest 的行被删掉；
// 不在名单里时不删；映像里的包名太少时也不删。
func TestApplyPythonPackagesPurge(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "python_packages")
	ts := "2026-12-21T02:30:14Z"
	pkg := func(name, version string) Row {
		return Row{"name": name, "version": version, "summary": "", "author": nil, "license": nil, "home_page": nil, "project_url": nil,
			"category": "utilities", "status": "adapted", "requires_python": nil, "requires_dist": "[]", "tested": int64(0), "ci_status": "none",
			"uploaded_at": ts, "blockers": "[]", "pull_count": int64(0), "web_url": nil, "pusher": nil, "registry_address": nil, "synced_at": ts}
	}
	exec(t, db, `INSERT INTO python_packages (name, version, category, status) VALUES
	    ('old', '1.0', 'utilities', 'adapted'), ('a', 'latest', 'utilities', 'adapted'), ('a', '1.0', 'utilities', 'adapted'),
	    ('b', '1.0', 'utilities', 'adapted'), ('c', '1.0', 'utilities', 'adapted'), ('d', '1.0', 'utilities', 'adapted'),
	    ('e', '1.0', 'utilities', 'adapted'), ('f', '1.0', 'utilities', 'adapted'), ('g', '1.0', 'utilities', 'adapted'),
	    ('h', '1.0', 'utilities', 'adapted'), ('i', '1.0', 'utilities', 'adapted'), ('j', '1.0', 'utilities', 'adapted')`)
	var mirror []Row
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		mirror = append(mirror, pkg(n, "1.0"))
	}
	res, err := Apply(ctx, db, tb, mirror, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 0 || res.DeleteSkipped != "仓库名不在删除名单里" {
		t.Fatalf("不在删除名单里时不应当删除：%+v", res)
	}
	if got := count(t, ctx, db, "python_packages", "name = 'old' OR version = 'latest'"); got != 2 {
		t.Fatal("不删除时两行都应当还在")
	}
	res, err = Apply(ctx, db, tb, mirror, ApplyOptions{Purge: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 || res.DeletedLatest != 1 {
		t.Fatalf("应当删掉 old 与 a/latest：%+v", res)
	}
	if got := count(t, ctx, db, "python_packages", "name = 'old' OR version = 'latest'"); got != 0 {
		t.Fatal("删除后两行都不应当在")
	}
	// 映像里的包名太少：平台里有 10 个，映像里只有 5 个（少于 60%），不删。
	exec(t, db, `INSERT INTO python_packages (name, version, category) VALUES ('old2', '1.0', 'utilities')`)
	res, err = Apply(ctx, db, tb, mirror[:5], ApplyOptions{Purge: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 0 || !strings.Contains(res.DeleteSkipped, "60%") {
		t.Fatalf("包名太少时不应当删除：%+v", res)
	}
	if got := count(t, ctx, db, "python_packages", "name = 'old2'"); got != 1 {
		t.Fatal("old2 应当还在")
	}
}

// reg_packages：只删网页地址里带这个仓库名、且包名不在映像里的行；别的来源的行（AI 任务写的空版本行、
// Conan 采集写的没有网页地址的行）不动。
func TestApplyRegPackagesScopedDelete(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "reg_packages")
	ts := "2026-12-21T02:30:14Z"
	url := func(n string) any { return "https://cnb.cool/OpenHarmonyPCDeveloper/Conan/-/registries/" + n }
	reg := func(n, v string, web any) Row {
		return Row{"name": n, "version": v, "category": "compression", "license": nil, "homepage": nil, "description": "d", "deps": "[]",
			"registry_address": nil, "pull_count": int64(0), "web_url": web, "pusher": nil, "synced_at": ts}
	}
	exec(t, db, `INSERT INTO reg_packages (name, version, category, deps, web_url) VALUES
	    ('stale', '1.0', 'ui', '[]', 'https://cnb.cool/OpenHarmonyPCDeveloper/Conan/-/registries/stale'),
	    ('from-ai-task', '', NULL, '[]', NULL),
	    ('from-collector', '3.0', 'ui', '[]', NULL)`)
	var mirror []Row
	for _, n := range []string{"zlib", "openssl", "curl", "jsoncpp", "fmt"} {
		mirror = append(mirror, reg(n, "1.0", url(n)))
	}
	mirror = append(mirror, reg("from-collector", "3.1", nil))
	res, err := Apply(ctx, db, tb, mirror, ApplyOptions{Purge: true, URLPattern: "%/Conan/%"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 || res.DeleteSkipped != "" {
		t.Fatalf("应当只删掉 stale：%+v", res)
	}
	if got := count(t, ctx, db, "reg_packages", "name = 'from-ai-task' AND version = ''"); got != 1 {
		t.Fatal("AI 任务写的行不应当被动")
	}
	if got := count(t, ctx, db, "reg_packages", "name = 'stale'"); got != 0 {
		t.Fatal("stale 应当被删掉")
	}
	// 按包名加版本配对：新版本是新的一行，旧版本的那一行照旧留着。
	if got := count(t, ctx, db, "reg_packages", "name = 'from-collector' AND version = '3.1'"); got != 1 {
		t.Fatalf("Conan 采集的新版本应当写进去：%d", got)
	}
	if got := count(t, ctx, db, "reg_packages", "name = 'from-collector' AND version = '3.0'"); got != 1 {
		t.Fatalf("旧版本的那一行应当留着：%d", got)
	}
	// 样式里带下划线的仓库名：下划线不是通配符。
	exec(t, db, `INSERT INTO reg_packages (name, version, deps, web_url) VALUES ('x', '1', '[]', 'https://cnb.cool/g/my_repo/-/registries/x'),
	    ('y', '1', '[]', 'https://cnb.cool/g/myXrepo/-/registries/y')`)
	mirror = nil
	for _, n := range []string{"m1", "m2", "m3", "m4", "m5"} {
		mirror = append(mirror, reg(n, "1.0", "https://cnb.cool/g/my_repo/-/registries/"+n))
	}
	res, err = Apply(ctx, db, tb, mirror, ApplyOptions{Purge: true, URLPattern: "%/my_repo/%"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 || res.DeleteSkipped != "" {
		t.Fatalf("只应当删掉 x（地址里是 my_repo）：%+v", res)
	}
	if got := count(t, ctx, db, "reg_packages", "name IN ('x', 'y')"); got != 1 {
		t.Fatalf("y 的地址是 myXrepo，不应当被删掉：%d 行", got)
	}
}

// npm_packages：type 是 adapted、包名不以 @ohos-ports/ 开头的行被删掉；compatible 的不动。
func TestApplyNpmPackagesDeleteRule(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "npm_packages")
	ts := "2026-12-21T02:30:14Z"
	exec(t, db, `INSERT INTO npm_packages (name, version, type) VALUES ('bad', '1.0', 'adapted'), ('fine', '2.0', 'compatible')`)
	res, err := Apply(ctx, db, tb, []Row{{"name": "@ohos-ports/a", "version": "1.0", "type": "adapted",
		"is_platform_binary": int64(0), "published_at": nil, "first_seen": ts, "last_seen": ts}}, ApplyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted != 1 {
		t.Fatalf("应当删掉 bad：%+v", res)
	}
	if got := count(t, ctx, db, "npm_packages", "name = 'fine'"); got != 1 {
		t.Fatal("compatible 的行不应当被动")
	}
}

// 拉取次数、网页地址、推送者、仓库地址：映像里的新值是空时保留平台里的旧值；拉取次数的新值不是 0 才改。
func TestApplyKeepsOldValues(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "reg_packages")
	ts := "2026-12-21T02:30:14Z"
	exec(t, db, `INSERT INTO reg_packages (name, version, category, deps, pull_count, web_url, pusher, registry_address)
	    VALUES ('zlib', '1.3.1', 'ui', '[]', 100, 'https://old/zlib', 'someone', 'addr')`)
	apply := func(pull int64) Row {
		return Row{"name": "zlib", "version": "1.3.1", "category": "compression", "license": nil, "homepage": nil, "description": "d", "deps": "[{\"name\":\"x\"}]",
			"registry_address": nil, "pull_count": pull, "web_url": nil, "pusher": nil, "synced_at": ts}
	}
	if _, err := Apply(ctx, db, tb, []Row{apply(0)}, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	r := one(t, platformRows(t, ctx, db, "reg_packages"), "name", "zlib")
	if r["pull_count"] != int64(100) || r["web_url"] != "https://old/zlib" || r["pusher"] != "someone" || r["registry_address"] != "addr" {
		t.Fatalf("空的新值应当保留旧值：%v", r)
	}
	if r["category"] != "compression" || r["deps"] != `[{"name":"x"}]` {
		t.Fatalf("直接改写的列应当是新值：%v", r)
	}
	if _, err := Apply(ctx, db, tb, []Row{apply(7)}, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	r = one(t, platformRows(t, ctx, db, "reg_packages"), "name", "zlib")
	if r["pull_count"] != int64(7) {
		t.Fatalf("拉取次数的新值不是 0 时应当改：%v", r)
	}
}

// reg_packages 的说明（架构会话第 20 条第三节第 1 点）：conan 这件事写这张表时（KeepEmptyDescription），映像里的说明
// 是空（NULL 或空串）就保留平台里的说明，有新的说明才改写；制品仓同步写这张表时不带这个开关，照旧用映像里的值改写。
func TestApplyKeepsDescriptionWhenEmpty(t *testing.T) {
	ctx := context.Background()
	db := testDB(t)
	tb := namedTable(t, "reg_packages")
	ts := "2026-12-21T02:30:14Z"
	exec(t, db, `INSERT INTO reg_packages (name, version, category, deps, description) VALUES
	    ('zlib', '1.2.13', 'ui', '[]', '制品仓同步写的说明'), ('openssl', '3.2.1', 'ui', '[]', '制品仓同步写的说明')`)
	row := func(name, version string, description any) Row {
		return Row{"name": name, "version": version, "category": "compression", "license": nil, "homepage": nil, "description": description,
			"deps": "[]", "registry_address": nil, "pull_count": int64(0), "web_url": nil, "pusher": nil, "synced_at": ts}
	}
	conan := ApplyOptions{SkipDelete: "Conan 采集不删除", KeepEmptyDescription: true}
	if _, err := Apply(ctx, db, tb, []Row{row("zlib", "1.2.13", nil), row("openssl", "3.2.1", "")}, conan); err != nil {
		t.Fatal(err)
	}
	rows := platformRows(t, ctx, db, "reg_packages")
	if r := one(t, rows, "name", "zlib"); r["description"] != "制品仓同步写的说明" || r["category"] != "compression" {
		t.Fatalf("映像里的说明是 NULL 时应当保留平台里的说明：%v", r)
	}
	if r := one(t, rows, "name", "openssl"); r["description"] != "制品仓同步写的说明" {
		t.Fatalf("映像里的说明是空串时应当保留平台里的说明：%v", r)
	}
	// 映像里有新的说明：改写。
	if _, err := Apply(ctx, db, tb, []Row{row("zlib", "1.2.13", "conan 采集写不出的说明")}, conan); err != nil {
		t.Fatal(err)
	}
	if r := one(t, platformRows(t, ctx, db, "reg_packages"), "name", "zlib"); r["description"] != "conan 采集写不出的说明" {
		t.Fatalf("映像里有新的说明时应当改写：%v", r)
	}
	// 新插进去的行：映像里的说明是空就是空。
	if _, err := Apply(ctx, db, tb, []Row{row("new-pkg", "1.0", nil)}, conan); err != nil {
		t.Fatal(err)
	}
	if r := one(t, platformRows(t, ctx, db, "reg_packages"), "name", "new-pkg"); r["description"] != nil {
		t.Fatalf("新插进去的行的说明应当是空：%v", r)
	}
	// 制品仓同步写这张表（不带开关）：照旧用映像里的值改写，映像里是空就写成空。
	if _, err := Apply(ctx, db, tb, []Row{row("openssl", "3.2.1", nil)}, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if r := one(t, platformRows(t, ctx, db, "reg_packages"), "name", "openssl"); r["description"] != nil {
		t.Fatalf("制品仓同步的写法不变，映像里是空就写成空：%v", r)
	}
}
