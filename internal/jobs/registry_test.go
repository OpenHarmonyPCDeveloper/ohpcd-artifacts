package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// fixture 是一次测试用的替身服务与数据目录。
type fixture struct {
	cnb        *httptest.Server
	index      *httptest.Server
	paths      Paths
	log        *slog.Logger
	pypiList   []map[string]any
	pages      map[string]string // 包名 → 文件列表页
	missing    map[string]bool   // 详情接口对它回答 404 的包名
	authSeen   atomic.Bool       // 有请求带着认证信息来过（请求可能同时到达）
	listStatus int               // 不是 0 时列包接口用这个状态码应答

	versionDetailCalls  atomic.Int64     // 版本详情接口被调用的次数（取文件大小时有几个请求同时进行）
	sizes               map[string]int64 // 文件名 → 版本详情接口应答里的大小；没有给时用 sizeOf 算
	noSize              map[string]bool  // 版本详情接口应答里不带 size 的文件名
	versionDetailStatus map[string]int   // 「包名@版本」→ 版本详情接口回答的状态码（不是 0 时不给应答）
	versionDetailBare   map[string]bool  // 「包名@版本」→ 版本详情接口的应答里没有 files
}

var pageFileRe = regexp.MustCompile(`>([^<]+)</a>`)

// pageFiles 列出一个文件列表页上的全部文件名。
func pageFiles(page string) []string {
	var out []string
	for _, m := range pageFileRe.FindAllStringSubmatch(page, -1) {
		out = append(out, m[1])
	}
	return out
}

// sizeOf 是替身给一个文件的大小：没有另外给定时按文件名的长度算（各个文件不相同）。
func sizeOf(filename string) int64 {
	return int64(1000 + len(filename))
}

// calls 是版本详情接口到目前为止被调用的次数。
func (f *fixture) calls() int { return int(f.versionDetailCalls.Load()) }

func newFixture(t *testing.T) *fixture {
	f := &fixture{pages: map[string]string{}, missing: map[string]bool{}, sizes: map[string]int64{}, noSize: map[string]bool{},
		versionDetailStatus: map[string]int{}, versionDetailBare: map[string]bool{}, log: slog.New(slog.NewTextHandler(&strings.Builder{}, nil))}
	f.cnb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := r.BasicAuth(); ok {
			f.authSeen.Store(true)
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		name := parts[len(parts)-1]
		// 版本详情：/<组>/pypi/-/packages/pypi/<包名>/-/tag/<版本>。
		// 应答里的 files 是这个包的文件列表页上属于这个版本的文件，大小取自 sizes（没有给时按 sizeOf 算）。
		// 应答里其余的值都是编的（记字段形状的测试看它们的类型），记录里不应当出现它们。
		if len(parts) == 9 && parts[2] == "-" && parts[3] == "packages" && parts[6] == "-" && parts[7] == "tag" {
			f.versionDetailCalls.Add(1)
			pkg, version := parts[5], parts[8]
			key := pkg + "@" + version
			if status := f.versionDetailStatus[key]; status != 0 {
				w.WriteHeader(status)
				return
			}
			detail := map[string]any{
				"name": "VALUE-PKG", "version": "VALUE-VER", "created_at": "2001-01-01T00:00:00+08:00",
				"tags": []any{map[string]any{"name": "VALUE-TAG", "last_pusher": map[string]any{"nickname": "VALUE-NICK", "push_at": "2001-01-02T00:00:00+08:00"}}},
			}
			if !f.versionDetailBare[key] {
				var files []map[string]any
				for _, fn := range pageFiles(f.pages[pkg]) {
					if wheel.ParseFilename(fn).Version != version {
						continue
					}
					item := map[string]any{"name": fn}
					if !f.noSize[fn] {
						size, ok := f.sizes[fn]
						if !ok {
							size = sizeOf(fn)
						}
						item["size"] = size
					}
					if len(files) == 0 {
						// 第一项多带两个字段：记字段形状的测试核对「只在部分项里有的字段」。
						item["sha256"], item["created_at"] = "VALUE-SHA", "2001-01-03T00:00:00+08:00"
					}
					files = append(files, item)
				}
				detail["files"] = files
			}
			b, _ := json.Marshal(map[string]any{"pypi": detail})
			w.Write(b)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/-/packages") {
			if f.listStatus != 0 {
				w.WriteHeader(f.listStatus)
				return
			}
			// conan 仓是空的；pypi 仓返回测试给定的包。
			results := f.pypiList
			if !strings.Contains(r.URL.Path, "/pypi/") {
				results = nil
			}
			b, _ := json.Marshal(map[string]any{"count": len(results), "results": results})
			w.Write(b)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/-/tags") {
			w.Write([]byte(`{"pypi": []}`))
			return
		}
		if f.missing[name] {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var tags []any
		for _, it := range f.pypiList {
			if it["name"] == name {
				tags = it["tags"].([]any)
			}
		}
		b, _ := json.Marshal(map[string]any{"pypi": map[string]any{
			"package": name, "desc": "desc " + name, "address": "https://pypi.cnb.cool/-/registries/" + name,
			"pull_count": 7, "tag_total": len(tags), "tags": tags,
		}})
		w.Write(b)
	}))
	f.index = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/simple/"), "/")
		page, ok := f.pages[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(page))
	}))
	t.Cleanup(func() { f.cnb.Close(); f.index.Close() })
	f.paths = Paths{DataDir: filepath.Join(t.TempDir(), "data"), RunDir: filepath.Join(t.TempDir(), "run")}
	return f
}

