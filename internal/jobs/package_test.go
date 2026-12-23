package jobs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/release"
)

// package：从组件自己的库生成数据包，写进目录，核对通过；registry 的输出决定允不允许删除。
func TestRunPackageProducesCheckableRelease(t *testing.T) {
	dir := t.TempDir()
	paths := Paths{DataDir: filepath.Join(dir, "data"), RunDir: filepath.Join(dir, "run")}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`INSERT INTO py_support(name, version, flag, first_seen, last_seen) VALUES ('numpy', '2.1.0', '是', '2026-12-22T01:00:00Z', '2026-12-23T01:00:00Z')`,
		`INSERT INTO npm_packages(name, version, type, is_platform_binary, first_seen, last_seen) VALUES ('@ohos-ports/lodash', '4.17.21', 'adapted', 1, '2026-12-22T01:00:00Z', '2026-12-23T01:00:00Z')`,
		`INSERT INTO py_packages(name, version, category, status, created_at, updated_at) VALUES ('numpy', '2.1.0', 'science', 'adapted', '2026-12-22T01:00:00Z', '2026-12-22T01:00:00Z')`,
		`INSERT INTO reg_packages(name, version, created_at, updated_at) VALUES ('zlib', '1.3.1', '2026-12-22T01:00:00Z', '2026-12-22T01:00:00Z')`,
		`INSERT INTO runs(run_id, job, started_at, ended_at, status) VALUES ('r1', 'registry', '2026-12-23T00:00:00Z', '2026-12-23T00:10:00Z', 'ok')`,
	} {
		if _, err := st.DB().Exec(s); err != nil {
			t.Fatalf("写测试数据出错: %v", err)
		}
	}
	st.Close()
	cfg := config.Default()
	log := testLogger()
	// 不给 registry 的输出：两张表都不允许删除。
	out1 := filepath.Join(dir, "out1")
	report, err := RunPackage(context.Background(), cfg, config.Secrets{}, paths, PackageOptions{OutDir: out1,
		Repository: "example-org/example-repo", Tag: "catalog-20261223-0930", ColdStart: true}, log)
	if err != nil {
		t.Fatal(err)
	}
	if report["tag"] != "catalog-20261223-0930" || report["cold_start"] != true || len(report["files"].([]map[string]any)) != 13 {
		t.Errorf("结果不对：%v", report)
	}
	if del := report["delete_allowed"].(map[string]bool); del["python_packages"] || del["reg_packages"] {
		t.Errorf("没有给 registry 的输出时不应当允许删除：%v", del)
	}
	r := release.Check(out1, release.CheckOptions{Tag: "catalog-20261223-0930", Repository: "example-org/example-repo"})
	if !r.Passed() {
		t.Errorf("生成的数据包核对不通过：%v", r.Problems)
	}
	// 目录里已经有文件时不覆盖。
	if _, err := RunPackage(context.Background(), cfg, config.Secrets{}, paths, PackageOptions{OutDir: out1,
		Repository: "example-org/example-repo"}, log); err == nil || !strings.Contains(err.Error(), "已经有文件") {
		t.Errorf("目录里已经有文件时应当出错，得到 %v", err)
	}

	// 给了这一次运行里 registry 的输出：默认的删除名单里有 pypi、pypi 同步成功，python_packages 允许删除。
	reportFile := filepath.Join(dir, "registry-report.json")
	stdout := `{"result":{"ok":true,"total_pulled":2,"total_written":2,"total_skipped":0,"total_purged":0,"registries":[` +
		`{"slug":"conan","type":"conan","pulled":1,"written":1,"purged":0,"error":null},` +
		`{"slug":"pypi","type":"pypi","pulled":1,"written":1,"purged":0,"error":null}]},"details":{},"elapsed_seconds":1.5}`
	if err := os.WriteFile(reportFile, []byte(stdout), 0o600); err != nil {
		t.Fatal(err)
	}
	out2 := filepath.Join(dir, "out2")
	report, err = RunPackage(context.Background(), cfg, config.Secrets{}, paths, PackageOptions{OutDir: out2,
		Repository: "example-org/example-repo", RegistryReport: reportFile}, log)
	if err != nil {
		t.Fatal(err)
	}
	if del := report["delete_allowed"].(map[string]bool); !del["python_packages"] || del["reg_packages"] {
		t.Errorf("python_packages 应当允许删除、reg_packages 不应当：%v", del)
	}
	if !strings.HasPrefix(report["tag"].(string), "catalog-2026") && !strings.HasPrefix(report["tag"].(string), "catalog-") {
		t.Errorf("不给标签时按生成的时刻取，得到 %q", report["tag"])
	}
	r = release.Check(out2, release.CheckOptions{Repository: "example-org/example-repo"})
	if !r.Passed() {
		t.Errorf("生成的数据包核对不通过：%v", r.Problems)
	}
	// 两期的附件相同（同一批数据），说明文件与校验文件不同。
	for _, name := range []string{"python_support.jsonl.gz", "python_wheels.jsonl.gz", "reg_packages.volatile.jsonl.gz"} {
		a, _ := os.ReadFile(filepath.Join(out1, "platform", name))
		b, _ := os.ReadFile(filepath.Join(out2, "platform", name))
		if string(a) == "" || string(a) != string(b) {
			t.Errorf("%s 两期应当相同", name)
		}
	}
	// 选项不全。
	for _, o := range []PackageOptions{{Repository: "a/b"}, {OutDir: filepath.Join(dir, "out3")}} {
		if _, err := RunPackage(context.Background(), cfg, config.Secrets{}, paths, o, log); err == nil {
			t.Errorf("%+v 不应当生成", o)
		}
	}
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
