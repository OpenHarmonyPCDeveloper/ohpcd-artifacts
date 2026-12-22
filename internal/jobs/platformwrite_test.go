package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// 并行运行期间（设置里 platform.write 为假）组件不写平台的表，也不要求有平台数据库的地址。
// 切换以后为真而没有地址时，写不了平台的表，要说清原因。
func TestWritePlatformSwitch(t *testing.T) {
	f := newFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	cfg := f.config()
	if cfg.Platform.Write {
		t.Fatal("默认不写平台的表")
	}
	res, err := writePlatform(ctx, cfg, config.Secrets{}, st, supportTargets(), f.log)
	if err != nil || res != nil {
		t.Fatalf("platform.write 为假时什么也不该做：%v %v", res, err)
	}
	cfg.Platform.Write = true
	res, err = writePlatform(ctx, cfg, config.Secrets{DatabaseURL: "  "}, st, supportTargets(), f.log)
	if err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有平台数据库的地址时应当报错：%v", err)
	}
	if res != nil {
		t.Fatalf("出错时不应有写成的表：%v", res)
	}
}

// conan 这件事涉及的表：reg_packages，不删除；映像里的说明是空时保留平台里的说明（架构会话第 20 条第三节第 1 点）。
// 制品仓同步写 reg_packages 时不带这个开关。
func TestConanTargets(t *testing.T) {
	got := conanTargets()
	want := []platformTarget{{table: "reg_packages", opts: platform.ApplyOptions{SkipDelete: "Conan 采集不删除", KeepEmptyDescription: true}}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("conan 这件事的表不对：得到 %+v，要的是 %+v", got, want)
	}
	for _, tg := range registryTargets(config.Default(), config.Secrets{}, RegistryOptions{}, []cnb.Result{{Slug: "conan", Type: "conan", Pulled: 10}}) {
		if tg.table == "reg_packages" && tg.opts.KeepEmptyDescription {
			t.Errorf("制品仓同步写 reg_packages 时不该带保留说明的开关：%+v", tg)
		}
	}
}

// 写不了平台的表时，这件事的运行记为失败，结果里没有 platform 一项；并行运行期间也没有这一项。
func TestRegistryJobReportsPlatformWriteFailure(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	report, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatalf("并行运行期间不写平台的表，不该出错：%v", err)
	}
	if _, ok := report["platform"]; ok {
		t.Fatal("并行运行期间结果里不该有 platform 一项")
	}
	cfg := f.config()
	cfg.Platform.Write = true
	report, _, err = RunRegistry(context.Background(), cfg, sec, f.paths, RegistryOptions{}, f.log)
	if err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有地址时这件事应当失败并说明原因：%v", err)
	}
	if _, ok := report["platform"]; ok {
		t.Fatal("没有写成的表时结果里不该有 platform 一项")
	}
}

