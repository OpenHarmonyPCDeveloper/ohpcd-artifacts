package release

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 测试里用的固定的一批数据：每张映像表都有几行，值里有空值、不同的时间写法、中文、JSON 文本；
// python_wheels 的三个文件里一个没有版本标签的推送时间、一个没有大小。
const (
	shaA = "0000000000000000000000000000000000000000000000000000000000000001"
	shaB = "0000000000000000000000000000000000000000000000000000000000000002"
	shaC = "0000000000000000000000000000000000000000000000000000000000000003"
)

var generatedAt = time.Date(2026, 12, 23, 9, 30, 0, 0, time.UTC)

func testOptions() Options {
	return Options{Tag: "catalog-20261223-0930", Repository: "example-org/example-repo", GeneratedAt: generatedAt,
		Component:  Component{Version: "v1.0.0", Commit: "0123456789abcdef0123456789abcdef01234567", ProgramSHA256: shaA},
		Registries: []string{"conan", "pypi"}, Purge: []string{"pypi"}}
}

// newDB 建一个组件自己的库（空的）。
func newDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st.DB(), dir
}

// seed 往库里的映像表、文件记录与运行记录里写固定的一批数据。
func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		// 映像里的时间是世界时的写法；带时区的写法与只写年月日的写法也要能认。
		`INSERT INTO py_support(name, version, flag, success_date, category, source, first_seen, last_seen) VALUES
			('zlib', '1.3.1', '是', '2026-12-20', 'compression', 'support_list', '2026-12-22T01:00:00Z', '2026-12-23T01:00:00Z'),
			('中文包', NULL, '否', NULL, 'other', 'support_list', '2026-12-17T06:15:17.000+08:00', '2026-12-23 01:00:00'),
			('aiohttp', '3.9.5', '否', '2026-12-19', 'network', 'api_report', '2026-12-22', '2026-12-23T01:00:00Z')`,
		`INSERT INTO py_support_daily(date, total, native, pure, in_progress, new_rows, newly_succeeded) VALUES
			('2026-12-22', 56110, 7343, 90074, 11284, 12, 3)`,
		`INSERT INTO npm_packages(name, version, type, is_platform_binary, published_at, first_seen, last_seen) VALUES
			('@ohos-ports/lodash', '4.17.21', 'adapted', 1, '2026-12-20T02:00:00Z', '2026-12-21T02:00:00Z', '2026-12-23T01:00:00Z'),
			('@ohos-ports/no-version', NULL, 'compatible', 0, NULL, '2026-12-21T02:00:00Z', '2026-12-23T01:00:00Z')`,
		`INSERT INTO npm_daily(date, adapted_total, adapted_main, adapted_platform, compatible, new_adapted) VALUES
			('2026-12-22', 7346, 7100, 246, 56364, 2)`,
		`INSERT INTO support_sync_state(key, value) VALUES ('python_last_sync', '2026-12-23 01:00:00'), ('npm_last_sync', NULL)`,
		`INSERT INTO hot_packages_stats(repo, stats_date, payload, generated_at) VALUES
			('pypi', '2026-12-22', '{"top": [{"name": "numpy", "downloads": 12345}, {"name": "中文", "downloads": 1}]}', '2026-12-23T01:00:00Z')`,
		`INSERT INTO py_packages(name, version, summary, author, license, home_page, project_url, category, status, requires_python,
			requires_dist, tested, ci_status, uploaded_at, blockers, created_at, updated_at, registry_address, pull_count, web_url, pusher, synced_at) VALUES
			('numpy', '2.1.0', '数组计算', '作者', 'BSD-3-Clause', NULL, 'https://example.invalid/numpy', 'science', 'adapted', '>=3.9',
			'[]', 1, 'passed', '2026-12-20T02:00:00Z', '[]', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z', 'https://example.invalid/r/pypi',
			12345, 'https://example.invalid/pypi/numpy', 'someone', '2026-12-23T01:00:00Z'),
			('mitmproxy', '10.2.4', 'proxy', NULL, NULL, NULL, NULL, 'network', 'in_progress', NULL,
			'["flask>=2.0", "中文依赖"]', 0, 'none', NULL, '["需要补丁"]', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z', NULL,
			0, NULL, NULL, NULL),
			('aiohttp', '3.9.5', 'http client', 'a', 'Apache-2.0', 'https://example.invalid/a', NULL, 'network', 'pure_python', NULL,
			'[]', 1, 'failed', '2026-12-20T02:00:00+00:00', '[]', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z', 'https://example.invalid/r/pypi',
			7, 'https://example.invalid/pypi/aiohttp', 'b', '2026-12-23T01:00:00Z')`,
		`INSERT INTO reg_packages(name, version, category, license, homepage, description, deps, created_at, updated_at, registry_address,
			pull_count, web_url, pusher, synced_at) VALUES
			('zlib', '1.3.1', 'compression', 'Zlib', 'https://example.invalid/zlib', '压缩库', '[]', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z',
			'https://example.invalid/r/conan', 88, 'https://example.invalid/c/zlib', 'someone', '2026-12-23T01:00:00Z'),
			('openssl', '3.2.0', NULL, NULL, NULL, NULL, '["zlib/1.3.1"]', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z', NULL,
			0, NULL, NULL, NULL)`,
		`INSERT INTO registry_packages(id, registry, name, listed, first_seen, last_seen) VALUES
			(1, 'pypi', 'numpy', 1, '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(2, 'pypi', 'not-listed', 0, '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(3, 'pypi', 'aiohttp', 1, '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z')`,
		`INSERT INTO registry_versions(id, package_id, name, push_at, first_seen, last_seen) VALUES
			(1, 1, '2.1.0', '2026-12-17T06:15:17.000+08:00', '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(2, 1, '', NULL, '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(3, 3, '3.9.5', NULL, '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(4, 2, '9.9.9', '2026-12-17T06:15:17.000+08:00', '2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z')`,
		`INSERT INTO registry_files(package_id, version, filename, kind, python_tag, abi_tag, platform_tag, sha256, size, is_ohos_wheel,
			first_seen, last_seen) VALUES
			(1, '2.1.0', 'numpy-2.1.0-cp39-cp39-linux_aarch64.whl', 'wheel', 'cp39', 'cp39', 'linux_aarch64', '` + shaA + `', 15823456, 1,
			'2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(1, '2.1.0', 'numpy-2.1.0-cp39-cp39-manylinux.whl', 'wheel', 'cp39', 'cp39', 'manylinux2014_aarch64', '` + shaB + `', NULL, 1,
			'2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(3, '3.9.5', 'aiohttp-3.9.5-cp310-cp310-linux_aarch64.whl', 'wheel', 'cp310', 'cp310', 'linux_aarch64', '` + shaC + `', 1024, 1,
			'2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(1, '', 'numpy-2.1.0-cp39-cp39-unnamed.whl', 'wheel', 'cp39', 'cp39', 'linux_aarch64', '` + shaC + `', 10, 1,
			'2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z'),
			(1, '2.1.0', 'numpy-2.1.0.tar.gz', 'sdist', NULL, NULL, NULL, NULL, NULL, 0,
			'2026-12-21T00:00:00Z', '2026-12-23T00:00:00Z')`,
		`INSERT INTO runs(run_id, job, started_at, ended_at, status) VALUES
			('r1', 'registry', '2026-12-23T00:00:00Z', '2026-12-23T00:10:00Z', 'ok'),
			('r2', 'conan', '2026-12-23T00:20:00Z', '2026-12-23T00:21:00Z', 'ok'),
			('r3', 'support', '2026-12-23T00:30:00Z', '2026-12-23T00:31:00Z', 'failed'),
			('r4', 'brew', '2026-12-23T00:40:00Z', NULL, 'running')`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("写测试数据出错: %v\n%s", err, s)
		}
	}
}

