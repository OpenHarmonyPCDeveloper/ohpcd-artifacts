package jobs

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/pyload"
)

// python-load 生成的四个数据文件不因为加入 python-reload 而变：生成时间固定时，四个文件的 SHA-256 是这几个值
// （2026-12-23 在加入 python-reload 以前量到的）。load.sql 里写成 ISO 时间的 uploaded_at 字面量随采集的时刻变，
// 比较以前换成固定的写法。
func TestPythonLoadOutputUnchanged(t *testing.T) {
	f := wheelsFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	out := filepath.Join(t.TempDir(), "out")
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	if _, err := pyload.Generate(context.Background(), st, pyload.Options{OutDir: out, Now: now}); err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`'\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z'::timestamptz`)
	for name, want := range map[string]string{
		"load.sql":             "fc01f22e6ee307bfc7b60e6629280618c91d63e867261604b430ac22e09dd24f",
		"verify.sql":           "4f172e86f642cb4c5c371fe29d6381aaf06108488f5153b3f40bc1b1d9266d9e",
		"rollback.sql":         "e85f4c94dadef1f4553cf44900f26f8041bfd4b2755fd749e7b817d41296ba15",
		"python-wheels.tsv.gz": "73b193f0e2a5bc69fa2a75ec6b2c60ca735b20cadd492cb30d608ac7bb7405da",
	} {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "load.sql" {
			b = literal.ReplaceAll(b, []byte("'<T>'::timestamptz"))
		}
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s 变了：现在的 SHA-256 是 %s，加入 python-reload 以前是 %s", name, got, want)
		}
	}
}