func (f *fixture) config() config.Config {
	cfg := config.Default()
	cfg.Registry.APIBase = f.cnb.URL
	cfg.Files.IndexBase = f.index.URL + "/simple"
	cfg.Files.Threads = 2
	return cfg
}

func pkg(name string, versions ...string) map[string]any {
	var tags []any
	for i, v := range versions {
		tags = append(tags, map[string]any{"name": v, "pull_count": i + 1,
			"last_pusher": map[string]any{"nickname": "dev", "push_at": fmt.Sprintf("2026-06-%02dT00:00:00Z", i+1)}})
	}
	return map[string]any{"name": name, "description": "list desc " + name, "pull_count": 2, "tags": tags}
}

func anchor(filename, sha string) string {
	return `<a href="../../packages/aa/bb/` + filename + `#sha256=` + sha + `">` + filename + `</a><br>`
}

func TestRunRegistryEndToEnd(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4"), pkg("gsd", "5.0.1"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	numpy := strings.Join([]string{
		anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1"),
		anchor("numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "a2"),
		anchor("numpy-2.2.6-cp314-cp314-ohos_aarch64.whl", "a3"),
		anchor("numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", "a4"),
		anchor("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "b1"),
		anchor("numpy-1.26.4-py3-none-any.whl", "b2"),
		anchor("numpy-9.9.9-cp312-cp312-ohos_aarch64.whl", "c1"), // 制品仓里有文件、但没有这个版本标签
	}, "\n")
	f.pages["numpy"] = "<html><body>" + numpy + "</body></html>"
	f.pages["gsd"] = "<html><body>" + anchor("gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "d1") + "</body></html>"
	f.pages["charset-normalizer"] = "<html><body>" +
		anchor("charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "e1") +
		anchor("charset_normalizer-3.4.7-py3-none-any.whl", "e2") + "</body></html>"

	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	report, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatalf("第一次运行出错：%v", err)
	}
	if !f.authSeen.Load() {
		t.Error("取制品仓的接口时应当带认证信息")
	}
	// 结果的形状与平台后端现在的相同：六个键，每个仓库的条目也是固定的六个键。
	for _, key := range []string{"ok", "total_pulled", "total_written", "total_skipped", "total_purged", "registries"} {
		if _, ok := report[key]; !ok {
			t.Errorf("结果里缺少键 %s：%v", key, report)
		}
	}
	regs := report["registries"].([]map[string]any)
	if len(regs) != 2 || regs[0]["slug"] != "conan" || regs[1]["slug"] != "pypi" || regs[1]["pulled"] != 3 {
		t.Errorf("各仓库的结果不对：%v", regs)
	}
	if len(regs[1]) != 6 {
		t.Errorf("每个仓库的条目应当有 6 个键，得到 %d：%v", len(regs[1]), regs[1])
	}
	if report["total_written"] != 5 || details.PythonRows != 5 || details.UnnamedVersions != 0 {
		t.Errorf("写进 python_packages 的行应当是 5：%v %+v", report["total_written"], details)
	}
	want := WheelCounts{Packages: 3, Versions: 4, Units: 10, WheelFiles: 8, InRegistryVersions: 5,
		UnitsByRuntime: map[string]int{"3.12": 4, "3.13": 2, "3.14": 2, "3.15": 2}}
	if !reflect.DeepEqual(*details.Counts, want) {
		t.Errorf("新口径的数字不对：\n 得到 %+v\n 要是 %+v", *details.Counts, want)
	}
	if details.Files.Checked != 3 || details.Files.Failed != 0 || details.Files.WithoutTag != 1 {
		t.Errorf("取文件列表页的统计不对：%+v", details.Files)
	}
	// 取文件大小：有本平台 wheel 文件的 4 个版本各取到一次。
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 4}) {
		t.Errorf("取文件大小的统计不对：%+v", details.Sizes)
	}

	// 运行记录与状态文件都写了。
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	last, err := st.LastRun("registry")
	if err != nil || last.Status != store.StatusOK || string(last.Result) == "" || string(last.Details) == "" {
		t.Fatalf("运行记录不对：%v %+v", err, last)
	}
	var rec struct {
		Result  map[string]any `json:"result"`
		Details struct {
			Counts WheelCounts `json:"counts"`
		} `json:"details"`
	}
	// runs.result 与 runs.details 各是一段 JSON。
	if err := json.Unmarshal([]byte(`{"result":`+string(last.Result)+`,"details":`+string(last.Details)+`}`), &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Result["ok"] != true || rec.Details.Counts.Units != 10 {
		t.Errorf("运行记录里的结果不对：%s %s", last.Result, last.Details)
	}
	status, err := os.ReadFile(f.paths.StatusPath())
	if err != nil || !strings.Contains(string(status), `"last_result": "ok"`) {
		t.Errorf("状态文件不对：%v %s", err, status)
	}

	// 第二次运行：gsd 已不在制品仓里；numpy 与 charset-normalizer 的标签没有变，不重新取文件列表页。
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	delete(f.pages, "gsd")
	report, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatalf("第二次运行出错：%v", err)
	}
	if details.Files.Skipped != 2 || details.Files.Checked != 0 {
		t.Errorf("标签没有变的包不应当再取文件列表页：%+v", details.Files)
	}
	want2 := WheelCounts{Packages: 2, Versions: 3, Units: 6, WheelFiles: 7, InRegistryVersions: 4,
		UnitsByRuntime: map[string]int{"3.12": 3, "3.13": 1, "3.14": 1, "3.15": 1}}
	if !reflect.DeepEqual(*details.Counts, want2) {
		t.Errorf("去掉 gsd 以后：\n 得到 %+v\n 要是 %+v", *details.Counts, want2)
	}
	// 大小都取过、推送时间没有变：这一次不请求版本详情接口。
	if !reflect.DeepEqual(details.Sizes, SizesStats{}) || f.calls() != 1+4 {
		t.Errorf("第二次运行不应当再取文件大小：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
	var listed int
	if err := st.DB().QueryRow(`SELECT listed FROM registry_packages WHERE name = 'gsd'`).Scan(&listed); err != nil || listed != 0 {
		t.Errorf("gsd 应当记成「现在不在制品仓里」：%v %d", err, listed)
	}
	var files int
	// gsd 的文件留在库里，只是不再计入。
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM registry_files f JOIN registry_packages p ON p.id = f.package_id
		WHERE p.name = 'gsd'`).Scan(&files); err != nil || files != 1 {
		t.Errorf("gsd 的文件应当还在库里：%v %d", err, files)
	}

	// 平台表的映像：pypi 在删除名单里，gsd 下架以后它在 python_packages 的映像里的行也删掉；
	// 写进去的行分类是 utilities、状态是 adapted。
	var pk int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM py_packages`).Scan(&pk); err != nil || pk != 4 {
		t.Errorf("python_packages 的映像应当剩 4 行：%v %d", err, pk)
	}
	var cat, stt string
	if err := st.DB().QueryRow(`SELECT category, status FROM py_packages WHERE name = 'numpy' AND version = '2.2.6'`).Scan(&cat, &stt); err != nil ||
		cat != "utilities" || stt != "adapted" {
		t.Errorf("映像里的固定值不对：%v %s %s", err, cat, stt)
	}
}

