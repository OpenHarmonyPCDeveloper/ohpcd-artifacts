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
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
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
	authSeen   bool
	listStatus int // 不是 0 时列包接口用这个状态码应答

	versionDetailCalls   int  // 版本详情接口被调用的次数
	versionDetailMissing bool // 版本详情接口回答 404
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{pages: map[string]string{}, missing: map[string]bool{}, log: slog.New(slog.NewTextHandler(&strings.Builder{}, nil))}
	f.cnb = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, f.authSeen = r.BasicAuth()
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		name := parts[len(parts)-1]
		// 版本详情：/<组>/pypi/-/packages/pypi/<包名>/-/tag/<版本>。应答里的值都是编的，记录里不应当出现它们。
		if len(parts) == 9 && parts[2] == "-" && parts[3] == "packages" && parts[6] == "-" && parts[7] == "tag" {
			f.versionDetailCalls++
			if f.versionDetailMissing {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write([]byte(`{"pypi": {"name": "VALUE-PKG", "version": "VALUE-VER", "created_at": "2001-01-01T00:00:00+08:00",
			  "tags": [{"name": "VALUE-TAG", "last_pusher": {"nickname": "VALUE-NICK", "push_at": "2001-01-02T00:00:00+08:00"}}],
			  "files": [{"name": "VALUE-FILE-1", "size": 12345678, "sha256": "VALUE-SHA", "created_at": "2001-01-03T00:00:00+08:00"},
			            {"name": "VALUE-FILE-2", "size": 1}]}}`))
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
	if !f.authSeen {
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
	// 没有令牌：与现在相同，每个仓库记一条错误，这次运行算失败。
	_, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{}, f.paths, RegistryOptions{}, f.log)
	if err == nil || !strings.Contains(err.Error(), "令牌") {
		t.Errorf("没有令牌时应当报错，得到 %v", err)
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
	// 要求不取文件列表页：库里已有的文件照旧计入。
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{SkipFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 0 || details.Files.Skipped != 0 || details.Counts.Units != 1 {
		t.Errorf("不取文件列表页时应当沿用已有的文件：%+v %+v", details.Files, details.Counts)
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