// registry 这件事涉及的表：python_packages 与 reg_packages。平台上的删除与映像里的删除同时进行——
// 只有这一次完整地同步过、同步没有出错、取详情失败的包不超过 20% 的仓才删；只采集给出的几个包时不删。
func TestRegistryTargets(t *testing.T) {
	cfg := config.Default()
	cfg.Registry.Registries = []string{"pypi", "conan", "other"}
	cfg.Registry.PurgeRegistries = []string{"pypi", "conan"}
	none := config.Secrets{}
	ok := []cnb.Result{{Slug: "pypi", Type: "pypi", Pulled: 100}, {Slug: "conan", Type: "conan", Pulled: 10}}
	got := registryTargets(cfg, none, RegistryOptions{}, ok)
	want := []platformTarget{{table: "python_packages", opts: platform.ApplyOptions{Purge: true}},
		{table: "reg_packages", opts: platform.ApplyOptions{Purge: true, URLPattern: "%/conan/%"}},
		{table: "reg_packages", opts: platform.ApplyOptions{SkipDelete: "前面已经按仓库写过"}}}
	if len(got) != len(want) {
		t.Fatalf("应当写 %d 次，实际 %d： %+v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 次不对：得到 %+v，要的是 %+v", i+1, got[i], want[i])
		}
	}
	// conan 仓取详情失败的包超过 20%：映像里不删，平台上也不删；pypi 不受影响。
	got = registryTargets(cfg, none, RegistryOptions{}, []cnb.Result{{Slug: "pypi", Pulled: 100}, {Slug: "conan", Pulled: 10, Skipped: 3}})
	if !got[0].opts.Purge || got[1].opts.Purge || !strings.Contains(got[1].opts.SkipDelete, "conan") {
		t.Fatalf("conan 仓取详情失败的包超过 20%% 时不该删：%+v", got)
	}
	// pypi 仓同步出错、或这一次没有同步它：python_packages 不删。
	for _, res := range [][]cnb.Result{{{Slug: "pypi", Pulled: 100, Error: "boom"}, {Slug: "conan", Pulled: 10}}, {{Slug: "conan", Pulled: 10}}} {
		if got := registryTargets(cfg, none, RegistryOptions{}, res); got[0].opts.Purge || got[0].opts.SkipDelete == "" {
			t.Fatalf("pypi 没有同步成功时不该删：%+v", got[0])
		}
	}
	// 列表是空的（0 个包）：不删。
	if got := registryTargets(cfg, none, RegistryOptions{}, []cnb.Result{{Slug: "pypi", Pulled: 100}, {Slug: "conan"}}); got[1].opts.Purge {
		t.Fatalf("conan 仓是空的时候不该删：%+v", got[1])
	}
	// 只采集给出的几个包：不删除任何行。
	got = registryTargets(cfg, none, RegistryOptions{Only: []string{"pypi/numpy", "conan/zlib"}}, ok)
	for i, tg := range got {
		if tg.opts.Purge || !strings.Contains(tg.opts.SkipDelete, "只采集给出的几个包") {
			t.Errorf("第 %d 次不该删：%+v", i+1, tg)
		}
	}
	// 只同步整个 conan 仓：conan 可以删，pypi 这一次没有同步。
	got = registryTargets(cfg, none, RegistryOptions{Only: []string{"conan"}}, []cnb.Result{{Slug: "conan", Pulled: 10}})
	if got[0].opts.Purge || !got[1].opts.Purge {
		t.Fatalf("只同步 conan 仓时不对：%+v", got)
	}
	// 环境变量把删除名单定成只有 pypi：不按仓库删除，python_packages 仍然可以删。
	got = registryTargets(cfg, config.Secrets{PurgeRegistries: "pypi"}, RegistryOptions{}, ok)
	if len(got) != 2 || !got[0].opts.Purge || got[1].opts.Purge || got[1].opts.SkipDelete == "" {
		t.Fatalf("删除名单里只有 pypi 时不对：%+v", got)
	}
	// 删除名单里没有 pypi：python_packages 也不删。
	if got := registryTargets(cfg, config.Secrets{PurgeRegistries: "conan"}, RegistryOptions{}, ok); got[0].opts.Purge || !got[1].opts.Purge {
		t.Fatalf("删除名单里没有 pypi 时 python_packages 不该删：%+v", got)
	}
}

// 只写 Python 两张表的方式（设置里 platform.tables 既有 python_wheels 又有 python_packages）：registry 这件事只写
// 这两张表——python_packages 只插入，python_wheels 按文件名插入；reg_packages 不在要写的表里。删除名单、只采集
// 给出的几个包都不改变这种方式（这种方式下不删除任何行）。
func TestRegistryTargetsPythonTables(t *testing.T) {
	cfg := config.Default()
	cfg.Platform.Tables = []string{"python_packages", "python_wheels"}
	want := []platformTarget{
		{table: "python_packages", opts: platform.ApplyOptions{InsertOnly: true, SkipDelete: "只写 Python 两张表的方式，不删除任何行"}},
		{table: "python_wheels"},
	}
	got := registryTargets(cfg, config.Secrets{PurgeRegistries: "pypi,conan"}, RegistryOptions{}, []cnb.Result{{Slug: "pypi", Type: "pypi", Pulled: 100}})
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("只写 Python 两张表时要写的表不对：得到 %+v，要的是 %+v", got, want)
	}
	for _, tg := range got {
		if tg.table == "reg_packages" || tg.opts.Purge {
			t.Errorf("这种方式下不写 reg_packages，也不删除：%+v", tg)
		}
	}
	got = registryTargets(cfg, config.Secrets{}, RegistryOptions{Only: []string{"pypi/numpy"}}, nil)
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("只采集给出的几个包时也是这两张表：得到 %+v", got)
	}
}