func TestRunRegistryFailures(t *testing.T) {
	f := newFixture(t)
	// 没有令牌：与现在相同，每个仓库记一条错误，这次运行算失败。流水线按退出码 4 认出是认证的问题。
	_, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{}, f.paths, RegistryOptions{}, f.log)
	if !errors.Is(err, ErrRegistryAuth) || ExitCode(err) != 4 || !strings.Contains(err.Error(), "连续第 1 次") {
		t.Errorf("没有令牌时应当报认证失败、退出码 4、写明是连续第 1 次，得到 %v（退出码 %d）", err, ExitCode(err))
	}
	st, _ := OpenStore(f.paths)
	defer st.Close()
	last, _ := st.LastRun("registry")
	var result map[string]any
	_ = json.Unmarshal(last.Result, &result)
	regs := result["registries"].([]any)
	if last.Status != store.StatusFailed || result["ok"] != false || len(regs) != 2 {
		t.Errorf("没有令牌时的运行记录不对：%+v %s", last, last.Result)
	}

	// 已有运行在进行：不再运行，退出码是 3。
	release, err := Acquire(f.paths, "registry")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = RunRegistry(context.Background(), f.config(), config.Secrets{RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log)
	if !errors.Is(err, ErrAlreadyRunning) || ExitCode(err) != 3 {
		t.Errorf("已有运行时应当报已有运行、退出码 3：%v", err)
	}
	release()
	if ExitCode(nil) != 0 || ExitCode(errors.New("x")) != 1 {
		t.Error("退出码：成功 0，出错 1")
	}
}