// rowsOf 解开一个附件，返回每一行读出的对象。
func rowsOf(t *testing.T, f File) []*jsonorder.Object {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(f.Data))
	if err != nil {
		t.Fatal(err)
	}
	raw := readAll(t, zr)
	var out []*jsonorder.Object
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		if line == "" {
			continue
		}
		o, err := jsonorder.Parse([]byte(line))
		if err != nil {
			t.Fatalf("%s 里有读不懂的一行: %v", f.Name, err)
		}
		out = append(out, o)
	}
	return out
}

func attachment(pk *Package, name string) File {
	for _, f := range pk.Attachments {
		if f.Name == PlatformDir+name {
			return f
		}
	}
	return File{}
}

func readAll(t *testing.T, r interface{ Read([]byte) (int, error) }) []byte {
	t.Helper()
	var b bytes.Buffer
	if _, err := b.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// 用例 9、10、11：每一行的键与约定的表完全相同、顺序相同；行按唯一键排序；值的类型合乎列的类型与规定。
func TestAttachmentsMatchAgreedFormat(t *testing.T) {
	db, _ := newDB(t)
	seed(t, db)
	pk, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	wantRows := map[string]int{
		"python_support.jsonl.gz": 3, "python_support.volatile.jsonl.gz": 3, "python_support_daily.jsonl.gz": 1,
		"npm_packages.jsonl.gz": 2, "npm_packages.volatile.jsonl.gz": 2, "npm_daily.jsonl.gz": 1,
		"support_sync_state.volatile.jsonl.gz": 2, "hot_packages_stats.volatile.jsonl.gz": 1,
		"python_packages.jsonl.gz": 3, "python_packages.volatile.jsonl.gz": 3, "reg_packages.jsonl.gz": 2,
		"reg_packages.volatile.jsonl.gz": 2, "python_wheels.jsonl.gz": 3,
	}
	if len(pk.Attachments) != len(Attachments) || len(pk.Attachments) != 13 {
		t.Fatalf("应当有 13 个附件，得到 %d 个", len(pk.Attachments))
	}
	for _, f := range pk.Attachments {
		a, ok := AttachmentByName(f.Name)
		if !ok {
			t.Errorf("多出约定里没有的附件 %s", f.Name)
			continue
		}
		if f.Rows != wantRows[strings.TrimPrefix(f.Name, PlatformDir)] {
			t.Errorf("%s 有 %d 行，应当是 %d 行", f.Name, f.Rows, wantRows[strings.TrimPrefix(f.Name, PlatformDir)])
		}
		if n, problems := ValidateAttachment(a, f.Data); len(problems) > 0 || n != f.Rows {
			t.Errorf("%s 核对不通过（%d 行）：%s", f.Name, n, strings.Join(problems, "；"))
		}
		rows := rowsOf(t, f)
		for i, r := range rows {
			if strings.Join(r.Keys, ",") != strings.Join(a.Columns, ",") {
				t.Errorf("%s 第 %d 行的键是 [%s]，应当是 [%s]", f.Name, i+1, strings.Join(r.Keys, ","), strings.Join(a.Columns, ","))
			}
		}
	}

	support := rowsOf(t, attachment(pk, "python_support.jsonl.gz"))
	wantKeys := []string{"aiohttp", "zlib", "中文包"} // 按 UTF-8 字节的顺序：ASCII 在中文之前
	var names []string
	for _, r := range support {
		names = append(names, r.Values["name"].(string))
	}
	if !reflect.DeepEqual(names, wantKeys) {
		t.Errorf("python_support 的行序是 %v，应当是 %v", names, wantKeys)
	}
	// 时间写成世界时：带时区的写法换成世界时；只写了年月日的写成当天的零点。
	if got := support[1].Values["first_seen"]; got != "2026-12-22T01:00:00Z" {
		t.Errorf("first_seen 写成了 %v", got)
	}
	if got := support[2].Values["first_seen"]; got != "2026-12-16T22:15:17Z" {
		t.Errorf("带时区的时间没有换成世界时：%v", got)
	}
	if got := support[0].Values["success_date"]; got != "2026-12-19" {
		t.Errorf("success_date 写成了 %v", got)
	}
	if got := support[2].Values["success_date"]; got != nil {
		t.Errorf("空值应当写 null，得到 %v", got)
	}
	if got := support[2].Values["version"]; got != nil {
		t.Errorf("空值应当写 null，得到 %v", got)
	}
	if got := support[0].Values["first_seen"]; got != "2026-12-22T00:00:00Z" {
		t.Errorf("只写了年月日的时间写成了 %v", got)
	}
	// 中文原样写出，不写成 \uXXXX。
	if !bytes.Contains(attachment(pk, "python_support.jsonl.gz").Data, []byte{}) {
		t.Fatal("附件是空的")
	}
	raw := readAll(t, mustGzip(t, attachment(pk, "python_support.jsonl.gz").Data))
	if !bytes.Contains(raw, []byte("中文包")) || bytes.Contains(raw, []byte(`\u`)) {
		t.Errorf("中文应当原样写出：%s", raw)
	}

	daily := rowsOf(t, attachment(pk, "python_support_daily.jsonl.gz"))[0]
	if got := daily.Values["total"]; got != json.Number("56110") {
		t.Errorf("total 写成了 %v", got)
	}

	npm := rowsOf(t, attachment(pk, "npm_packages.jsonl.gz"))
	if got := npm[0].Values["is_platform_binary"]; got != json.Number("1") {
		t.Errorf("is_platform_binary 写成了 %v", got)
	}
	if got := npm[1].Values["version"]; got != nil {
		t.Errorf("空版本应当写 null，得到 %v", got)
	}
	hot := rowsOf(t, attachment(pk, "hot_packages_stats.volatile.jsonl.gz"))[0]
	if got := hot.Values["payload"]; got != `{"top": [{"name": "numpy", "downloads": 12345}, {"name": "中文", "downloads": 1}]}` {
		t.Errorf("payload 应当原样写出 JSON 文本，得到 %v", got)
	}

	pkgs := rowsOf(t, attachment(pk, "python_packages.jsonl.gz"))
	var pkgNames []string
	for _, r := range pkgs {
		pkgNames = append(pkgNames, r.Values["name"].(string))
	}
	if !reflect.DeepEqual(pkgNames, []string{"aiohttp", "mitmproxy", "numpy"}) {
		t.Errorf("python_packages 的行序是 %v", pkgNames)
	}
	if got := pkgs[1].Values["license"]; got != nil {
		t.Errorf("空的 license 应当写 null，得到 %v", got)
	}
	if got := pkgs[1].Values["blockers"]; got != `["需要补丁"]` {
		t.Errorf("blockers 写成了 %v", got)
	}
	vol := rowsOf(t, attachment(pk, "python_packages.volatile.jsonl.gz"))
	if got := vol[2].Values["pull_count"]; got != json.Number("12345") {
		t.Errorf("pull_count 写成了 %v", got)
	}
	if got := vol[1].Values["synced_at"]; got != nil {
		t.Errorf("空的 synced_at 应当写 null，得到 %v", got)
	}
	if got := vol[0].Values["uploaded_at"]; got != "2026-12-20T02:00:00Z" {
		t.Errorf("uploaded_at 写成了 %v", got)
	}
	if got := vol[1].Values["uploaded_at"]; got != nil {
		t.Errorf("空的 uploaded_at 应当写 null，得到 %v", got)
	}
	if strings.Join(vol[0].Keys, ",") != "name,version,pull_count,synced_at,uploaded_at" {
		t.Errorf("python_packages.volatile 的键是 [%s]", strings.Join(vol[0].Keys, ","))
	}
	reg := rowsOf(t, attachment(pk, "reg_packages.jsonl.gz"))
	if got := reg[1].Values["deps"]; got != "[]" {
		t.Errorf("deps 写成了 %v", got)
	}
	if got := reg[0].Values["description"]; got != nil {
		t.Errorf("空的 description 应当写 null，得到 %v", got)
	}

	// python_wheels：只列 pypi 仓里列出来的包的 ohos wheel 文件，版本标签没有名字的文件不列；版本是版本标签；
	// 没有推送时间的写 null；没有大小的写 0；行按文件名排序。
	wheels := rowsOf(t, attachment(pk, "python_wheels.jsonl.gz"))
	var files []string
	for _, w := range wheels {
		files = append(files, w.Values["filename"].(string))
	}
	wantFiles := []string{"aiohttp-3.9.5-cp310-cp310-linux_aarch64.whl", "numpy-2.1.0-cp39-cp39-linux_aarch64.whl",
		"numpy-2.1.0-cp39-cp39-manylinux.whl"}
	if !reflect.DeepEqual(files, wantFiles) {
		t.Fatalf("python_wheels 的行是 %v", files)
	}
	if got := wheels[0].Values["uploaded_at"]; got != nil {
		t.Errorf("没有版本标签的推送时间时 uploaded_at 应当写 null，得到 %v", got)
	}
	if got := wheels[0].Values["size"]; got != json.Number("1024") {
		t.Errorf("size 写成了 %v", got)
	}
	if got := wheels[1].Values["uploaded_at"]; got != "2026-12-16T22:15:17Z" {
		t.Errorf("uploaded_at 写成了 %v", got)
	}
	if got := wheels[1].Values["size"]; got != json.Number("15823456") {
		t.Errorf("size 写成了 %v", got)
	}
	if got := wheels[2].Values["size"]; got != json.Number("0") {
		t.Errorf("没有大小的文件 size 应当写 0，得到 %v", got)
	}
	if got := wheels[1].Values["arch"]; got != "aarch64" {
		t.Errorf("arch 写成了 %v", got)
	}
	if got := wheels[1].Values["package_version"]; got != "2.1.0" {
		t.Errorf("package_version 写成了 %v", got)
	}
	if got := wheels[1].Values["package_name"]; got != "numpy" {
		t.Errorf("package_name 写成了 %v", got)
	}

	// 易变数据的附件：python_support 的只有 name 与 last_seen。
	vs := rowsOf(t, attachment(pk, "python_support.volatile.jsonl.gz"))
	if len(vs) != 3 || strings.Join(vs[0].Keys, ",") != "name,last_seen" {
		t.Errorf("python_support.volatile 的行不对：%v", vs[0].Keys)
	}
	// 只写了世界时的年月日与时分秒的时间也写成规定的写法。
	if got := vs[2].Values["last_seen"]; got != "2026-12-23T01:00:00Z" {
		t.Errorf("last_seen 写成了 %v", got)
	}
}

func mustGzip(t *testing.T, data []byte) *gzip.Reader {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return zr
}

// 用例 12：同样的一批行两次写出的附件字节相同；说明文件与校验文件在生成的时间相同时也相同。
func TestAttachmentsAreByteIdentical(t *testing.T) {
	db, dir := newDB(t)
	seed(t, db)
	first, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	// 换一个连接重新读一遍（另一个时刻、另一个进程）：写出的附件相同。
	st2, err := store.Open(filepath.Join(dir, "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	second, err := Build(context.Background(), st2.DB(), testOptions())
	if err != nil {
		t.Fatal(err)
	}
	for i := range first.Attachments {
		if !bytes.Equal(first.Attachments[i].Data, second.Attachments[i].Data) {
			t.Errorf("%s 两次写出的字节不同", first.Attachments[i].Name)
		}
	}
	if !bytes.Equal(first.Manifest, second.Manifest) || !bytes.Equal(first.Sums, second.Sums) {
		t.Error("生成的时间相同时，说明文件与校验文件应当相同")
	}
	// 生成的时间不同：说明文件里只有 generated_at 不同，校验文件随说明文件变，附件不变。
	o := testOptions()
	o.GeneratedAt = generatedAt.Add(time.Hour)
	third, err := Build(context.Background(), db, o)
	if err != nil {
		t.Fatal(err)
	}
	for i := range first.Attachments {
		if !bytes.Equal(first.Attachments[i].Data, third.Attachments[i].Data) {
			t.Errorf("%s 在生成的时间不同时也应当相同", first.Attachments[i].Name)
		}
	}
	if bytes.Equal(first.Manifest, third.Manifest) || bytes.Equal(first.Sums, third.Sums) {
		t.Error("生成的时间不同时，说明文件与校验文件应当不同")
	}
	if got := strings.Count(string(first.Manifest), generatedAt.UTC().Format(timeFormat)); got != 1 {
		t.Errorf("说明文件里生成的时间出现 %d 次，应当是 1 次", got)
	}
}

// 说明文件与校验文件的写法（约定第 3.7 节）。
func TestManifestAndSumsShape(t *testing.T) {
	db, _ := newDB(t)
	seed(t, db)
	pk, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(pk.Manifest, []byte("}\n")) || bytes.Contains(pk.Manifest, []byte("\r")) {
		t.Errorf("说明文件要以换行结束、不能有回车符")
	}
	lines := strings.Split(string(pk.Manifest), "\n")
	// 缩进 2 格：第二层是两个空格，第三层是四个空格；数组里的对象与 Python 的 json.dumps(indent=2) 相同。
	if !strings.HasPrefix(lines[1], "  \"schema_version\": 1,") {
		t.Errorf("说明文件的第一项不对：%q", lines[1])
	}
	if i := slices.Index(lines, "  \"files\": ["); i < 0 || !strings.HasPrefix(lines[i+1], "    {") || !strings.HasPrefix(lines[i+2], "      \"name\": ") {
		t.Errorf("files 的写法与 Python 的 json.dumps(indent=2) 不同：%q", lines[i+1:i+3])
	}
	doc, err := jsonorder.Parse(pk.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if want := "schema_version,tag,repository,generated_at,cold_start,component,sources,files"; strings.Join(doc.Keys, ",") != want {
		t.Errorf("说明文件各键的顺序是 [%s]，应当是 [%s]", strings.Join(doc.Keys, ","), want)
	}
	if got := doc.Values["repository"]; got != "example-org/example-repo" {
		t.Errorf("repository 写成了 %v", got)
	}
	if got := doc.Values["cold_start"]; got != false {
		t.Errorf("cold_start 写成了 %v", got)
	}
	// sources 只记成功运行过的来源；时刻是最近一次成功运行的结束时刻。
	if got := doc.Values["sources"].(*jsonorder.Object).Values["conan"]; got != "2026-12-23T00:21:00Z" {
		t.Errorf("conan 的同步时刻写成了 %v", got)
	}
	src := doc.Values["sources"].(*jsonorder.Object)
	if _, ok := src.Get("support"); ok {
		t.Error("失败的运行不应当记成同步的时刻")
	}
	if _, ok := src.Get("brew"); ok {
		t.Error("没有结束的运行不应当记成同步的时刻")
	}
	files := doc.Values["files"].([]any)
	if len(files) != 13 {
		t.Fatalf("files 有 %d 项", len(files))
	}
	for i, it := range files {
		fo := it.(*jsonorder.Object)
		if i > 0 && files[i-1].(*jsonorder.Object).Values["name"].(string) >= fo.Values["name"].(string) {
			t.Errorf("files 没有按 name 排序：%v", fo.Values["name"])
		}
		want := "name,bytes,sha256,rows"
		name := fo.Values["name"].(string)
		switch name {
		case PlatformDir + "python_packages.jsonl.gz":
			want = "name,bytes,sha256,rows,delete_allowed"
		case PlatformDir + "reg_packages.jsonl.gz":
			want = "name,bytes,sha256,rows,delete_allowed" // 删除名单里没有类型不是 pypi 的仓，所以没有 url_pattern
		}
		if strings.Join(fo.Keys, ",") != want {
			t.Errorf("%s 一项的键是 [%s]，应当是 [%s]", name, strings.Join(fo.Keys, ","), want)
		}
	}
	// 校验文件：每行是「摘要、两个空格、名字」，按名字排序，有 release.json 的一行，没有它自己的一行。
	sums := string(pk.Sums)
	for _, b := range []byte(sums) {
		if b > 0x7e {
			t.Fatal("校验文件里有不是 ASCII 的字符")
		}
	}
	sumLines := strings.Split(strings.TrimSuffix(sums, "\n"), "\n")
	if len(sumLines) != 14 {
		t.Fatalf("校验文件有 %d 行，应当是 14 行（13 个附件加 release.json）", len(sumLines))
	}
	if !strings.HasPrefix(sumLines[0], sha256Hex(pk.Manifest)+"  release.json\n") && !strings.Contains(sums, sha256Hex(pk.Manifest)+"  release.json\n") {
		t.Error("校验文件里没有 release.json 的一行")
	}
	if strings.Contains(sums, "SHA256SUMS") {
		t.Error("校验文件里不应当有它自己的一行")
	}
	names := make([]string, 0, len(sumLines))
	for _, l := range sumLines {
		f := strings.Fields(l)
		if len(f) != 2 || !hex64RE.MatchString(f[0]) || !strings.Contains(l, f[0]+"  "+f[1]) {
			t.Errorf("校验文件的一行写法不对：%q", l)
		}
		names = append(names, f[1])
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("校验文件没有按名字排序或不重复：%v", names)
	}
}

// 用例 13、24：说明文件里记的行数、字节数、SHA-256 与附件一致；少一个、多一个、改一个字节都核得出来。
func TestCheckPassesAndDetectsEveryChange(t *testing.T) {
	db, _ := newDB(t)
	seed(t, db)
	pk, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "release")
	if err := pk.Write(dir); err != nil {
		t.Fatal(err)
	}
	opts := CheckOptions{Tag: "catalog-20261223-0930", Repository: "example-org/example-repo"}
	r := Check(dir, opts)
	if !r.Passed() {
		t.Fatalf("刚写出的数据包核对不通过：%s", strings.Join(r.Problems, "；"))
	}
	if len(r.Files) != 14 {
		t.Errorf("核对过 %d 个文件，应当是 14 个（13 个附件加 release.json）", len(r.Files))
	}
	for _, f := range r.Files {
		if !f.OK {
			t.Errorf("%s 没有通过", f.Name)
		}
		if strings.HasPrefix(f.Name, PlatformDir) && f.Rows < 0 {
			t.Errorf("%s 没有核对行数", f.Name)
		}
	}
	// 标签、仓库相同时通过；不同时核得出来。
	for _, o := range []CheckOptions{{Tag: "catalog-20261223-0931"}, {Repository: "example-org/other"}, {}} {
		got := Check(dir, o)
		if o.Tag != "" || o.Repository != "" {
			if got.Passed() {
				t.Errorf("%+v 不应当通过", o)
			}
		} else if !got.Passed() {
			t.Errorf("不给标签与仓库时应当通过：%s", strings.Join(got.Problems, "；"))
		}
	}

	// 改一个字节。
	changed := filepath.Join(t.TempDir(), "changed")
	writeAgain(t, pk, changed)
	path := filepath.Join(changed, PlatformDir, "python_support_daily.jsonl.gz")
	data, _ := os.ReadFile(path)
	data[len(data)/2] ^= 0x01
	os.WriteFile(path, data, 0o644)
	if got := Check(changed, opts); got.Passed() || !hasPrefix(got.Problems, "platform/python_support_daily.jsonl.gz：") {
		t.Errorf("改了一个字节没有核出来：%v", got.Problems)
	}
	// 少一个附件。
	missing := filepath.Join(t.TempDir(), "missing")
	writeAgain(t, pk, missing)
	os.Remove(filepath.Join(missing, PlatformDir, "npm_daily.jsonl.gz"))
	if got := Check(missing, opts); got.Passed() || !contains(got.Problems, "缺少文件 platform/npm_daily.jsonl.gz") {
		t.Errorf("少一个附件没有核出来：%v", got.Problems)
	}
	// 多一个文件。
	extra := filepath.Join(t.TempDir(), "extra")
	writeAgain(t, pk, extra)
	os.WriteFile(filepath.Join(extra, PlatformDir, "extra.txt"), []byte("x"), 0o644)
	if got := Check(extra, opts); got.Passed() || !containsSub(got.Problems, "多出文件 platform/extra.txt") {
		t.Errorf("多一个文件没有核出来：%v", got.Problems)
	}
	// 说明文件里少列一个附件。
	unlisted := filepath.Join(t.TempDir(), "unlisted")
	writeAgain(t, pk, unlisted)
	doc, _ := jsonorder.Parse(pk.Manifest)
	items := doc.Values["files"].([]any)
	doc.Values["files"] = items[1:]
	doc.Keys = slices.Delete(slices.Clone(doc.Keys), 0, 0)
	os.WriteFile(filepath.Join(unlisted, ManifestName), append(jsonorder.EncodeIndent(doc), '\n'), 0o644)
	rewriteSums(t, unlisted, sha256Hex(append(jsonorder.EncodeIndent(doc), '\n')), "")
	if got := Check(unlisted, opts); got.Passed() || !containsSub(got.Problems, "release.json 里没有列出附件 platform/hot_packages_stats.volatile.jsonl.gz") {
		t.Errorf("说明文件里少列一个附件没有核出来：%v", got.Problems)
	}
	// 校验文件里少一行。
	noline := filepath.Join(t.TempDir(), "noline")
	writeAgain(t, pk, noline)
	sums, _ := os.ReadFile(filepath.Join(noline, SumsName))
	rewriteSums(t, noline, "", strings.Fields(strings.Split(string(sums), "\n")[0])[1])
	if got := Check(noline, opts); got.Passed() || !containsSub(got.Problems, "SHA256SUMS 里没有 platform/hot_packages_stats.volatile.jsonl.gz 的一行") {
		t.Errorf("校验文件里少一行没有核出来：%v", got.Problems)
	}
	// 说明文件里改一个行数。
	badRows := filepath.Join(t.TempDir(), "badrows")
	writeAgain(t, pk, badRows)
	doc, _ = jsonorder.Parse(pk.Manifest)
	fo := doc.Values["files"].([]any)[0].(*jsonorder.Object)
	fo.Values["rows"] = json.Number("999")
	newManifest := append(jsonorder.EncodeIndent(doc), '\n')
	os.WriteFile(filepath.Join(badRows, ManifestName), newManifest, 0o644)
	if got := Check(badRows, opts); got.Passed() {
		t.Error("说明文件里改了行数没有核出来")
	}
	// 说明文件的写法不是约定的写法（键的顺序换了）。
	badOrder := filepath.Join(t.TempDir(), "badorder")
	writeAgain(t, pk, badOrder)
	doc, _ = jsonorder.Parse(pk.Manifest)
	i := slices.Index(doc.Keys, "tag")
	doc.Keys[i], doc.Keys[i+1] = doc.Keys[i+1], doc.Keys[i]
	newManifest = append(jsonorder.EncodeIndent(doc), '\n')
	os.WriteFile(filepath.Join(badOrder, ManifestName), newManifest, 0o644)
	if got := Check(badOrder, opts); got.Passed() || !containsSub(got.Problems, "最外层各键的顺序") {
		t.Errorf("说明文件各键的顺序变了没有核出来：%v", got.Problems)
	}
	// 目录里没有说明文件。
	if got := Check(t.TempDir(), opts); got.Passed() {
		t.Error("没有说明文件时应当不通过")
	}
}

// 用例 28：同一个 Release 里全部附件不带目录的名字互不相同（约定第 3.7 节）。
// 说明文件里多列一项、去掉目录以后与另一个文件同名的，核对时要报出来，并写出是哪几个文件。
func TestCheckRejectsDuplicateAssetNames(t *testing.T) {
	pk := builtPackage(t)
	opts := CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository}
	for _, tc := range []struct{ name, extra, want string }{
		{"与 platform/ 下的一个附件去掉目录以后同名", "other/python_support.jsonl.gz",
			"other/python_support.jsonl.gz 与 platform/python_support.jsonl.gz 在 Release 里的名字相同（都是 python_support.jsonl.gz）"},
		{"与说明文件同名", "release.json",
			"release.json 与 release.json 在 Release 里的名字相同（都是 release.json）"},
	} {
		dir := filepath.Join(t.TempDir(), "release")
		writeAgain(t, pk, dir)
		doc, _ := jsonorder.Parse(pk.Manifest)
		items := doc.Values["files"].([]any)
		entry := &jsonorder.Object{Keys: []string{"name", "bytes", "sha256"},
			Values: map[string]any{"name": tc.extra, "bytes": json.Number("1"), "sha256": shaA}}
		// files 按 name 排序：多出来的一项放在它该在的位置。
		nameOf := func(i int) string {
			s, _ := field[string](items[i].(*jsonorder.Object), "name")
			return s
		}
		at := len(items)
		for i := range items {
			if nameOf(i) > tc.extra {
				at = i
				break
			}
		}
		items = append(items, nil)
		copy(items[at+1:], items[at:])
		items[at] = entry
		doc.Values["files"] = items
		newManifest := append(jsonorder.EncodeIndent(doc), '\n')
		if err := os.WriteFile(filepath.Join(dir, ManifestName), newManifest, 0o644); err != nil {
			t.Fatal(err)
		}
		rewriteSums(t, dir, sha256Hex(newManifest), "")
		got := Check(dir, opts)
		if got.Passed() || !contains(got.Problems, tc.want) {
			t.Errorf("%s：应报 %q，得到 %v", tc.name, tc.want, got.Problems)
		}
	}
	// 现在的数据包：13 个附件与两个小文件不带目录的名字互不相同，核对通过。
	dir := filepath.Join(t.TempDir(), "release")
	writeAgain(t, pk, dir)
	if got := Check(dir, opts); !got.Passed() {
		t.Fatalf("现在的数据包核对应通过：%v", got.Problems)
	}
}

func writeAgain(t *testing.T, pk *Package, dir string) {
	t.Helper()
	if err := pk.Write(dir); err != nil {
		t.Fatal(err)
	}
}

// rewriteSums 重写校验文件：manifestSum 不为空时把 release.json 那一行的摘要换成它；drop 不为空时去掉这个名字的那一行。
func rewriteSums(t *testing.T, dir, manifestSum, drop string) {
	t.Helper()
	path := filepath.Join(dir, SumsName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			if fields[1] == drop {
				continue
			}
			if fields[1] == ManifestName && manifestSum != "" {
				line = manifestSum + "  " + ManifestName
			}
		}
		if line != "" {
			out.WriteString(line + "\n")
		}
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool { return slices.Contains(list, s) }

// 用例 9、10、11 的反例：附件的内容不合约定时核得出来。
func TestValidateAttachmentRejectsBadContent(t *testing.T) {
	a, _ := AttachmentByName(PlatformDir + "python_support_daily.jsonl.gz")
	good := `{"date":"2026-12-22","total":56110,"native":7343,"pure":90074,"in_progress":11284,"new_rows":12,"newly_succeeded":3}` + "\n"
	one := func(line string) string { return line + "\n" }
	cases := []struct {
		name  string
		lines string
		mtime bool
		want  string
	}{
		{"合规的附件", good, false, ""},
		{"多一个空行", good + "\n", false, "不是 JSON 对象"},
		{"空的附件", "", false, ""},
		{"键的顺序不同", one(`{"total":56110,"date":"2026-12-22","native":7343,"pure":90074,"in_progress":11284,"new_rows":12,"newly_succeeded":3}`), false, "键与约定里这张表的列不同或顺序不同"},
		{"少一个键", one(`{"date":"2026-12-22","total":56110}`), false, "键与约定里这张表的列不同或顺序不同"},
		{"日期的写法不对", one(`{"date":"2026/12/22","total":1,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "date 列：日期要写成"},
		{"不存在的日期", one(`{"date":"2026-13-40","total":1,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "不是真实的日期"},
		{"不是整数", one(`{"date":"2026-12-22","total":"56110","native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "total 列：要是整数"},
		{"小数", one(`{"date":"2026-12-22","total":1.5,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "total 列：要是整数"},
		{"超出范围", one(`{"date":"2026-12-22","total":2147483648,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "超出范围"},
		{"不能为空的列是空值", one(`{"date":"2026-12-22","total":null,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}`), false, "平台表里这一列不能为空"},
		{"没有排序", good + `{"date":"2026-12-21","total":1,"native":0,"pure":0,"in_progress":0,"new_rows":0,"newly_succeeded":0}` + "\n", false, "没有按唯一键排序"},
		{"唯一键重复", good + good, false, "唯一键重复"},
		{"不是紧凑的写法", one(`{"date": "2026-12-22", "total": 1, "native": 0, "pure": 0, "in_progress": 0, "new_rows": 0, "newly_succeeded": 0}`), false, "不是紧凑的写法"},
		{"压缩包的头部写了时间", one(good), true, "压缩包的头部写了生成时间或原文件名"},
	}
	for _, c := range cases {
		data := gzipBytes(t, c.lines, c.mtime)
		_, problems := ValidateAttachment(a, data)
		if c.want == "" {
			if len(problems) > 0 {
				t.Errorf("%s：不应当有问题，得到 %v", c.name, problems)
			}
		} else if !hasPrefix(problems, "") || !containsSub(problems, c.want) {
			t.Errorf("%s：应当报「%s」，得到 %v", c.name, c.want, problems)
		}
	}

	// 取值受限制的列与时间列。
	b, _ := AttachmentByName(PlatformDir + "python_support.jsonl.gz")
	flag := `{"name":"x","version":null,"flag":"yes","success_date":null,"category":"other","source":"api_report","first_seen":"2026-12-22T01:00:00Z"}` + "\n"
	if _, problems := ValidateAttachment(b, gzipBytes(t, flag, false)); !containsSub(problems, "取值 \"yes\" 不在规定的几种里") {
		t.Errorf("flag 的取值不对没有核出来：%v", problems)
	}
	badTime := strings.Replace(flag, `"2026-12-22T01:00:00Z"`, `"2026-12-22 01:00:00"`, 1)
	if _, problems := ValidateAttachment(b, gzipBytes(t, badTime, false)); !containsSub(problems, "时间要写成世界时的") {
		t.Errorf("时间的写法不对没有核出来：%v", problems)
	}
	w, _ := AttachmentByName(PlatformDir + "python_wheels.jsonl.gz")
	wheel := `{"package_name":"n","package_version":"1","arch":"arm","python_tag":"cp39","abi_tag":"cp39","platform_tag":"linux_aarch64","filename":"n-1.whl","size":1,"sha256":"` + shaA + `","uploaded_at":null}` + "\n"
	if _, problems := ValidateAttachment(w, gzipBytes(t, wheel, false)); !containsSub(problems, "arch 列：取值 \"arm\" 不在规定的几种里") {
		t.Errorf("arch 的取值不对没有核出来：%v", problems)
	}
	if _, problems := ValidateAttachment(w, gzipBytes(t, strings.Replace(wheel, `"size":1`, `"size":null`, 1), false)); !containsSub(problems, "不能为空") {
		t.Errorf("size 为空没有核出来：%v", problems)
	}
}

func containsSub(list []string, sub string) bool {
	for _, s := range list {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// gzipBytes 照附件的写法压缩；mtime 为真时在头部写上生成时间（不合约定的写法）。
func gzipBytes(t *testing.T, raw string, mtime bool) []byte {
	t.Helper()
	var out bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if mtime {
		gz.ModTime = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	}
	gz.Write([]byte(raw))
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// 读到的值不合约定时不生成数据包。
func TestBuildRejectsBadData(t *testing.T) {
	db, _ := newDB(t)
	if _, err := Build(context.Background(), db, testOptions()); err == nil || !strings.Contains(err.Error(), "映像表 py_support 是空的") {
		t.Errorf("映像是空的时应当不生成，得到 %v", err)
	}
	seed(t, db)
	// 只写不删的表可以是空的。
	if _, err := db.Exec(`DELETE FROM npm_daily`); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), db, testOptions()); err != nil {
		t.Errorf("只写不删的表是空的时应当照常生成：%v", err)
	}
	if _, err := db.Exec(`UPDATE py_support SET flag = 'yes' WHERE name = 'zlib'`); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(context.Background(), db, testOptions()); err == nil || !strings.Contains(err.Error(), "flag 列") {
		t.Errorf("取值不合规定时应当不生成，得到 %v", err)
	}
	db.Exec(`UPDATE py_support SET flag = '是' WHERE name = 'zlib'`)
	db.Exec(`UPDATE py_support_daily SET total = 'many'`)
	if _, err := Build(context.Background(), db, testOptions()); err == nil || !strings.Contains(err.Error(), "不是整数") {
		t.Errorf("整数列里不是整数时应当不生成，得到 %v", err)
	}
	// 选项不对。
	for _, o := range []Options{func() Options { x := testOptions(); x.Tag = "bad tag"; return x }(),
		func() Options { x := testOptions(); x.Repository = "no-slash"; return x }(),
		func() Options { x := testOptions(); x.Component.ProgramSHA256 = "ABC"; return x }(),
		func() Options { x := testOptions(); x.GeneratedAt = time.Time{}; return x }()} {
		if _, err := Build(context.Background(), db, o); err == nil {
			t.Errorf("%+v 不应当生成", o)
		}
	}
}

// delete_allowed 的判断，规则与组件直接写平台的表时相同。
func TestDeleteDecision(t *testing.T) {
	db, _ := newDB(t)
	seed(t, db)
	type reg struct {
		slug   string
		pulled int
		err    string
	}
	report := func(totalSkipped int, only []string, regs ...reg) string {
		var items []string
		for _, r := range regs {
			e := "null"
			if r.err != "" {
				e = `"` + r.err + `"`
			}
			items = append(items, `{"slug":"`+r.slug+`","type":"x","pulled":`+strconv.Itoa(r.pulled)+`,"written":0,"purged":0,"error":`+e+`}`)
		}
		out := `{"result":{"ok":true,"total_pulled":1,"total_skipped":` + strconv.Itoa(totalSkipped) + `,"registries":[` + strings.Join(items, ",") + `]},"elapsed_seconds":1.0`
		if len(only) > 0 {
			quoted := make([]string, len(only))
			for i, o := range only {
				quoted[i] = `"` + o + `"`
			}
			out += `,"only":[` + strings.Join(quoted, ",") + `]`
		}
		return out + "}"
	}
	conanOK, pypiOK, npmOK := reg{"conan", 100, ""}, reg{"pypi", 100, ""}, reg{"npm", 50, ""}
	pypiErr := reg{"pypi", 0, "没有令牌"}
	cases := []struct {
		name       string
		report     string // 空：不给 registry 的输出
		purge      string
		registries string
		wantPP     bool // python_packages 允不允许删除
		wantRP     bool // reg_packages 允不允许删除
		wantURL    string
	}{
		{"没有给 registry 的输出", "", "pypi", "conan,pypi", false, false, ""},
		{"默认的删除名单", report(0, nil, conanOK, pypiOK), "pypi", "conan,pypi", true, false, ""},
		{"删除名单里有 conan", report(0, nil, conanOK, pypiOK), "pypi,conan", "conan,pypi", true, true, "%/conan/%"},
		{"pypi 出错", report(0, nil, conanOK, pypiErr), "pypi", "conan,pypi", false, false, ""},
		{"只采集了给出的几项", report(0, []string{"pypi/numpy"}, reg{"pypi", 1, ""}), "pypi", "conan,pypi", false, false, ""},
		{"没有同步设置里的全部仓库", report(0, nil, pypiOK), "pypi", "conan,pypi", false, false, ""},
		{"conan 跳过的条数不超过 20%", report(10, nil, conanOK, pypiOK), "pypi,conan", "conan,pypi", true, true, "%/conan/%"},
		{"conan 跳过的条数超过 20%", report(21, nil, conanOK, pypiOK), "pypi,conan", "conan,pypi", true, false, ""},
		{"删除名单里有两个类型不是 pypi 的仓", report(0, nil, conanOK, npmOK, pypiOK), "pypi,conan,npm", "conan,pypi,npm", true, false, ""},
	}
	for _, c := range cases {
		o := testOptions()
		o.Purge, o.Registries = splitCSV(c.purge), splitCSV(c.registries)
		if c.report != "" {
			rs, err := ParseRegistryReport([]byte(c.report))
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			o.Registry = rs
		}
		pk, err := Build(context.Background(), db, o)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if pk.Delete["python_packages"] != c.wantPP || pk.Delete["reg_packages"] != c.wantRP || pk.URLPattern != c.wantURL {
			t.Errorf("%s：得到 python_packages=%v reg_packages=%v url_pattern=%q，应当是 %v %v %q；说明：%v",
				c.name, pk.Delete["python_packages"], pk.Delete["reg_packages"], pk.URLPattern, c.wantPP, c.wantRP, c.wantURL, pk.Notes)
		}
		// 不允许删除时，说明里要提到这张表与「不允许删除」。
		if !c.wantPP && !explains(pk.Notes, "python_packages") {
			t.Errorf("%s：python_packages 不允许删除时要有说明：%v", c.name, pk.Notes)
		}
		if !c.wantRP && !explains(pk.Notes, "reg_packages") {
			t.Errorf("%s：reg_packages 不允许删除时要有说明：%v", c.name, pk.Notes)
		}
		if c.wantPP && c.wantRP && len(pk.Notes) != 0 {
			t.Errorf("%s：两张表都允许删除时不应当再有说明：%v", c.name, pk.Notes)
		}
	}
}

func splitCSV(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// 只读 registry 的输出里与删除有关的几项。
func TestParseRegistryReport(t *testing.T) {
	whole := `{"result":{"ok":true,"total_pulled":200,"total_skipped":3,"registries":[{"slug":"conan","type":"conan","pulled":100,"written":90,"purged":0,"error":null},
		{"slug":"pypi","type":"pypi","pulled":100,"written":95,"purged":2,"error":null}]},"details":{"files":{}},"elapsed_seconds":12.5}`
	rs, err := ParseRegistryReport([]byte(whole))
	if err != nil {
		t.Fatal(err)
	}
	if len(rs.Registries) != 2 || rs.TotalSkipped != 3 || len(rs.Only) != 0 {
		t.Errorf("读出的结果不对：%+v", rs)
	}
	if r, ok := rs.Result("PYPI"); !ok || r.Pulled != 100 || r.Error != "" {
		t.Errorf("pypi 的结果不对：%+v %v", r, ok)
	}
	if _, ok := rs.Result("npm"); ok {
		t.Error("没有同步的仓不应当有结果")
	}
	only := `{"result":{"ok":true,"registries":[{"slug":"pypi","pulled":1,"error":null}]},"only":["pypi/numpy"],"elapsed_seconds":1}`
	rs, err = ParseRegistryReport([]byte(only))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rs.Only, []string{"pypi/numpy"}) {
		t.Errorf("only 读成了 %v", rs.Only)
	}
	// 只有 result 那一项时也读得出。
	rs, err = ParseRegistryReport([]byte(`{"ok":false,"registries":[{"slug":"pypi","pulled":0,"error":"没有令牌"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if r, _ := rs.Result("pypi"); r.Error != "没有令牌" || r.Pulled != 0 {
		t.Errorf("pypi 的结果不对：%+v", r)
	}
	for _, bad := range []string{`{"result":{"ok":true}}`, `{"result":{"registries":"x"}}`, `[]`, `not json`} {
		if _, err := ParseRegistryReport([]byte(bad)); err == nil {
			t.Errorf("%s 不应当读得出", bad)
		}
	}
}

// 列的类型与能不能为空，与平台表的建表语句相同（测试数据里的副本）。
func TestColumnKindsMatchPlatformSchema(t *testing.T) {
	ddl, err := os.ReadFile(filepath.Join("..", "platform", "testdata", "platform", "schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	tables := parseDDL(t, string(ddl))
	// 平台表里不能为空、附件里可以写空值的列：python_wheels.uploaded_at（空值表示没有版本标签的推送时间，写进平台时取写入的时刻）。
	exceptions := map[string]bool{"python_wheels.uploaded_at": true}
	usedNullable := map[string]bool{}
	usedKinds := map[string]bool{}
	for _, a := range Attachments {
		cols, ok := tables[a.Table]
		if !ok {
			t.Errorf("平台的表里没有 %s", a.Table)
			continue
		}
		for _, c := range a.Columns {
			col, ok := cols[c]
			if !ok && a.Table == "python_wheels" && (c == "package_name" || c == "package_version") {
				// python_wheels 的附件写包名与版本，不写平台表里的 package_id（约定第 3.6 节）。
				continue
			}
			if !ok {
				t.Errorf("%s 的附件里有平台的表里没有的列 %s", a.Table, c)
				continue
			}
			var want kind
			switch col.dataType {
			case "text", "character varying":
				want = kindText
			case "smallint":
				want = kindInt16
			case "integer":
				want = kindInt32
			case "timestamptz", "timestamp with time zone":
				want = kindTime
			case "date":
				want = kindDate
			default:
				t.Errorf("%s.%s 的类型 %s 在约定第 3.6.2 节里没有写法", a.Table, c, col.dataType)
			}
			if got := columnKinds[a.Table][c]; got != want {
				t.Errorf("%s.%s 在平台表里是 %s，附件里应当按 %v 写，现在是 %v", a.Table, c, col.dataType, want, got)
			}
			if slices.Contains(nullable[a.Table], c) {
				usedNullable[a.Table+"."+c] = true
			}
			if _, typed := columnKinds[a.Table][c]; typed {
				usedKinds[a.Table+"."+c] = true
			}
			nullableHere := !col.notNull || exceptions[a.Table+"."+c]
			nullableAttachment := slices.Contains(nullable[a.Table], c)
			if nullableHere != nullableAttachment {
				t.Errorf("%s.%s 在平台表里%s可以为空，附件里%s可以为空", a.Table, c, yesNo(nullableHere), yesNo(nullableAttachment))
			}
		}
	}
	for table, cols := range nullable {
		for _, c := range cols {
			if !usedNullable[table+"."+c] {
				t.Errorf("nullable 里多了没有被附件用到的列 %s.%s", table, c)
			}
		}
	}
	for table, kinds := range columnKinds {
		for c := range kinds {
			if !usedKinds[table+"."+c] {
				t.Errorf("columnKinds 里多了没有被附件用到的列 %s.%s", table, c)
			}
		}
	}
}

type ddlColumn struct {
	dataType string
	notNull  bool
}

// parseDDL 从建表语句里读出每张表的每一列的类型，与有没有 NOT NULL。
func parseDDL(t *testing.T, ddl string) map[string]map[string]ddlColumn {
	t.Helper()
	out := map[string]map[string]ddlColumn{}
	sc := bufio.NewScanner(strings.NewReader(ddl))
	table := ""
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "CREATE TABLE"):
			f := strings.Fields(strings.TrimSuffix(line, "("))
			table = strings.Trim(f[len(f)-1], ",(")
			out[table] = map[string]ddlColumn{}
		case table != "" && line == ");":
			table = ""
		case table != "":
			f := strings.Fields(line)
			if len(f) < 2 {
				continue
			}
			typ := strings.TrimSuffix(strings.ToLower(f[1]), ",")
			switch typ {
			case "text", "character", "smallint", "integer", "timestamptz", "timestamp", "date":
			default:
				continue
			}
			if typ == "character" && len(f) >= 3 && strings.HasPrefix(strings.ToLower(f[2]), "varying") {
				typ = "character varying"
			}
			if typ == "timestamp" && len(f) >= 6 {
				typ = "timestamp with time zone"
			}
			upper := strings.ToUpper(line)
			out[table][f[0]] = ddlColumn{dataType: typ, notNull: strings.Contains(upper, "NOT NULL") || strings.Contains(upper, "PRIMARY KEY")}
		}
	}
	return out
}

// 校验文件与 sha256sum 的输出相同：有 sha256sum 时用它核对一遍。
func TestSumsMatchesSha256sum(t *testing.T) {
	if _, err := exec.LookPath("sha256sum"); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("没有 sha256sum")
		}
		t.Skip("没有 sha256sum")
	}
	db, _ := newDB(t)
	seed(t, db)
	pk, err := Build(context.Background(), db, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "release")
	if err := pk.Write(dir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sha256sum", "-c", SumsName)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("sha256sum -c 没有通过：%v\n%s", err, out)
	}
}

func yesNo(b bool) string { return map[bool]string{true: "", false: "不"}[b] }

// explains 报告说明里有没有某一条同时提到这张表与「不允许删除」。
func explains(notes []string, table string) bool {
	for _, n := range notes {
		if strings.Contains(n, table) && strings.Contains(n, "不允许删除") {
			return true
		}
	}
	return false
}
