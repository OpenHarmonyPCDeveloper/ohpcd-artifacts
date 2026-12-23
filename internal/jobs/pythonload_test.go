package jobs

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// wheelsFixture 是一次采集：numpy 两个版本（2.2.6 有四个运行时版本的 wheel，1.26.4 有一个 3.12 的和一个纯 Python 的）、
// 制品仓里有文件但没有这个版本标签的 numpy 9.9.9、gsd（cp311-abi3）、charset-normalizer 两个版本（一个 3.12 的，一个纯 Python 的）。
// python_packages 5 行；写进 python_wheels 的是 7 个文件（纯 Python 的与没有版本标签的不算）；按设计稿第 8.2 节的七条规则
// 适配单元 10 个（3.12 四个，3.13、3.14、3.15 各两个），有 wheel 的包 3 个、包版本 4 个。
// 采集时替身给每个文件一个大小（sizeOf），所以这 7 个文件的大小都是知道的。
func wheelsFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4"), pkg("gsd", "5.0.1"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	f.pages["numpy"] = "<html><body>" + strings.Join([]string{
		anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1"),
		anchor("numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "a2"),
		anchor("numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", "a3"),
		anchor("numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", "a4"),
		anchor("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "b1"),
		anchor("numpy-1.26.4-py3-none-any.whl", "b2"),
		anchor("numpy-9.9.9-cp312-cp312-ohos_aarch64.whl", "c1"),
	}, "") + "</body></html>"
	f.pages["gsd"] = "<html><body>" + anchor("gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "d1") + "</body></html>"
	f.pages["charset-normalizer"] = "<html><body>" +
		anchor("charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "e1") +
		anchor("charset_normalizer-3.4.7-py3-none-any.whl", "e2") + "</body></html>"
	if _, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	return f
}

// wheelsFixtureSizedVersions 是 wheelsFixture 里有本平台 wheel 文件的版本数：取文件大小时每个版本请求版本详情接口一次。
const wheelsFixtureSizedVersions = 4

// python-load：从组件库生成装载、核对、撤回三个脚本，清单，wheel 文件的清单。数字与内容照上面的采集结果。
func TestPythonLoadGeneratesFiles(t *testing.T) {
	f := wheelsFixture(t)
	out := filepath.Join(t.TempDir(), "out")
	report, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]int{"python_packages_rows": 5, "python_wheels_rows": 7, "units": 10,
		"packages_with_wheels": 3, "versions_with_wheels": 4, "other_platform_tags": 0, "python_wheels_without_push_time": 0,
		"python_wheels_without_size": 0} {
		if got := report[name].(float64); int(got) != want {
			t.Errorf("%s：得到 %v，要的是 %d", name, got, want)
		}
	}
	byRuntime := report["units_by_runtime"].(map[string]any)
	for rt, want := range map[string]int{"3.12": 4, "3.13": 2, "3.14": 2, "3.15": 2} {
		if got := int(byRuntime[rt].(float64)); got != want {
			t.Errorf("%s 的适配单元：得到 %d，要的是 %d", rt, got, want)
		}
	}
	if report["out_dir"] != out {
		t.Errorf("结果里的输出目录不对：%v", report["out_dir"])
	}
	if files := report["ledger_files"].([]any); len(files) != 2 || files[0] != "python_packages.inserted.csv" || files[1] != "python_wheels.inserted.csv" {
		t.Errorf("结果里的台账文件名不对：%v", files)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	load := read("load.sql")
	for _, want := range []string{
		"\\copy ld_seen_pkg FROM PROGRAM 'f=python_packages.inserted.csv; if [ -f \"$f\" ]; then cat -- \"$f\"; else printf \"%s\\n\" \"id,name,version\"; fi' CSV HEADER",
		"RAISE EXCEPTION '台账目录里已经有一次装载记下的行",
		"\\if :{?target}",
		"\\if :{?ledger_dir}",
		"\\cd :ledger_dir",
		"SELECT (:'target' IN ('production', 'rehearsal')) AS ld_target_ok",
		"\\if :ld_is_production",
		"RAISE EXCEPTION '按生产的参数运行时装载以前 python_wheels 应当是空的",
		"-v target=production -v ledger_dir=<台账目录>",
		"INSERT INTO python_packages\n    (name, version, summary,",
		"ON CONFLICT (name, version) DO NOTHING",
		"ON CONFLICT (filename) DO NOTHING",
		"'aarch64', w.python_tag, w.abi_tag, w.platform_tag, w.filename, w.size, w.sha256",
		// uploaded_at 取版本标签的推送时间（世界时）；没有推送时间的行取装载的时刻。
		"INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256, uploaded_at)",
		"COALESCE(w.uploaded_at, now())",
		"sha256 text NOT NULL, size bigint NOT NULL, uploaded_at timestamptz) ON COMMIT DROP;",
		// 每一行：…、文件名、sha256、大小（字节）、uploaded_at。
		fmt.Sprintf("'b1',%d,'2026-06-02T00:00:00Z'::timestamptz)", sizeOf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl")),
		fmt.Sprintf("'a1',%d,'2026-06-01T00:00:00Z'::timestamptz)", sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl")),
		"python_wheels：插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻",
		"python_wheels：插入的行里大小没有取到、size 是 0（表示未知）",
		"python_wheels 的 uploaded_at 写文件所属版本标签的推送时间",
		"\\copy ld_pkg_ids TO 'python_packages.inserted.csv' CSV HEADER",
	} {
		if !strings.Contains(load, want) {
			t.Errorf("装载脚本里应当有 %q", want)
		}
	}
	// 没有版本标签的文件（numpy 9.9.9）与纯 Python 的 wheel 不写。
	if strings.Contains(load, "numpy-9.9.9") || strings.Contains(load, "py3-none-any") {
		t.Error("没有版本标签的文件、不是为本平台编译的 wheel 不该在装载脚本里")
	}
	if strings.Contains(load, "UPDATE") || strings.Contains(load, "DELETE FROM") {
		t.Error("装载脚本不该有更新或删除")
	}
	// 台账在提交以前写。
	if strings.Index(load, "\\copy ld_pkg_ids TO") > strings.Index(load, "COMMIT;") {
		t.Error("台账应当在提交以前写")
	}
	verify := read("verify.sql")
	for _, want := range []string{"BEGIN READ ONLY", "ROLLBACK;", "('3.12', 4), ('3.13', 2), ('3.14', 2), ('3.15', 2)",
		"SELECT count(*) AS 适配单元数, 10 AS 期望 FROM covered",
		// 第 4 节：uploaded_at 里写装载时刻的行数，期望是清单里的数（这里是 0）。
		"SELECT count(*) AS 写装载时刻的行数, 0 AS 期望 FROM python_wheels WHERE uploaded_at >= '", "::timestamptz;",
		"SELECT min(uploaded_at) AS uploaded_at最早, max(uploaded_at) AS uploaded_at最晚 FROM python_wheels;",
		// 第 5 节：大小未知的行数，期望是清单里的数（这里是 0）。
		"SELECT count(*) AS 大小未知的行数, 0 AS 期望 FROM python_wheels WHERE size = 0;",
		"SELECT count(*) AS 有大小的行数, COALESCE(sum(size), 0)::text AS 大小合计 FROM python_wheels WHERE size <> 0;"} {
		if !strings.Contains(verify, want) {
			t.Errorf("核对脚本里应当有 %q", want)
		}
	}
	if strings.Contains(verify, "INSERT") || strings.Contains(verify, "DELETE") || strings.Contains(verify, "UPDATE") {
		t.Error("核对脚本只读")
	}
	rollback := read("rollback.sql")
	for _, want := range []string{
		"\\copy rb_pkg FROM 'python_packages.inserted.csv' CSV HEADER",
		"\\if :{?target}",
		"\\if :{?ledger_dir}",
		"\\cd :ledger_dir",
		"-v target=production -v ledger_dir=<装载时的台账目录>",
		"DELETE FROM python_wheels WHERE id IN (SELECT id FROM rb_wheel);\nDELETE FROM python_packages WHERE id IN (SELECT id FROM rb_pkg);",
	} {
		if !strings.Contains(rollback, want) {
			t.Errorf("撤回脚本里应当有 %q", want)
		}
	}
	// 清单里的 SHA-256 与文件对得上（四个数据文件）。
	files := report["files_sha256"].(map[string]any)
	if len(files) != 4 {
		t.Fatalf("清单里应当有四个文件的 SHA-256：%v", files)
	}
	manifest, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"load.sql", "verify.sql", "rollback.sql", "python-wheels.tsv.gz"} {
		sum := sha256Hex(t, read(name))
		if sum != files[name] || !strings.Contains(string(manifest), sum) {
			t.Errorf("%s 的 SHA-256 不对：文件是 %s，清单里是 %v", name, sum, files[name])
		}
	}
	// wheel 文件的清单：带表头，每个文件一行，按文件名排序；最后两列是版本标签的推送时间（世界时）与文件的大小。
	zr, err := gzip.NewReader(strings.NewReader(read("python-wheels.tsv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	tsv, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(tsv), "\n"), "\n")
	wheelLine := func(name, version, py, abi, filename, at string) string {
		return strings.Join([]string{name, version, py, abi, "ohos_aarch64", "aarch64", filename, at,
			strconv.FormatInt(sizeOf(filename), 10)}, "\t")
	}
	for i, want := range []string{
		"name\tversion\tpython_tag\tabi_tag\tplatform_tag\tarch\tfilename\tuploaded_at\tsize",
		wheelLine("charset-normalizer", "3.4.9", "cp312", "cp312", "charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
		wheelLine("gsd", "5.0.1", "cp311", "abi3", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
		wheelLine("numpy", "1.26.4", "cp312", "cp312", "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "2026-06-02T00:00:00Z"),
		wheelLine("numpy", "2.2.6", "cp312", "cp312", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
		wheelLine("numpy", "2.2.6", "cp313", "cp313", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
		wheelLine("numpy", "2.2.6", "cp314", "cp314", "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
		wheelLine("numpy", "2.2.6", "cp315", "cp315", "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", "2026-06-01T00:00:00Z"),
	} {
		if len(lines) != 8 || lines[i] != want {
			t.Fatalf("wheel 文件的清单第 %d 行不对：\n 得到 %q\n 要是 %q", i, lines, want)
		}
	}
	// 输出目录里已经有这些文件时不覆盖。
	if _, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log); err == nil || !strings.Contains(err.Error(), "不覆盖") {
		t.Fatalf("第二次生成应当拒绝覆盖：%v", err)
	}
}

// 没有版本标签推送时间的 wheel 行：装载数据里它的 uploaded_at 是空值，装载时取装载的时刻，行数记在清单里；
// 推送时间不是带时区的写法、读不出来时不出装载数据，说出是哪个文件。
func TestPythonLoadPushTimeMissingOrMalformed(t *testing.T) {
	f := wheelsFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	// numpy 1.26.4 的版本标签没有推送时间；它有一个 wheel 文件。
	execSQL(t, st.DB(), `UPDATE registry_versions SET push_at = '' WHERE name = '1.26.4'`)
	out := filepath.Join(t.TempDir(), "out")
	report, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if report["python_wheels_without_push_time"] != float64(1) || report["python_wheels_rows"] != float64(7) {
		t.Fatalf("清单里没有推送时间的行数应当是 1：%v", report)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	load := read("load.sql")
	for _, want := range []string{
		// 没有推送时间的行：uploaded_at 是空值；大小照写。
		fmt.Sprintf("'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl','b1',%d,NULL)", sizeOf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl")),
		fmt.Sprintf("'numpy-2.2.6-cp312-cp312-ohos_aarch64.whl','a1',%d,'2026-06-01T00:00:00Z'::timestamptz)",
			sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl")),
	} {
		if !strings.Contains(load, want) {
			t.Errorf("装载脚本里应当有 %q", want)
		}
	}
	if !strings.Contains(read("verify.sql"), "SELECT count(*) AS 写装载时刻的行数, 1 AS 期望 FROM python_wheels") {
		t.Error("核对脚本第 4 节的期望应当是 1")
	}
	zr, err := gzip.NewReader(strings.NewReader(read("python-wheels.tsv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	tsv, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	// 没有推送时间的文件：清单里 uploaded_at 一列是空的，后面的大小照写。
	if !strings.Contains(string(tsv), fmt.Sprintf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl\t\t%d\n", sizeOf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl"))) ||
		strings.Contains(string(tsv), "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl\t2026") {
		t.Error("没有推送时间的文件，清单里 uploaded_at 一列应当是空的")
	}
	// 读不出来的写法（没有时区）：不出装载数据，说出是哪个文件，输出目录里不写文件。
	execSQL(t, st.DB(), `UPDATE registry_versions SET push_at = '2026-06-02 00:00:00' WHERE name = '1.26.4'`)
	out2 := filepath.Join(t.TempDir(), "out2")
	_, err = RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out2}, f.log)
	if err == nil || !strings.Contains(err.Error(), "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl") || !strings.Contains(err.Error(), "不是能认的时间") {
		t.Fatalf("推送时间读不出来时应当报错并说出文件：%v", err)
	}
	if entries, _ := os.ReadDir(out2); len(entries) != 0 {
		t.Fatalf("报错时不该写文件：%v", entries)
	}
}

// 大小没有取到的 wheel 文件（组件库里是空值）：装载数据里它的大小写 0（表示未知），行数记在清单里；
// 核对脚本第 5 节的期望是这个数。
func TestPythonLoadSizeMissing(t *testing.T) {
	f := wheelsFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	execSQL(t, st.DB(), `UPDATE registry_files SET size = NULL WHERE filename = 'gsd-5.0.1-cp311-abi3-ohos_aarch64.whl'`)
	out := filepath.Join(t.TempDir(), "out")
	report, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if report["python_wheels_without_size"] != float64(1) || report["python_wheels_rows"] != float64(7) {
		t.Fatalf("清单里大小没有取到的行数应当是 1：%v", report)
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if load := read("load.sql"); !strings.Contains(load, "'gsd-5.0.1-cp311-abi3-ohos_aarch64.whl','d1',0,'2026-06-01T00:00:00Z'::timestamptz)") ||
		!strings.Contains(load, fmt.Sprintf("'numpy-2.2.6-cp312-cp312-ohos_aarch64.whl','a1',%d,'2026-06-01T00:00:00Z'::timestamptz)",
			sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"))) {
		t.Error("装载脚本里没有取到大小的行应当写 0，取到的行写大小")
	}
	if !strings.Contains(read("verify.sql"), "SELECT count(*) AS 大小未知的行数, 1 AS 期望 FROM python_wheels WHERE size = 0;") {
		t.Error("核对脚本第 5 节的期望应当是 1")
	}
	zr, err := gzip.NewReader(strings.NewReader(read("python-wheels.tsv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	tsv, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(tsv), "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl\t2026-06-01T00:00:00Z\t0\n") {
		t.Error("没有取到大小的文件，清单里 size 一列应当是 0")
	}
}

// 用 psql 真的跑一遍装载、核对、撤回（找得到 psql、并且环境变量 OHPCD_TEST_PG_HOST 给了数据库时才运行）：
// 平台里已有的行不动；装载以后核对脚本的数与清单相同；再装载一次被挡住；撤回以后两张表回到装载以前的样子，
// 平台里原有的 wheel 行还在；撤回以后在同一个目录里再装载被挡住、撤回第二次时因为行已经不在而拒绝；换一个目录可以再装；
// 没有台账文件的目录里撤回不进行。装载与撤回脚本要带 -v target（production 或 rehearsal）与 -v ledger_dir（台账目录）两个参数，
// 台账文件写在 ledger_dir 指的目录里；有一个参数不带、target 不是约定的值、按生产的参数运行但 python_wheels 不是空的、台账目录不存在时，
// 都不做任何事。
func TestPythonLoadScriptsRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("找不到 psql，跳过用 psql 跑脚本的测试")
	}
	pdb, _ := testPlatformDB(t)
	execSQL(t, pdb, `INSERT INTO python_packages (name, version, category, status, summary) VALUES
	    ('numpy', '1.26.4', 'utilities', 'adapted', '平台里的说明'), ('unrelated', '1.0', 'utilities', 'adapted', '')`)
	execSQL(t, pdb, `INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256, uploaded_at)
	    VALUES ((SELECT id FROM python_packages WHERE name = 'unrelated'), 'aarch64', 'cp312', 'cp312', 'ohos_aarch64',
	            'unrelated-1.0-cp312-cp312-ohos_aarch64.whl', 999, '平台里的值', '2026-01-01T00:00:00Z')`)
	before := []int{countSQL(t, pdb, `SELECT count(*) FROM python_packages`), countSQL(t, pdb, `SELECT count(*) FROM python_wheels`)}
	f := wheelsFixture(t)
	out := filepath.Join(t.TempDir(), "out")
	ledger := filepath.Join(t.TempDir(), "ledger")
	if err := os.MkdirAll(ledger, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "load.sql")); err != nil {
		t.Fatal(err)
	}

	loadScript, rollbackScript := filepath.Join(out, "load.sql"), filepath.Join(out, "rollback.sql")
	ledgerArgs := func(dir string) []string { return []string{"-v", "target=rehearsal", "-v", "ledger_dir=" + dir} }
	unchanged := func() bool {
		t.Helper()
		return countSQL(t, pdb, `SELECT count(*) FROM python_packages`) == before[0] && countSQL(t, pdb, `SELECT count(*) FROM python_wheels`) == before[1]
	}
	// 参数不对时不做任何事：两张表不变，台账目录里没有写文件。这个库的 python_wheels 里有平台原有的 1 行，所以按生产的参数运行时被挡住。
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"不带参数", nil, "没有带 -v target"},
		{"不带台账目录", []string{"-v", "target=rehearsal"}, "没有带 -v ledger_dir"},
		{"target 不是约定的值", []string{"-v", "target=bogus", "-v", "ledger_dir=" + ledger}, "只能是 production 或 rehearsal"},
		{"按生产的参数但 python_wheels 不是空的", []string{"-v", "target=production", "-v", "ledger_dir=" + ledger}, "python_wheels 应当是空的"},
		{"台账目录不存在", []string{"-v", "target=rehearsal", "-v", "ledger_dir=" + filepath.Join(t.TempDir(), "missing")}, ""},
	} {
		got, err := runPsql(t, t.TempDir(), loadScript, c.args...)
		if err == nil || (c.want != "" && !strings.Contains(got, c.want)) {
			t.Errorf("%s：装载应当被挡住（%q）；出错：%v；输出：\n%s", c.name, c.want, err, got)
		}
		if !unchanged() {
			t.Fatalf("%s：被挡住以后两张表不应当变", c.name)
		}
		// 撤回脚本只检查两个参数（「python_wheels 是空的」只是装载脚本的要求）；参数不对时它也被挡住。
		rbWant := c.want
		if strings.Contains(c.want, "python_wheels") {
			rbWant = ""
		}
		if got, err := runPsql(t, t.TempDir(), rollbackScript, c.args...); err == nil || (rbWant != "" && !strings.Contains(got, rbWant)) {
			t.Errorf("%s：撤回应当被挡住（%q）；出错：%v；输出：\n%s", c.name, rbWant, err, got)
		}
		if !unchanged() {
			t.Fatalf("%s：撤回被挡住以后两张表不应当变", c.name)
		}
	}
	if entries, _ := os.ReadDir(ledger); len(entries) != 0 {
		t.Fatalf("被挡住时不该在台账目录里写文件：%v", entries)
	}

	// 装载：numpy 1.26.4 平台里已经有（不插入、不改）；其余 4 个包版本插入。wheel 文件 7 个都插入。
	got, err := runPsql(t, ledger, loadScript, ledgerArgs(ledger)...)
	if err != nil {
		t.Fatalf("装载失败：%v\n%s", err, got)
	}
	for _, want := range []string{"python_packages：这次给的行|5", "python_packages：插入|4", "python_packages：平台里已经有、没有动|1",
		"python_wheels：这次给的行|7", "python_wheels：插入|7", "python_wheels：平台里已经有、没有动|0", "python_wheels：包版本不在 python_packages 里、没有写|0"} {
		if !strings.Contains(got, want) {
			t.Errorf("装载的结果里应当有 %q；输出是：\n%s", want, got)
		}
	}
	// 第一次装载时台账文件还不存在：没有出错的信息。
	if strings.Contains(got, "ERROR") || strings.Contains(got, "错误") {
		t.Errorf("第一次装载的输出里不该有出错的信息：\n%s", got)
	}
	loaded := got // 装载的输出（下面核对、撤回的输出另看）
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_packages WHERE name = 'numpy' AND version = '1.26.4' AND summary = '平台里的说明'`); got != 1 {
		t.Error("平台里已有的行不应当改")
	}
	if n := []int{countSQL(t, pdb, `SELECT count(*) FROM python_packages`), countSQL(t, pdb, `SELECT count(*) FROM python_wheels`)}; n[0] != before[0]+4 || n[1] != before[1]+7 {
		t.Fatalf("装载以后两张表应当各多 4 行与 7 行，得到 %v（装载以前 %v）", n, before)
	}
	// 撤回脚本不带参数时不做任何事。
	if got, err := runPsql(t, ledger, rollbackScript); err == nil || !strings.Contains(got, "没有带 -v target") {
		t.Fatalf("不带参数的撤回应当被挡住：%v\n%s", err, got)
	}
	if n := countSQL(t, pdb, `SELECT count(*) FROM python_wheels`); n != before[1]+7 {
		t.Fatal("不带参数的撤回被挡住以后表不应当变")
	}
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels WHERE filename <> 'unrelated-1.0-cp312-cp312-ohos_aarch64.whl'
	    AND (arch <> 'aarch64' OR uploaded_at IS NULL)`); got != 0 {
		t.Error("装载进去的 wheel 行 arch 应当是 aarch64、uploaded_at 有值")
	}
	// size 是组件库里的大小（字节）。
	if got := countSQL(t, pdb, fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = 'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl' AND size = %d`,
		sizeOf("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl"))); got != 1 {
		t.Error("装载进去的 wheel 行的 size 应当是组件库里的大小")
	}
	// uploaded_at 是版本标签的推送时间（世界时）：numpy 2.2.6 的四个文件是 2026-06-01，numpy 1.26.4 的那个是 2026-06-02；
	// 平台里原有的 unrelated 那一行是装载以前写入的，这里是它自己的时间。
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels WHERE filename LIKE 'numpy-2.2.6-%' AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz`); got != 4 {
		t.Errorf("numpy 2.2.6 的四个 wheel 行的 uploaded_at 应当是版本标签的推送时间，实际 %d 行", got)
	}
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels WHERE filename = 'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl'
	    AND uploaded_at = '2026-06-02T00:00:00Z'::timestamptz`); got != 1 {
		t.Error("numpy 1.26.4 的 wheel 行的 uploaded_at 应当是它那个版本标签的推送时间")
	}
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels WHERE filename LIKE 'unrelated%' AND uploaded_at = '2026-01-01T00:00:00Z'::timestamptz`); got != 1 {
		t.Error("平台里原有的 wheel 行的 uploaded_at 不应当被改")
	}
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE p.name = 'numpy' AND p.version = '1.26.4' AND w.filename = 'numpy-1.26.4-cp312-cp312-ohos_aarch64.whl' AND w.sha256 = 'b1'`); got != 1 {
		t.Error("numpy 1.26.4 的 wheel 应当指向平台里原有的那一行")
	}
	ledgerLines := func(name string) int {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(ledger, name))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		return len(lines) - 1
	}
	if ledgerLines("python_packages.inserted.csv") != 4 || ledgerLines("python_wheels.inserted.csv") != 7 {
		t.Fatal("台账里应当记下插入的 4 行与 7 行")
	}

	// 核对：适配单元按运行时版本是 4、2、2、2，合计 10，与清单相同（平台里原有的 unrelated 那一行也算一个）。
	got, err = runPsql(t, ledger, filepath.Join(out, "verify.sql"))
	if err != nil {
		t.Fatalf("核对失败：%v\n%s", err, got)
	}
	if !strings.Contains(got, "3.12|5|4") || !strings.Contains(got, "3.13|2|2") || !strings.Contains(got, "3.14|2|2") ||
		!strings.Contains(got, "3.15|2|2") || !strings.Contains(got, "11|10") {
		t.Errorf("核对脚本的结果不对；输出是：\n%s", got)
	}
	// 第 4 节：这次装入的 7 行都有版本标签的推送时间，写装载时刻的行数是 0，与清单相同。
	if i := strings.Index(got, "写装载时刻的行数|期望"); i < 0 || !strings.Contains(got[i:], "\n0|0\n") {
		t.Errorf("核对脚本第 4 节的结果不对；输出是：\n%s", got)
	}
	if n := strings.Count(loaded, "python_wheels：插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻|0"); n != 1 {
		t.Errorf("装载的结果里应当有「写装载时刻的行数」是 0 的一行（实际 %d 处）；输出是：\n%s", n, loaded)
	}
	if n := strings.Count(loaded, "python_wheels：插入的行里大小没有取到、size 是 0（表示未知）|0"); n != 1 {
		t.Errorf("装载的结果里应当有「大小没有取到的行数」是 0 的一行（实际 %d 处）；输出是：\n%s", n, loaded)
	}
	// 第 5 节：这次装入的 7 行都有大小，大小未知的行数是 0，与清单相同；有大小的是 8 行（加上平台里原有的 unrelated 那一行），
	// 合计是 7 个文件的大小加平台里原有那一行的 999。
	sum := 999
	for _, fn := range []string{"charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl",
		"numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl",
		"numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl"} {
		sum += int(sizeOf(fn))
	}
	if i := strings.Index(got, "大小未知的行数|期望"); i < 0 || !strings.Contains(got[i:], "\n0|0\n") {
		t.Errorf("核对脚本第 5 节的结果不对；输出是：\n%s", got)
	}
	if !strings.Contains(got, fmt.Sprintf("有大小的行数|大小合计\n8|%d\n", sum)) {
		t.Errorf("核对脚本第 5 节应当给出有大小的行数与合计（8 行，合计 %d）；输出是：\n%s", sum, got)
	}
	// 最早的是平台里原有的那一行（2026-01-01），最晚的是 numpy 1.26.4 的版本标签的推送时间（2026-06-02）。
	if !strings.Contains(got, "uploaded_at最早|uploaded_at最晚") || !strings.Contains(got, "2026-01-01") || !strings.Contains(got, "2026-06-02") {
		t.Errorf("核对脚本第 4 节应当给出 uploaded_at 最早、最晚的值；输出是：\n%s", got)
	}

	// 再装载一次：台账目录里已经有上一次记下的行，被挡住，两张表不变。
	if got, err := runPsql(t, ledger, loadScript, ledgerArgs(ledger)...); err == nil || !strings.Contains(got, "台账目录里已经有一次装载记下的行") {
		t.Fatalf("第二次装载应当被挡住：%v\n%s", err, got)
	}
	if n := countSQL(t, pdb, `SELECT count(*) FROM python_wheels`); n != before[1]+7 {
		t.Fatal("第二次装载被挡住以后表不应当变")
	}
	// 撤回：只删这次装入的行。
	got, err = runPsql(t, ledger, rollbackScript, ledgerArgs(ledger)...)
	if err != nil {
		t.Fatalf("撤回失败：%v\n%s", err, got)
	}
	if !strings.Contains(got, "python_wheels：删除|7") || !strings.Contains(got, "python_packages：删除|4") {
		t.Errorf("撤回的结果不对；输出是：\n%s", got)
	}
	if n := []int{countSQL(t, pdb, `SELECT count(*) FROM python_packages`), countSQL(t, pdb, `SELECT count(*) FROM python_wheels`)}; n[0] != before[0] || n[1] != before[1] {
		t.Fatalf("撤回以后两张表应当回到装载以前：%v（装载以前 %v）", n, before)
	}
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels WHERE filename = 'unrelated-1.0-cp312-cp312-ohos_aarch64.whl' AND size = 999 AND sha256 = '平台里的值'`); got != 1 {
		t.Error("撤回不该动平台里原有的 wheel 行")
	}
	// 撤回以后台账文件还在：同一个目录里再装载被挡住；撤回第二次时台账里的行已经不在，拒绝。
	if got, err := runPsql(t, ledger, loadScript, ledgerArgs(ledger)...); err == nil || !strings.Contains(got, "台账目录里已经有一次装载记下的行") {
		t.Fatalf("撤回以后在同一个目录里装载应当被挡住：%v\n%s", err, got)
	}
	if got, err := runPsql(t, ledger, rollbackScript, ledgerArgs(ledger)...); err == nil || !strings.Contains(got, "已经不在了") {
		t.Fatalf("第二次撤回应当拒绝：%v\n%s", err, got)
	}
	// 换一个空的目录可以再装一次。
	again := filepath.Join(t.TempDir(), "again")
	if err := os.MkdirAll(again, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := runPsql(t, again, loadScript, ledgerArgs(again)...); err != nil {
		t.Fatalf("换目录以后装载失败：%v\n%s", err, got)
	}
	if n := countSQL(t, pdb, `SELECT count(*) FROM python_wheels`); n != before[1]+7 {
		t.Fatal("换台账目录装载以后表应当与第一次装载以后相同")
	}
}

// runPsql 在 dir 目录里用 psql 跑一个脚本（args 是它后面的参数），返回输出与出错。连接参数只从环境变量 OHPCD_TEST_PG_* 换成 psql 的环境变量，
// 不进命令的参数。
func runPsql(t *testing.T, dir, script string, args ...string) (string, error) {
	t.Helper()
	return runPsqlWith(t, dir, "", script, args...)
}

// runPsqlWith 与 runPsql 相同；onlyPath 不为空时 PATH 里只留这个目录：psql 用符号链接放进去（runPsqlNoGzip 用：
// 这台机器上找不到 gzip）。不放 psql 所在的整个目录，因为有的机器上 gzip 与 psql 在同一个目录里。
func runPsqlWith(t *testing.T, dir, onlyPath, script string, args ...string) (string, error) {
	t.Helper()
	envOr := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return v
		}
		return def
	}
	// 本机的命令（cat）要找得到：PATH 只有 psql 所在的目录与系统的几个目录。
	psqlPath, err := exec.LookPath("psql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Dir(psqlPath) + ":/usr/local/bin:/usr/bin:/bin"
	if onlyPath != "" {
		if err := os.Symlink(psqlPath, filepath.Join(onlyPath, "psql")); err != nil {
			t.Fatalf("在 %s 里放 psql 的链接失败：%v", onlyPath, err)
		}
		path = onlyPath
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "PATH=") {
			env = append(env, kv)
		}
	}
	env = append(env, "PATH="+path,
		"PGHOST="+os.Getenv("OHPCD_TEST_PG_HOST"),
		"PGPORT="+envOr("OHPCD_TEST_PG_PORT", "5432"),
		"PGUSER="+envOr("OHPCD_TEST_PG_USER", "ohpcd_test"),
		"PGDATABASE="+envOr("OHPCD_TEST_PG_NAME", "ohpcd_artifacts_test"),
		"PGCONNECT_TIMEOUT=10")
	if pw := os.Getenv("OHPCD_TEST_PG_PASSWORD"); pw != "" {
		env = append(env, "PGPASSWORD="+pw)
	}
	cmd := exec.Command(psqlPath, append([]string{"-X", "-A", "-P", "pager=off", "-v", "ON_ERROR_STOP=1"}, append(args, "-f", filepath.ToSlash(script))...)...)
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// sha256Hex 是一段内容的 SHA-256（十六进制）。
func sha256Hex(t *testing.T, s string) string {
	t.Helper()
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}