// 列包接口回答 401（令牌过期或不正确）时这件事失败：退出码是 4，错误里写明是认证的问题、连这是第几次；映像保持上一轮的样子。
// 以前列包失败被当成「仓库里没有包」：这一步以成功结束，报告里写取到 0 个包，读的人会以为制品仓真的是空的。
func TestRunRegistryListingUnauthorized(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "1.0")}
	sec := config.Secrets{RegistryToken: "t"}
	ctx := context.Background()
	run := func() (map[string]any, error) {
		report, _, err := RunRegistry(ctx, f.config(), sec, f.paths, RegistryOptions{SkipFiles: true}, f.log)
		return report, err
	}
	count := func() int {
		t.Helper()
		st, err := OpenStore(f.paths)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		var n int
		if err := st.DB().QueryRow(`SELECT count(*) FROM py_packages`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// 先成功一轮，映像里有 numpy。
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	if count() != 1 {
		t.Fatalf("成功一轮以后映像里应有 1 行，得到 %d 行", count())
	}

	// 令牌过期：列包回答 401，连着三次。
	f.listStatus = http.StatusUnauthorized
	for i := 1; i <= 3; i++ {
		report, err := run()
		if !errors.Is(err, ErrRegistryAuth) || ExitCode(err) != 4 {
			t.Fatalf("第 %d 次：应当报认证失败、退出码 4，得到 %v（退出码 %d）", i, err, ExitCode(err))
		}
		if want := fmt.Sprintf("连续第 %d 次", i); !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "HTTP 401") {
			t.Errorf("第 %d 次：错误里应写明「%s」与 HTTP 401，得到 %v", i, want, err)
		}
		if report["ok"] != false {
			t.Errorf("第 %d 次：报告里应写明没有成功：%v", i, report)
		}
	}
	if n := count(); n != 1 {
		t.Errorf("列不到包时映像应保持上一轮的样子（1 行），得到 %d 行", n)
	}

	// 令牌换好以后成功一轮，连续的次数重新从 1 数。
	f.listStatus = 0
	if _, err := run(); err != nil {
		t.Fatal(err)
	}
	f.listStatus = http.StatusUnauthorized
	if _, err := run(); err == nil || !strings.Contains(err.Error(), "连续第 1 次") {
		t.Errorf("成功一轮以后再失败应写成连续第 1 次，得到 %v", err)
	}
}

// 列包因为别的原因失败（这里回答 404）时这件事同样失败，但不算认证的问题：退出码是 1，每个仓库各记一条原因。
func TestRunRegistryListingFailed(t *testing.T) {
	f := newFixture(t)
	f.listStatus = http.StatusNotFound
	_, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log)
	if err == nil || errors.Is(err, ErrRegistryAuth) || ExitCode(err) != 1 {
		t.Fatalf("列包失败时应当出错、退出码 1，得到 %v（退出码 %d）", err, ExitCode(err))
	}
	for _, want := range []string{"制品仓 conan 的包清单没有取到：HTTP 404", "制品仓 pypi 的包清单没有取到：HTTP 404"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("错误里应有「%s」，得到 %v", want, err)
		}
	}
}

func TestRunRegistrySkipsFilesOnDemand(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	sec := config.Secrets{RegistryToken: "t"}
	_, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 1 || details.Counts.Units != 1 {
		t.Fatalf("第一次运行：%+v %+v", details.Files, details.Counts)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 1+1 {
		t.Fatalf("第一次运行应当取一次文件大小（另有一次是记字段形状）：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
	// 要求不取文件列表页：库里已有的文件照旧计入，也不取文件大小。
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{SkipFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 0 || details.Files.Skipped != 0 || details.Counts.Units != 1 ||
		!reflect.DeepEqual(details.Sizes, SizesStats{}) || f.calls() != 1+1 {
		t.Errorf("不取文件列表页时应当沿用已有的文件、不取文件大小：%+v %+v，调用了 %d 次", details.Files, details.Sizes, f.calls())
	}
	// 页面取不到（404）：保留上一轮的文件，记成没取到，适配单元的数字不变。
	delete(f.pages, "numpy")
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{RefetchFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 0 || details.Files.Failed != 1 || details.Counts.Units != 1 {
		t.Errorf("页面没取到时应当保留上一轮的文件：%+v %+v", details.Files, details.Counts)
	}
}