// python-reload：从组件库生成再次装载用的装载、核对、撤回三个脚本，清单，wheel 文件的清单。文件名与 python-load 相同，
// 内容不同：装载脚本带 expect_db 与 expect_wheels 两个参数的检查，更新已有的行（uploaded_at、size、sha256），记三个台账；
// 核对脚本有逐行核对，有不相同的行时按类别列出文件名，没有 gzip 时明确报出「第 6 节没有运行」，每一节没有发现不对时打印一行「第 N 节：通过」；
// 撤回脚本把更新过的行改回去。装载脚本自己不回显语句的执行回执，加 -q 运行时输出不变（架构会话第 59 条）。
// python-load 的清单里没有 mode 一项。
func TestPythonReloadGeneratesFiles(t *testing.T) {
	f := wheelsFixture(t)
	out := filepath.Join(t.TempDir(), "out")
	report, err := RunPythonReload(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if report["mode"] != "reload" || report["generator"] != "ohpcd-artifacts python-reload" {
		t.Errorf("清单里的 mode 与 generator 不对：%v / %v", report["mode"], report["generator"])
	}
	if files := report["ledger_files"].([]any); len(files) != 3 || files[0] != "python_packages.inserted.csv" ||
		files[1] != "python_wheels.inserted.csv" || files[2] != "python_wheels.updated.csv" {
		t.Errorf("结果里的台账文件名不对：%v", files)
	}
	for name, want := range map[string]int{"python_packages_rows": 5, "python_wheels_rows": 7, "units": 10} {
		if got := report[name].(float64); int(got) != want {
			t.Errorf("%s：得到 %v，要的是 %d", name, got, want)
		}
	}
	out1 := filepath.Join(t.TempDir(), "out1")
	report1, err := RunPythonLoad(context.Background(), f.paths, PythonLoadOptions{OutDir: out1}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := report1["mode"]; ok || report1["generator"] != "ohpcd-artifacts python-load" {
		t.Errorf("python-load 的清单不该有 mode 一项，generator 应当是 python-load：%v", report1)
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
		"-v target=production -v ledger_dir=<台账目录> -v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数>",
		"\\if :{?expect_db}",
		"\\if :{?expect_wheels}",
		"SELECT (current_database() = :'expect_db') AS ld_db_ok,",
		"RAISE EXCEPTION '实际连到的库不是 -v expect_db 给的库。不做任何事。';",
		"RAISE EXCEPTION 'python_wheels 现在的行数与 -v expect_wheels 不相同",
		"\\echo 实际连到的库：",
		"\\copy ld_seen_upd FROM PROGRAM 'f=python_wheels.updated.csv;",
		"WHERE NOT EXISTS (SELECT 1 FROM ld_wheel_ids i WHERE i.id = w.id);",
		"WHERE old_uploaded_at IS DISTINCT FROM new_uploaded_at OR old_size <> new_size OR old_sha256 <> new_sha256;",
		"UPDATE python_wheels w\nSET uploaded_at = u.new_uploaded_at, size = u.new_size::integer, sha256 = u.new_sha256",
		"\\copy ld_pkg_ids TO 'python_packages.inserted.csv' CSV HEADER",
		"\\copy ld_wheel_ids TO 'python_wheels.inserted.csv' CSV HEADER",
		"\\copy ld_upd TO 'python_wheels.updated.csv' CSV HEADER",
		"id,filename,old_uploaded_at,old_size,new_uploaded_at,new_size,old_sha256,new_sha256",
		"python_wheels：已有的行里更新了",
		"python_wheels：已有的行里 uploaded_at 与 size 都改了",
		"python_wheels：已有的行里只改了 uploaded_at",
		"python_wheels：已有的行里只改了 size",
		"python_wheels：已有的行里只改了 sha256",
		"python_wheels：已有的行里 sha256 改了",
		"python_wheels：已有的行里这次的数据没有 sha256、sha256 没有改",
		"python_wheels：已有的行里没有改（这次的数据里是未知的值，或者与平台里的相同）",
		"python_wheels：文件名相同、包的版本不同、没有改",
		"python_wheels：平台里的行里这次的数据没有给的（没有动）",
		// 开头的说明与实际一致：台账写进 -v ledger_dir 指定的目录，是三个文件；脚本自己不回显语句的执行回执（架构会话第 59 条）。
		"记进 -v ledger_dir 指定的台账目录里的三个台账文件",
		"python_packages.inserted.csv、python_wheels.inserted.csv、python_wheels.updated.csv",
		"运行时不加 -q 也是这样；加了 -q 输出也不变。",
		"\\set ON_ERROR_STOP on\n\\set QUIET on\n",
	} {
		if !strings.Contains(load, want) {
			t.Errorf("装载脚本里应当有 %q", want)
		}
	}
	if strings.Contains(load, "当前目录里的两个台账文件") || strings.Contains(load, "\\set QUIET off") {
		t.Error("装载脚本开头的说明应当写台账目录与三个台账文件，并且不把回显打开")
	}
	// 再次装载不要求 python_wheels 是空的；不删除任何行。
	if strings.Contains(load, "ld_is_production") || strings.Contains(load, "python_wheels 应当是空的") {
		t.Error("再次装载的装载脚本不该要求 python_wheels 是空的")
	}
	if strings.Contains(load, "DELETE FROM") {
		t.Error("装载脚本不该删除")
	}
	if strings.Index(load, "\\copy ld_upd TO") > strings.Index(load, "COMMIT;") {
		t.Error("台账应当在提交以前写")
	}
	verify := read("verify.sql")
	for _, want := range []string{
		"-v expect_db=<库名> -v expect_wheels=<装载以前 python_wheels 的行数> -v ledger_dir=<装载时的台账目录> -v data_dir=<这个脚本所在的目录>",
		"\\if :{?expect_db}",
		"\\if :{?expect_wheels}",
		"\\if :{?ledger_dir}",
		"\\if :{?data_dir}",
		"RAISE EXCEPTION '实际连到的库不是 -v expect_db 给的库。不做任何事。';",
		"BEGIN READ ONLY",
		"\\copy v_pkg FROM 'python_packages.inserted.csv' CSV HEADER",
		"\\copy v_wheel FROM 'python_wheels.inserted.csv' CSV HEADER",
		"\\copy v_upd FROM 'python_wheels.updated.csv' CSV HEADER",
		"old_sha256 text NOT NULL, new_sha256 text NOT NULL",
		"CREATE TEMP TABLE v_diff (kind text NOT NULL, filename text NOT NULL);",
		"RAISE EXCEPTION '第 1 节：python_wheels 现在有 % 行，装载以前的行数加这次插入的行数是 % 行，不相同'",
		"OR w.sha256 <> r.new_sha256;",
		"RAISE EXCEPTION '第 2 节：这次更新的 python_wheels 的行里有 % 行已经不在了，或者文件名、uploaded_at、size、sha256 与这次装载写进去的不同', bad;",
		"SELECT count(*) AS 适配单元数, 10 AS 期望 FROM covered",
		"python_wheels：这次更新的行里 sha256 改了",
		"python_wheels：这次更新的行里只改了 sha256",
		"\\copy v_gzip FROM PROGRAM 'if command -v gzip >/dev/null 2>&1; then echo ok; else echo missing; fi'",
		"\\echo 第 6 节没有运行：这台机器上没有 gzip，解不开 python-wheels.tsv.gz。核对没有完成。",
		"RAISE EXCEPTION '第 6 节没有运行：这台机器上没有 gzip，解不开 python-wheels.tsv.gz。核对没有完成。';",
		"\\copy v_data FROM PROGRAM 'gzip -dc python-wheels.tsv.gz' CSV DELIMITER E'\\t' HEADER",
		"UNION ALL SELECT 'sha', filename FROM same WHERE sha256 <> '' AND table_sha256 <> sha256",
		"UNION ALL SELECT 'tag', filename FROM same WHERE table_python_tag <> python_tag",
		"'sha256 与表里不同的文件（数据里没有 sha256 的不比）'",
		"RAISE EXCEPTION '第 6 节：表里的行与这次的数据有不相同的（数据里有而表里没有 %，大小不同 %，uploaded_at 不同 %，sha256 不同 %，标记不同 %）'",
		"SELECT (SELECT count(*) FROM v_diff) > 0 AS ld_has_diff",
		"WHERE d.rn <= 20",
		"\\echo （每一类最多列 20 个文件名。）",
		"\\echo 第 1 节：通过",
		"\\echo 第 2 节：通过",
		"\\echo 第 3 节：通过",
		"\\echo 第 4 节：通过",
		"\\echo 第 5 节：通过",
		"\\echo 第 6 节：通过",
		"SELECT '核对完成' AS 结果;",
	} {
		if !strings.Contains(verify, want) {
			t.Errorf("核对脚本里应当有 %q", want)
		}
	}
	// 每一节结束处打印一行「第 N 节：通过」（架构会话第 59 条）：六行各一处；带「结果」一栏的查询只剩最后的「核对完成」。
	for n := 1; n <= 6; n++ {
		if c := strings.Count(verify, fmt.Sprintf("\\echo 第 %d 节：通过\n", n)); c != 1 {
			t.Errorf("核对脚本里「第 %d 节：通过」应当恰好打印一处，现在是 %d 处", n, c)
		}
	}
	if strings.Count(verify, " AS 结果;") != 1 {
		t.Error("核对脚本里带「结果」一栏的查询应当只剩最后的「核对完成」")
	}
	// 「核对完成」只在第 6 节以后打印；核对脚本不写表。
	if strings.Index(verify, "第 6 节没有运行：") > strings.Index(verify, "SELECT '核对完成'") {
		t.Error("没有 gzip 的报错应当在「核对完成」以前")
	}
	// 核对脚本不改平台的表：只有写进临时表（v_exp、v_diff、v_bad）的三条 INSERT，没有别的 INSERT、UPDATE、DELETE。
	if strings.Count(verify, "INSERT") != 3 || !strings.Contains(verify, "INSERT INTO v_exp VALUES") || !strings.Contains(verify, "INSERT INTO v_diff\n") ||
		!strings.Contains(verify, "INSERT INTO v_bad\n") {
		t.Error("核对脚本里只该有写进临时表的三条 INSERT")
	}
	if strings.Contains(verify, "UPDATE ") || strings.Contains(verify, "DELETE") {
		t.Error("核对脚本只读")
	}
	// 核对的语句在一个只读事务里；只读事务里不能建表，所以临时表在事务以前建。
	if i, j, k := strings.Index(verify, "CREATE TEMP TABLE v_bad"), strings.Index(verify, "BEGIN READ ONLY"), strings.Index(verify, "INSERT INTO v_bad"); !(i < j && j < k) {
		t.Error("临时表应当在只读事务以前建")
	}
	if i, j, k := strings.Index(verify, "CREATE TEMP TABLE v_diff"), strings.Index(verify, "BEGIN READ ONLY"), strings.Index(verify, "INSERT INTO v_diff"); !(i < j && j < k) {
		t.Error("记不相同的行的临时表应当在只读事务以前建")
	}
	rollback := read("rollback.sql")
	for _, want := range []string{
		"-v target=production -v ledger_dir=<装载时的台账目录> -v expect_db=<库名>",
		"\\if :{?expect_db}",
		"RAISE EXCEPTION '实际连到的库不是 -v expect_db 给的库。不做任何事。';",
		"\\copy rb_pkg FROM 'python_packages.inserted.csv' CSV HEADER",
		"\\copy rb_wheel FROM 'python_wheels.inserted.csv' CSV HEADER",
		"\\copy rb_upd FROM 'python_wheels.updated.csv' CSV HEADER",
		"RAISE EXCEPTION '台账里记的更新过的 python_wheels 的行里有 % 行的 uploaded_at、size 或 sha256 在装载以后又变了（别的程序写入的），不撤回'",
		"DELETE FROM python_wheels WHERE id IN (SELECT id FROM rb_wheel);\nDELETE FROM python_packages WHERE id IN (SELECT id FROM rb_pkg);",
		"UPDATE python_wheels w SET uploaded_at = r.old_uploaded_at, size = r.old_size, sha256 = r.old_sha256 FROM rb_upd r WHERE w.id = r.id;",
		"python_wheels：改回台账里记的值",
	} {
		if !strings.Contains(rollback, want) {
			t.Errorf("撤回脚本里应当有 %q", want)
		}
	}
	// 撤回在装载以后运行，行数已经变了，所以不带 expect_wheels。
	if strings.Contains(rollback, "expect_wheels") {
		t.Error("撤回脚本不该带 expect_wheels")
	}
	// 清单里的 SHA-256 与文件对得上（四个数据文件）。
	files := report["files_sha256"].(map[string]any)
	if len(files) != 4 {
		t.Fatalf("清单里应当有四个文件的 SHA-256：%v", files)
	}
	for _, name := range []string{"load.sql", "verify.sql", "rollback.sql", "python-wheels.tsv.gz"} {
		if sum := sha256Hex(t, read(name)); sum != files[name] {
			t.Errorf("%s 的 SHA-256 不对：文件是 %s，清单里是 %v", name, sum, files[name])
		}
	}
	// wheel 文件的清单：与 python-load 相同的 9 列，最后多一列 sha256。
	zr, err := gzip.NewReader(strings.NewReader(read("python-wheels.tsv.gz")))
	if err != nil {
		t.Fatal(err)
	}
	tsv, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(tsv), "\n"), "\n")
	wheelLine := func(name, version, py, abi, filename, at, sha string) string {
		return strings.Join([]string{name, version, py, abi, "ohos_aarch64", "aarch64", filename, at,
			strconv.FormatInt(sizeOf(filename), 10), sha}, "\t")
	}
	for i, want := range []string{
		"name\tversion\tpython_tag\tabi_tag\tplatform_tag\tarch\tfilename\tuploaded_at\tsize\tsha256",
		wheelLine("charset-normalizer", "3.4.9", "cp312", "cp312", "charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "e1"),
		wheelLine("gsd", "5.0.1", "cp311", "abi3", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "d1"),
		wheelLine("numpy", "1.26.4", "cp312", "cp312", "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "2026-06-02T00:00:00Z", "b1"),
		wheelLine("numpy", "2.2.6", "cp312", "cp312", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "a1"),
		wheelLine("numpy", "2.2.6", "cp313", "cp313", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "a2"),
		wheelLine("numpy", "2.2.6", "cp314", "cp314", "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "a3"),
		wheelLine("numpy", "2.2.6", "cp315", "cp315", "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", "2026-06-01T00:00:00Z", "a4"),
	} {
		if len(lines) != 8 || lines[i] != want {
			t.Fatalf("wheel 文件的清单第 %d 行不对：\n 得到 %q\n 要是 %q", i, lines, want)
		}
	}
}

// 用 psql 真的跑一遍再次装载的装载、核对、撤回（找得到 psql、并且环境变量 OHPCD_TEST_PG_HOST 给了数据库时才运行）。
// 平台里先放好照第一次装载以后的样子：numpy 1.26.4 的一个文件与 numpy 2.2.6 的三个文件（size 是 0 或已经是
// 对的值，uploaded_at 是装载的时刻或已经是推送时间，sha256 是旧的值或已经是数据里的值）、一个文件名与这次的数据相同但包的版本
// 不同的行、一个这次的数据没有给的行。装载：只插入平台里没有的行，更新该更新的四行（三列里至少一列不同；其中一行只换了 sha256），
// 另外两行不动；参数不对（连到的库不是 expect_db 给的库、expect_wheels 与表里的行数不相等……）时不做任何事；核对通过，
// 包的版本不同的那一行单列出来；有一处不相同时报错并按类别列出文件名，没有 gzip 时明确报出「第 6 节没有运行」；
// 撤回以后两张表与装载以前完全相同（sha256 也改回）；更新过的行在装载以后又变了时不撤回。然后换一份数据（numpy 2.2.6 没有推送时间、
// 一个文件没有取到大小、也没有 sha256）再装载一次：是未知值的那一项不改。
func TestPythonReloadScriptsRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("psql"); err != nil {
		t.Skip("找不到 psql，跳过用 psql 跑脚本的测试")
	}
	pdb, _ := testPlatformDB(t)
	dbName := os.Getenv("OHPCD_TEST_PG_NAME")
	if dbName == "" {
		dbName = "ohpcd_artifacts_test"
	}
	f := wheelsFixture(t)
	files := []string{"numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl",
		"numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl"}
	sized := func(i int) string { return strconv.FormatInt(sizeOf(files[i]), 10) }
	// 平台里现有的数据。numpy 1.26.4 的文件：size、uploaded_at 与 sha256 都要改；numpy 2.2.6 的 cp312：只改 size；
	// cp313：改 uploaded_at 与 sha256；cp314：只改 sha256。gsd 的文件名与数据里的相同，但属于另一个包版本。
	execSQL(t, pdb, `INSERT INTO python_packages (name, version, category, status, summary) VALUES
	    ('numpy', '1.26.4', 'utilities', 'adapted', '平台里的说明'), ('numpy', '2.2.6', 'utilities', 'adapted', ''),
	    ('gsd', '0.0.1', 'utilities', 'adapted', ''), ('unrelated', '1.0', 'utilities', 'adapted', '')`)
	execSQL(t, pdb, fmt.Sprintf(`INSERT INTO python_wheels (package_id, arch, python_tag, abi_tag, platform_tag, filename, size, sha256, uploaded_at)
	  SELECT p.id, 'aarch64', t.py, t.abi, 'ohos_aarch64', t.filename, t.size, t.sha, t.uploaded_at::timestamptz
	  FROM (VALUES
	    ('numpy', '1.26.4', 'cp312', 'cp312', '%s', 0, '旧-b1', '2026-12-22T10:00:00Z'),
	    ('numpy', '2.2.6', 'cp312', 'cp312', '%s', 0, 'a1', '2026-06-01T00:00:00Z'),
	    ('numpy', '2.2.6', 'cp313', 'cp313', '%s', %s, '旧-a2', '2026-12-22T10:00:00Z'),
	    ('numpy', '2.2.6', 'cp314', 'cp314', '%s', %s, '旧-a3', '2026-06-01T00:00:00Z'),
	    ('gsd', '0.0.1', 'cp311', 'abi3', 'gsd-5.0.1-cp311-abi3-ohos_aarch64.whl', 777, '平台里的值', '2026-12-22T10:00:00Z'),
	    ('unrelated', '1.0', 'cp312', 'cp312', 'unrelated-1.0-cp312-cp312-ohos_aarch64.whl', 999, '平台里的值', '2026-01-01T00:00:00Z')
	  ) AS t(name, version, py, abi, filename, size, sha, uploaded_at)
	  JOIN python_packages p ON p.name = t.name AND p.version = t.version`, files[0], files[1], files[2], sized(2), files[3], sized(3)))
	digest := func(table string) string {
		t.Helper()
		var s sql.NullString
		if err := pdb.QueryRow("SELECT md5(string_agg(x::text, '|' ORDER BY id)) FROM " + table + " x").Scan(&s); err != nil {
			t.Fatalf("读取 %s 的内容摘要失败：%v", table, err)
		}
		return s.String
	}
	state := func() [2]string { return [2]string{digest("python_packages"), digest("python_wheels")} }
	before := state()
	same := func(what string, want [2]string) {
		t.Helper()
		if got := state(); got != want {
			t.Fatalf("%s：两张表的内容与应当的样子不同", what)
		}
	}

	out := filepath.Join(t.TempDir(), "out")
	if _, err := RunPythonReload(context.Background(), f.paths, PythonLoadOptions{OutDir: out}, f.log); err != nil {
		t.Fatal(err)
	}
	loadScript, verifyScript, rollbackScript := filepath.Join(out, "load.sql"), filepath.Join(out, "verify.sql"), filepath.Join(out, "rollback.sql")
	newLedger := func(name string) string {
		t.Helper()
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	ledger := newLedger("ledger")
	// replace 换掉一个参数（按参数名），without 去掉一个参数。
	replace := func(args []string, kv string) []string {
		key := kv[:strings.Index(kv, "=")+1]
		var out []string
		for i := 0; i < len(args); i += 2 {
			if strings.HasPrefix(args[i+1], key) {
				out = append(out, "-v", kv)
			} else {
				out = append(out, args[i], args[i+1])
			}
		}
		return out
	}
	without := func(args []string, key string) []string {
		var out []string
		for i := 0; i < len(args); i += 2 {
			if !strings.HasPrefix(args[i+1], key) {
				out = append(out, args[i], args[i+1])
			}
		}
		return out
	}
	full := []string{"-v", "target=production", "-v", "ledger_dir=" + ledger, "-v", "expect_db=" + dbName, "-v", "expect_wheels=6"}
	// 装载以前的行数由运行的人数出来填进去；这里平台里有 6 行。
	if got := countSQL(t, pdb, `SELECT count(*) FROM python_wheels`); got != 6 {
		t.Fatalf("装载以前 python_wheels 应当有 6 行，实际 %d 行", got)
	}

	// 参数不对时不做任何事：两张表不变，台账目录里没有写文件。
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"不带参数", nil, "没有带 -v target"},
		{"不带台账目录", without(full, "ledger_dir="), "没有带 -v ledger_dir"},
		{"不带 expect_db", without(full, "expect_db="), "没有带 -v expect_db"},
		{"不带 expect_wheels", without(full, "expect_wheels="), "没有带 -v expect_wheels"},
		{"target 不是约定的值", replace(full, "target=bogus"), "只能是 production 或 rehearsal"},
		{"连到的库不是 expect_db 给的库", replace(full, "expect_db=other_db"), "实际连到的库不是 -v expect_db 给的库"},
		{"expect_wheels 不是整数", replace(full, "expect_wheels=six"), "要是非负整数"},
		{"expect_wheels 与表里的行数不相等", replace(full, "expect_wheels=7"), "与 -v expect_wheels 不相同"},
		{"台账目录不存在", replace(full, "ledger_dir="+filepath.Join(t.TempDir(), "missing")), ""},
	} {
		got, err := runPsql(t, t.TempDir(), loadScript, c.args...)
		if err == nil || (c.want != "" && !strings.Contains(got, c.want)) {
			t.Errorf("%s：装载应当被挡住（%q）；出错：%v；输出：\n%s", c.name, c.want, err, got)
		}
		same(c.name, before)
	}
	// 连到的库不对时报出给的两个库名。
	if got, err := runPsql(t, t.TempDir(), loadScript, replace(full, "expect_db=other_db")...); err == nil ||
		!strings.Contains(got, "-v expect_db 给的库名：\nother_db\n实际连到的库：\n"+dbName+"\n") {
		t.Errorf("连到的库不对时应当报出给的两个库名；出错：%v；输出：\n%s", err, got)
	}
	if entries, _ := os.ReadDir(ledger); len(entries) != 0 {
		t.Fatalf("被挡住时不该在台账目录里写文件：%v", entries)
	}

	// 装载（演练的做法：按生产的参数运行，连到的是演练库）。
	got, err := runPsql(t, ledger, loadScript, full...)
	if err != nil {
		t.Fatalf("装载失败：%v\n%s", err, got)
	}
	for _, want := range []string{
		"python_packages：装载以前的行|4", "python_packages：这次给的行|5", "python_packages：插入|3", "python_packages：平台里已经有、没有动|2",
		"python_wheels：装载以前的行|6", "python_wheels：这次给的行|7", "python_wheels：插入|2",
		"python_wheels：包版本不在 python_packages 里、没有写|0",
		"python_wheels：平台里已经有、文件名与包的版本都相同|4",
		"python_wheels：已有的行里更新了|4",
		"python_wheels：已有的行里 uploaded_at 与 size 都改了|1",
		"python_wheels：已有的行里只改了 uploaded_at|1",
		"python_wheels：已有的行里只改了 size|1",
		"python_wheels：已有的行里只改了 sha256|1",
		"python_wheels：已有的行里 sha256 改了|3",
		"python_wheels：已有的行里这次的数据没有 sha256、sha256 没有改|0",
		"python_wheels：已有的行里没有改（这次的数据里是未知的值，或者与平台里的相同）|0",
		"python_wheels：文件名相同、包的版本不同、没有改|1",
		"python_wheels：平台里的行里这次的数据没有给的（没有动）|1",
		"python_wheels：装载以后的行|8",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("装载的结果里应当有 %q；输出是：\n%s", want, got)
		}
	}
	if strings.Contains(got, "ERROR") {
		t.Errorf("装载的输出里不该有出错的信息：\n%s", got)
	}
	// 装载脚本自己不回显语句的执行回执（架构会话第 59 条）：输出里没有 CREATE TABLE、INSERT 0 …、COPY、BEGIN、COMMIT 这些回执，
	// 只有「这一次的结果」。
	for _, tag := range []string{"CREATE TABLE", "INSERT 0 ", "COPY ", "BEGIN", "COMMIT", "UPDATE "} {
		if strings.Contains(got, tag) {
			t.Errorf("装载的输出里不该有语句的执行回执 %q；输出是：\n%s", tag, got)
		}
	}
	loaded := state()
	one := func(q string) {
		t.Helper()
		if n := countSQL(t, pdb, q); n != 1 {
			t.Errorf("应当恰好有一行满足：%s\n实际 %d 行", q, n)
		}
	}
	// 更新的四行：值改成数据里的，包的归属不变；没有改的一行、包的版本不同的一行、数据里没有的一行都不动。
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE w.filename = '%s' AND p.name = 'numpy' AND p.version = '1.26.4' AND p.summary = '平台里的说明'
	      AND w.size = %s AND w.uploaded_at = '2026-06-02T00:00:00Z'::timestamptz AND w.sha256 = 'b1'`, files[0], sized(0)))
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz
	    AND sha256 = 'a1'`, files[1], sized(1)))
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz
	    AND sha256 = 'a2'`, files[2], sized(2)))
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz
	    AND sha256 = 'a3'`, files[3], sized(3)))
	one(`SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE w.filename = 'gsd-5.0.1-cp311-abi3-ohos_aarch64.whl' AND p.version = '0.0.1' AND w.size = 777 AND w.sha256 = '平台里的值'
	      AND w.uploaded_at = '2026-12-22T10:00:00Z'::timestamptz`)
	one(`SELECT count(*) FROM python_wheels WHERE filename = 'unrelated-1.0-cp312-cp312-ohos_aarch64.whl' AND size = 999
	      AND sha256 = '平台里的值' AND uploaded_at = '2026-01-01T00:00:00Z'::timestamptz`)
	// 插入的三行指向新插入的包版本（gsd 5.0.1 的文件因为文件名已经存在而不写）。
	one(`SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE w.filename = 'numpy-2.2.6-cp315-cp315-ohos_aarch64.whl' AND p.version = '2.2.6' AND w.uploaded_at = '2026-06-01T00:00:00Z'::timestamptz`)
	one(`SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id
	    WHERE w.filename = 'charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl' AND p.version = '3.4.9'`)
	if n := countSQL(t, pdb, `SELECT count(*) FROM python_packages WHERE name = 'gsd' AND version = '5.0.1'`); n != 1 {
		t.Errorf("gsd 5.0.1 应当插入 python_packages：%d", n)
	}
	if n := countSQL(t, pdb, `SELECT count(*) FROM python_wheels w JOIN python_packages p ON p.id = w.package_id WHERE p.name = 'gsd' AND p.version = '5.0.1'`); n != 0 {
		t.Errorf("文件名已经存在的 gsd 5.0.1 的文件不该再插入：%d", n)
	}
	ledgerLines := func(dir, name string) []string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	}
	if got := ledgerLines(ledger, "python_packages.inserted.csv"); len(got) != 4 || got[0] != "id,name,version" {
		t.Errorf("python_packages 的台账不对：%q", got)
	}
	if got := ledgerLines(ledger, "python_wheels.inserted.csv"); len(got) != 3 || got[0] != "id,filename" {
		t.Errorf("python_wheels 的台账不对：%q", got)
	}
	if got := ledgerLines(ledger, "python_wheels.updated.csv"); len(got) != 5 || got[0] != "id,filename,old_uploaded_at,old_size,new_uploaded_at,new_size,old_sha256,new_sha256" {
		t.Errorf("更新的台账不对：%q", got)
	} else {
		// 改以前的值记在台账里：numpy 1.26.4 的文件原来是 size 0、sha256 是「旧-b1」，改成的值是数据里的大小与 sha256；
		// numpy 2.2.6 的 cp314 只换了 sha256（时间的写法随会话的时区，不比）。
		for _, c := range []struct{ file, oldSize, newSize, oldSHA, newSHA string }{
			{files[0], "0", sized(0), "旧-b1", "b1"},
			{files[3], sized(3), sized(3), "旧-a3", "a3"},
		} {
			row := regexp.MustCompile(`^\d+,` + regexp.QuoteMeta(c.file) + `,[^,]*,` + c.oldSize + `,[^,]*,` + c.newSize + `,` + c.oldSHA + `,` + c.newSHA + `$`)
			n := 0
			for _, line := range got[1:] {
				if row.MatchString(line) {
					n++
				}
			}
			if n != 1 {
				t.Errorf("更新的台账里 %s 那一行不对：%q", c.file, got)
			}
		}
	}

	// 核对：通过。
	verifyArgs := []string{"-v", "expect_db=" + dbName, "-v", "expect_wheels=6", "-v", "ledger_dir=" + ledger, "-v", "data_dir=" + filepath.ToSlash(out)}
	got, err = runPsql(t, ledger, verifyScript, verifyArgs...)
	if err != nil {
		t.Fatalf("核对失败：%v\n%s", err, got)
	}
	for _, want := range []string{
		"python_wheels：装载以前的行数（-v expect_wheels）|6", "python_wheels：这次插入的行（台账）|2", "python_wheels：现在的行数|8",
		"python_wheels：这次更新的行（台账）|4", "python_packages：这次插入的行（台账）|3", "python_packages：现在的行数|7",
		// 每一节没有发现不对时打印一行「第 N 节：通过」，六节都有，最后一行是「核对完成」（架构会话第 59 条）。
		"第 1 节：通过", "第 2 节：通过", "第 3 节：通过", "第 4 节：通过", "第 5 节：通过", "第 6 节：通过",
		"3.12|5|4", "3.13|2|2", "3.14|2|2", "3.15|2|2", "11|10",
		"python_wheels：这次更新的行里 uploaded_at 与 size 都改了|1", "python_wheels：这次更新的行里只改了 uploaded_at|1",
		"python_wheels：这次更新的行里只改了 size|1", "python_wheels：这次更新的行里只改了 sha256|1",
		"python_wheels：这次更新的行里 sha256 改了|3", "python_wheels：全部行里大小未知的行数（size 是 0）|0",
		"数据里的文件数|7", "数据里有、表里没有的文件|0", "大小与表里不同的文件（数据里的大小是 0 的不比）|0",
		"sha256 与表里不同的文件（数据里没有 sha256 的不比）|0", "python_tag、abi_tag、platform_tag 或 arch 与表里不同的文件|0",
		"表里有、数据里没有的文件（这次的数据没有给的行，装载不改它们）|1",
		"核对完成",
		"包的版本与表里不同的文件（装载不改它们，单列出来）|1",
		// 包的版本不同的那一行按类别列出文件名。
		"包的版本与表里不同的文件（装载不改它们，单列出来）|gsd-5.0.1-cp311-abi3-ohos_aarch64.whl",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("核对脚本的结果里应当有 %q；输出是：\n%s", want, got)
		}
	}
	same("核对", loaded)
	// 核对脚本参数不对时不做任何事。
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"不带 expect_db", without(verifyArgs, "expect_db="), "没有带 -v expect_db"},
		{"不带 expect_wheels", without(verifyArgs, "expect_wheels="), "没有带 -v expect_wheels"},
		{"不带 ledger_dir", without(verifyArgs, "ledger_dir="), "没有带 -v ledger_dir"},
		{"不带 data_dir", without(verifyArgs, "data_dir="), "没有带 -v data_dir"},
		{"连到的库不是 expect_db 给的库", replace(verifyArgs, "expect_db=other_db"), "实际连到的库不是"},
		{"装载以前的行数与台账对不上", replace(verifyArgs, "expect_wheels=7"), "第 1 节"},
	} {
		if got, err := runPsql(t, ledger, verifyScript, c.args...); err == nil || !strings.Contains(got, c.want) {
			t.Errorf("%s：核对应当报错（%q）；出错：%v；输出：\n%s", c.name, c.want, err, got)
		}
	}
	// 有一处不相同时报错：更新过的行在装载以后变了（第 2 节，改大小、改 sha256 各试一次）；不在更新的台账里的行与数据
	// 不相同（第 6 节）：一个文件的 sha256、另一个文件的 python_tag，按类别列出文件名。
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET size = size + 1 WHERE filename = '%s'`, files[1]))
	if got, err := runPsql(t, ledger, verifyScript, verifyArgs...); err == nil || !strings.Contains(got, "第 2 节：这次更新的 python_wheels 的行里有 1 行") {
		t.Errorf("更新过的行变了时核对应当报错（第 2 节）；出错：%v；输出：\n%s", err, got)
	}
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET size = size - 1 WHERE filename = '%s'`, files[1]))
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = '改过了' WHERE filename = '%s'`, files[3]))
	if got, err := runPsql(t, ledger, verifyScript, verifyArgs...); err == nil || !strings.Contains(got, "第 2 节：这次更新的 python_wheels 的行里有 1 行") {
		t.Errorf("更新过的行的 sha256 变了时核对应当报错（第 2 节）；出错：%v；输出：\n%s", err, got)
	}
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = 'a3' WHERE filename = '%s'`, files[3]))
	// 这次插入的 numpy 2.2.6 cp315 的文件不在更新的台账里：改它的 sha256 要由第 6 节报出来。
	cp315 := "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl"
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = '改过了' WHERE filename = '%s'`, cp315))
	execSQL(t, pdb, `UPDATE python_wheels SET python_tag = 'cp399' WHERE filename = 'charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl'`)
	if got, err := runPsql(t, ledger, verifyScript, verifyArgs...); err == nil ||
		!strings.Contains(got, "第 6 节：表里的行与这次的数据有不相同的（数据里有而表里没有 0，大小不同 0，uploaded_at 不同 0，sha256 不同 1，标记不同 1）") ||
		!strings.Contains(got, "sha256 与表里不同的文件（数据里没有 sha256 的不比）|"+cp315) ||
		!strings.Contains(got, "python_tag、abi_tag、platform_tag 或 arch 与表里不同的文件|charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl") ||
		strings.Contains(got, "核对完成") {
		t.Errorf("有行与数据不相同时核对应当报错（第 6 节）并按类别列出文件名；出错：%v；输出：\n%s", err, got)
	}
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = 'a4' WHERE filename = '%s'`, cp315))
	execSQL(t, pdb, `UPDATE python_wheels SET python_tag = 'cp312' WHERE filename = 'charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl'`)
	same("核对以后", loaded)
	// 没有 gzip 的机器上：前 5 节照常，第 6 节明确报出「第 6 节没有运行」，脚本以出错结束，没有「核对完成」。
	got, err = runPsqlNoGzip(t, ledger, verifyScript, verifyArgs...)
	if err == nil || !strings.Contains(got, "第 6 节没有运行：这台机器上没有 gzip，解不开 python-wheels.tsv.gz。核对没有完成。") ||
		!strings.Contains(got, "第 5 节：通过") || strings.Contains(got, "第 6 节：通过") || strings.Contains(got, "核对完成") {
		t.Errorf("没有 gzip 时核对应当报出「第 6 节没有运行」并以出错结束（前 5 节有「通过」，第 6 节没有）；出错：%v；输出：\n%s", err, got)
	}

	// 撤回脚本参数不对时不做任何事。
	rbFull := []string{"-v", "target=production", "-v", "ledger_dir=" + ledger, "-v", "expect_db=" + dbName}
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"不带参数", nil, "没有带 -v target"},
		{"不带 expect_db", without(rbFull, "expect_db="), "没有带 -v expect_db"},
		{"连到的库不是 expect_db 给的库", replace(rbFull, "expect_db=other_db"), "实际连到的库不是"},
	} {
		if got, err := runPsql(t, ledger, rollbackScript, c.args...); err == nil || !strings.Contains(got, c.want) {
			t.Errorf("%s：撤回应当被挡住（%q）；出错：%v；输出：\n%s", c.name, c.want, err, got)
		}
		same(c.name+"（撤回）", loaded)
	}
	// 更新过的行在装载以后又变了：不撤回（改大小、改 sha256 各试一次）；改回去以后可以撤回。
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET size = size + 1 WHERE filename = '%s'`, files[1]))
	if got, err := runPsql(t, ledger, rollbackScript, rbFull...); err == nil ||
		!strings.Contains(got, "在装载以后又变了（别的程序写入的），不撤回") {
		t.Errorf("更新过的行变了时撤回应当拒绝；出错：%v；输出：\n%s", err, got)
	}
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET size = size - 1 WHERE filename = '%s'`, files[1]))
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = '改过了' WHERE filename = '%s'`, files[3]))
	if got, err := runPsql(t, ledger, rollbackScript, rbFull...); err == nil ||
		!strings.Contains(got, "uploaded_at、size 或 sha256 在装载以后又变了（别的程序写入的），不撤回") {
		t.Errorf("更新过的行的 sha256 变了时撤回应当拒绝；出错：%v；输出：\n%s", err, got)
	}
	execSQL(t, pdb, fmt.Sprintf(`UPDATE python_wheels SET sha256 = 'a3' WHERE filename = '%s'`, files[3]))
	same("撤回被拒绝以后", loaded)
	// 同一个台账目录里再装载一次被挡住。装载以后表里有 8 行，运行的人重新数出来填 expect_wheels=8：
	// 这时挡住它的是台账目录里已经有这一次装载记下的行。
	if got, err := runPsql(t, ledger, loadScript, replace(full, "expect_wheels=8")...); err == nil ||
		!strings.Contains(got, "台账目录里已经有一次装载记下的行") {
		t.Errorf("同一个台账目录里再装载应当被挡住：%v\n%s", err, got)
	}
	// 加 -q 运行装载脚本时输出不变（脚本自己已经不回显执行回执；架构会话第 59 条）。同一个被挡住的装载运行两次来比。
	args8 := replace(full, "expect_wheels=8")
	plain, errPlain := runPsql(t, ledger, loadScript, args8...)
	withQ, errQ := runPsql(t, ledger, loadScript, append([]string{"-q"}, args8...)...)
	if errPlain == nil || errQ == nil || plain != withQ {
		t.Errorf("装载脚本加 -q 运行时输出应当与不加相同：\n不加：\n%s\n加 -q：\n%s", plain, withQ)
	}
	same("第二次装载被挡住以后", loaded)
	// 撤回：两张表回到装载以前的样子（按内容比较）。
	got, err = runPsql(t, ledger, rollbackScript, rbFull...)
	if err != nil {
		t.Fatalf("撤回失败：%v\n%s", err, got)
	}
	for _, want := range []string{"python_wheels：删除|2", "python_packages：删除|3", "python_wheels：改回台账里记的值|4"} {
		if !strings.Contains(got, want) {
			t.Errorf("撤回的结果里应当有 %q；输出是：\n%s", want, got)
		}
	}
	same("撤回以后", before)
	if got, err := runPsql(t, ledger, rollbackScript, rbFull...); err == nil || !strings.Contains(got, "已经不在了") {
		t.Errorf("第二次撤回应当拒绝：%v\n%s", err, got)
	}
	same("第二次撤回被拒绝以后", before)

	// 换一份数据：numpy 2.2.6 的版本标签没有推送时间，cp314 的文件没有取到大小、也没有 sha256。是未知值的那一项不改。
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	execSQL(t, st.DB(), `UPDATE registry_versions SET push_at = '' WHERE name = '2.2.6'`)
	execSQL(t, st.DB(), fmt.Sprintf(`UPDATE registry_files SET size = NULL WHERE filename = '%s'`, files[3]))
	execSQL(t, st.DB(), fmt.Sprintf(`UPDATE registry_files SET sha256 = '' WHERE filename = '%s'`, files[3]))
	out2 := filepath.Join(t.TempDir(), "out2")
	if _, err := RunPythonReload(context.Background(), f.paths, PythonLoadOptions{OutDir: out2}, f.log); err != nil {
		t.Fatal(err)
	}
	ledger2 := newLedger("ledger2")
	full2 := replace(full, "ledger_dir="+ledger2)
	got, err = runPsql(t, ledger2, filepath.Join(out2, "load.sql"), full2...)
	if err != nil {
		t.Fatalf("第二次装载失败：%v\n%s", err, got)
	}
	for _, want := range []string{
		"python_wheels：插入|2",
		"python_wheels：插入的行里没有版本标签的推送时间、uploaded_at 是装载的时刻|1",
		"python_wheels：插入的行里大小没有取到、size 是 0（表示未知）|0",
		"python_wheels：平台里已经有、文件名与包的版本都相同|4",
		"python_wheels：已有的行里更新了|3",
		"python_wheels：已有的行里 uploaded_at 与 size 都改了|1",
		"python_wheels：已有的行里只改了 uploaded_at|0",
		"python_wheels：已有的行里只改了 size|1",
		"python_wheels：已有的行里只改了 sha256|1",
		"python_wheels：已有的行里 sha256 改了|2",
		"python_wheels：已有的行里这次的数据没有 sha256、sha256 没有改|1",
		"python_wheels：已有的行里没有改（这次的数据里是未知的值，或者与平台里的相同）|1",
		"python_wheels：已有的行里这次的数据没有版本标签的推送时间、uploaded_at 没有改|3",
		"python_wheels：已有的行里这次的数据没有取到大小、size 没有改|1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("第二次装载的结果里应当有 %q；输出是：\n%s", want, got)
		}
	}
	// cp312：大小改成数据里的，uploaded_at 与 sha256 保持原值；cp313：uploaded_at 保持装载的时刻，sha256 改成数据里的；
	// cp314：size 与 sha256 保持原来的值（这次的数据里没有）。
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz
	    AND sha256 = 'a1'`, files[1], sized(1)))
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-12-22T10:00:00Z'::timestamptz
	    AND sha256 = 'a2'`, files[2], sized(2)))
	one(fmt.Sprintf(`SELECT count(*) FROM python_wheels WHERE filename = '%s' AND size = %s AND uploaded_at = '2026-06-01T00:00:00Z'::timestamptz
	    AND sha256 = '旧-a3'`, files[3], sized(3)))
	loaded2 := state()
	verifyArgs2 := []string{"-v", "expect_db=" + dbName, "-v", "expect_wheels=6", "-v", "ledger_dir=" + ledger2, "-v", "data_dir=" + filepath.ToSlash(out2)}
	if got, err := runPsql(t, ledger2, filepath.Join(out2, "verify.sql"), verifyArgs2...); err != nil || !strings.Contains(got, "核对完成") {
		t.Errorf("第二次装载以后的核对应当通过；出错：%v；输出：\n%s", err, got)
	}
	same("第二次核对", loaded2)
	rb2 := replace(rbFull, "ledger_dir="+ledger2)
	if got, err := runPsql(t, ledger2, filepath.Join(out2, "rollback.sql"), rb2...); err != nil || !strings.Contains(got, "python_wheels：改回台账里记的值|3") {
		t.Fatalf("第二次装载的撤回失败：%v\n%s", err, got)
	}
	same("第二次撤回以后", before)
}

// runPsqlNoGzip 与 runPsql 相同，但 PATH 里没有 gzip（只有 psql 所在的目录和一个空目录）：试核对脚本在没有 gzip 的机器上的表现。
func runPsqlNoGzip(t *testing.T, dir, script string, args ...string) (string, error) {
	t.Helper()
	return runPsqlWith(t, dir, t.TempDir(), script, args...)
}