// testPlatformDB 在环境变量 OHPCD_TEST_PG_HOST 给了 PostgreSQL 的地址时打开测试用的平台数据库，并按约定的建表语句
// 重建那 9 张表（与 internal/platform 的连库测试用同一个库、同一份建表语句）；没有给时跳过。返回数据库与连接串。
// 口令从环境变量 OHPCD_TEST_PG_PASSWORD 读，不进命令的参数、不显示。
func testPlatformDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	host := os.Getenv("OHPCD_TEST_PG_HOST")
	if host == "" {
		t.Skip("没有设置 OHPCD_TEST_PG_HOST，跳过带数据库的测试")
	}
	envOr := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return def
	}
	user := url.User(envOr("OHPCD_TEST_PG_USER", "ohpcd_test"))
	if pw := os.Getenv("OHPCD_TEST_PG_PASSWORD"); pw != "" {
		user = url.UserPassword(user.Username(), pw)
	}
	dsn := fmt.Sprintf("postgres://%s@/%s?host=%s&port=%s&sslmode=disable", user.String(),
		envOr("OHPCD_TEST_PG_NAME", "ohpcd_artifacts_test"), host, envOr("OHPCD_TEST_PG_PORT", "5432"))
	db, err := platform.Open(context.Background(), dsn)
	if err != nil {
		t.Fatalf("连不上测试用的数据库：%v", err)
	}
	t.Cleanup(func() { db.Close() })
	ddl, err := os.ReadFile(filepath.Join("..", "platform", "testdata", "platform", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	execSQL(t, db, "DROP TABLE IF EXISTS hot_packages_stats, support_sync_state, npm_daily, npm_packages, python_support_daily,"+
		" python_support, python_wheels, python_packages, reg_packages, users CASCADE")
	execSQL(t, db, string(ddl))
	return db, dsn
}

func execSQL(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("执行语句失败：%v\n%s", err, q)
	}
}

func countSQL(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("查询失败：%v\n%s", err, q)
	}
	return n
}

// pythonFixture 是一次只采集 numpy 两个版本的 registry 运行：制品仓里有这两个版本标签，文件列表页里各有一个
// 为本平台编译的 wheel 文件。返回数据目录与设置。
func pythonFixture(t *testing.T) (*fixture, config.Config) {
	t.Helper()
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") +
		anchor("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "b1") + "</body></html>"
	cfg := f.config()
	cfg.Platform.Write = true
	cfg.Platform.Tables = []string{"python_packages", "python_wheels"}
	return f, cfg
}

// 只写 Python 两张表的方式下跑一次 registry：平台的 reg_packages 不动；python_packages 里已有的行不改、不删
// （版本写作 latest 的行、平台里有而制品仓里没有的行都留着），制品仓里有的包版本插进去；python_wheels 按文件名
// 插入，指向 python_packages 里同包名同版本的行，size 写采集时取到的文件大小。结果里写着两张表各插入、跳过多少行；再跑一遍不插入。
func TestRegistryWritesOnlyPythonTables(t *testing.T) {
	pdb, dsn := testPlatformDB(t)
	ctx := context.Background()
	execSQL(t, pdb, `INSERT INTO reg_packages (name, version, category, deps) VALUES ('keep', '1.0', 'ui', '[]')`)
	execSQL(t, pdb, `INSERT INTO python_packages (name, version, category, status, summary) VALUES
	    ('numpy', '1.26.4', 'utilities', 'adapted', '平台里的说明'), ('numpy', 'latest', 'utilities', 'adapted', ''),
	    ('gone', '1.0', 'utilities', 'adapted', '')`)
	f, cfg := pythonFixture(t)
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t", DatabaseURL: dsn}
	platformResults := func(report map[string]any) []platform.ApplyResult {
		t.Helper()
		pres, ok := report["platform"].([]platform.ApplyResult)
		if !ok || len(pres) != 2 || pres[0].Table != "python_packages" || pres[1].Table != "python_wheels" {
			t.Fatalf("结果里应当只有 python_packages 与 python_wheels 两张表：%v", report["platform"])
		}
		return pres
	}
	report, _, err := RunRegistry(ctx, cfg, sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	pres := platformResults(report)
	// 映像里 numpy 有两个版本：1.26.4 平台里已经有（跳过），2.2.6 插入。wheel 文件两个都插入。
	if p := pres[0]; p.Inserted != 1 || p.Skipped != 1 || p.Deleted != 0 || p.DeleteSkipped == "" {
		t.Fatalf("python_packages 的结果不对：%+v", p)
	}
	if p := pres[1]; p.Rows != 2 || p.Inserted != 2 || p.Skipped != 0 || p.WithoutPackage != 0 || p.WithoutSize != 0 {
		t.Fatalf("python_wheels 的结果不对：%+v", p)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM reg_packages`); n != 1 {
		t.Fatalf("只写 Python 两张表时不写 reg_packages，平台里应当还是 1 行，实际 %d", n)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM reg_packages WHERE name = 'keep'`); n != 1 {
		t.Fatal("reg_packages 里原有的行应当还在")
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM python_packages`); n != 4 {
		t.Fatalf("python_packages 应当是原有的 3 行加插入的 1 行，实际 %d", n)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM python_packages WHERE (name = 'numpy' AND version = '1.26.4' AND summary = '平台里的说明')
	    OR (name = 'numpy' AND version = 'latest') OR name = 'gone'`); n != 3 {
		t.Fatal("已有的行不改，版本写作 latest 的行、制品仓里没有的行不删")
	}
	// size 是采集时取到的文件大小（替身按文件名给出的数）。
	if n := countSQL(t, pdb, fmt.Sprintf(`SELECT COUNT(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE p.name = 'numpy' AND p.version IN ('2.2.6', '1.26.4') AND w.arch = 'aarch64' AND w.platform_tag = 'ohos_aarch64'
	      AND ((w.filename = 'numpy-2.2.6-cp312-cp312-ohos_aarch64.whl' AND w.size = %d)
	        OR (w.filename = 'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl' AND w.size = %d))`,
		sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"), sizeOf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl"))); n != 2 {
		t.Fatalf("python_wheels 应当有指向 numpy 两个版本的两行，带着取到的文件大小，实际 %d", n)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM python_wheels`); n != 2 {
		t.Fatalf("python_wheels 应当只有插入的两行，实际 %d", n)
	}
	// 再跑一遍：两张表都没有要插入的行。
	report, _, err = RunRegistry(ctx, cfg, sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	pres = platformResults(report)
	if p := pres[0]; p.Inserted != 0 || p.Skipped != 2 || p.Deleted != 0 {
		t.Fatalf("第二遍 python_packages 的结果不对：%+v", p)
	}
	if p := pres[1]; p.Inserted != 0 || p.Skipped != 2 || p.WithoutPackage != 0 {
		t.Fatalf("第二遍 python_wheels 的结果不对：%+v", p)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM python_wheels`); n != 2 {
		t.Fatalf("第二遍不应当多出行，实际 %d", n)
	}
}

// python_packages 没有写成时不写 python_wheels：wheel 行要指向 python_packages 里的行。出错时说清两件事。
func TestWritePlatformSkipsWheelsWhenPackagesFailed(t *testing.T) {
	pdb, dsn := testPlatformDB(t)
	execSQL(t, pdb, `ALTER TABLE python_packages RENAME COLUMN summary TO summary_x`)
	ctx := context.Background()
	f, cfg := pythonFixture(t)
	// 先把映像写进组件库（这一遍不写平台的表）。
	if _, _, err := RunRegistry(ctx, f.config(), config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := writePlatform(ctx, cfg, config.Secrets{DatabaseURL: dsn}, st,
		registryTargets(cfg, config.Secrets{}, RegistryOptions{}, nil), f.log)
	if err == nil || !strings.Contains(err.Error(), "没有这些列") || !strings.Contains(err.Error(), "python_packages 没有写成，不写 python_wheels") {
		t.Fatalf("应当报错并说清两张表的情况：%v", err)
	}
	if len(res) != 1 || res[0].Table != "python_packages" {
		t.Fatalf("结果里只应当有 python_packages 一张表：%+v", res)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM python_wheels`); n != 0 {
		t.Fatalf("python_wheels 不应当写，实际 %d 行", n)
	}
}

// 设置里 platform.tables 没有选的表不写，结果里记一笔（not_selected），不算出错：只写 Python 两张表时，
// 别的事涉及的表（例如 Conan 采集的 reg_packages）不动。
func TestWritePlatformNotSelected(t *testing.T) {
	pdb, dsn := testPlatformDB(t)
	ctx := context.Background()
	execSQL(t, pdb, `INSERT INTO reg_packages (name, version, category, deps) VALUES ('keep', '1.0', 'ui', '[]')`)
	f, cfg := pythonFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	res, err := writePlatform(ctx, cfg, config.Secrets{DatabaseURL: dsn}, st, conanTargets(), f.log)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || res[0].Table != "reg_packages" || !res[0].NotSelected || res[0].Inserted != 0 {
		t.Fatalf("没有选的表应当在结果里记一笔，不写：%+v", res)
	}
	if n := countSQL(t, pdb, `SELECT COUNT(*) FROM reg_packages WHERE name = 'keep'`); n != 1 {
		t.Fatal("reg_packages 里的行不应当动")
	}
}
