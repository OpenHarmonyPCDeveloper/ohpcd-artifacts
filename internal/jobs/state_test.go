package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/release"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/state"
)

// state save 与 state restore：存下数据目录里的状态，取回到另一个数据目录；package 带上状态附件后核对通过。
func TestStateSaveRestoreAndPackageWithState(t *testing.T) {
	dir := t.TempDir()
	paths := Paths{DataDir: filepath.Join(dir, "data"), RunDir: filepath.Join(dir, "run")}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{
		`INSERT INTO runs(run_id, job, started_at, ended_at, status) VALUES ('r1', 'registry', '2026-12-23T00:00:00Z', '2026-12-23T00:10:00Z', 'ok')`,
		`INSERT INTO py_support(name, version, flag, first_seen, last_seen) VALUES ('numpy', '2.1.0', '是', '2026-12-22T01:00:00Z', '2026-12-23T01:00:00Z')`,
		`INSERT INTO npm_packages(name, version, type, is_platform_binary, first_seen, last_seen) VALUES ('@ohos-ports/lodash', '4.17.21', 'adapted', 1, '2026-12-22T01:00:00Z', '2026-12-23T01:00:00Z')`,
		`INSERT INTO py_packages(name, version, category, status, created_at, updated_at) VALUES ('numpy', '2.1.0', 'science', 'adapted', '2026-12-22T01:00:00Z', '2026-12-22T01:00:00Z')`,
		`INSERT INTO reg_packages(name, version, created_at, updated_at) VALUES ('zlib', '1.3.1', '2026-12-22T01:00:00Z', '2026-12-22T01:00:00Z')`,
	} {
		if _, err := st.DB().Exec(s); err != nil {
			t.Fatalf("写测试数据出错: %v", err)
		}
	}
	st.Close()
	log := testLogger()

	// 存状态。
	out := filepath.Join(dir, "state", state.Name)
	report, err := RunStateSave(config.Secrets{}, paths, StateSaveOptions{Out: out, Tag: "catalog-20261223-0930", RunID: "42"}, log)
	if err != nil {
		t.Fatal(err)
	}
	if report["schema_version"] != state.SchemaVersion() || report["tag"] != "catalog-20261223-0930" || report["run_id"] != "42" ||
		len(report["files"].([]map[string]any)) != 1 || report["total_bytes"].(int64) <= 0 {
		t.Errorf("存状态的结果不对：%v", report)
	}
	if report["files"].([]map[string]any)[0]["name"] != state.DBName {
		t.Errorf("状态包里应有库文件：%v", report["files"])
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("没有写出状态包：%v", err)
	}
	// 选项不全、数据目录里没有库。
	if _, err := RunStateSave(config.Secrets{}, paths, StateSaveOptions{}, log); err == nil {
		t.Error("没有给 --out 时应当出错")
	}
	if _, err := RunStateSave(config.Secrets{}, Paths{DataDir: filepath.Join(dir, "empty")}, StateSaveOptions{Out: out}, log); err == nil {
		t.Error("数据目录里没有库时应当出错")
	}
	// 凭据的值出现在数据目录的文件里时不存。
	secret := "sk-test-0123456789"
	if err := os.WriteFile(filepath.Join(paths.DataDir, "notes.txt"), []byte("token "+secret), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RunStateSave(config.Secrets{RegistryToken: secret}, paths, StateSaveOptions{Out: out}, log); err == nil ||
		!strings.Contains(err.Error(), "notes.txt") || strings.Contains(err.Error(), secret) {
		t.Errorf("凭据的值出现在文件里时应报错、写明文件、不写出凭据的值：%v", err)
	}
	os.Remove(filepath.Join(paths.DataDir, "notes.txt"))

	// info：读说明文件。
	info, err := RunStateInfo(out)
	if err != nil {
		t.Fatal(err)
	}
	if info["tag"] != "catalog-20261223-0930" || info["program_schema_version"] != state.SchemaVersion() {
		t.Errorf("info 的结果不对：%v", info)
	}

	// 取回到另一个数据目录。
	other := Paths{DataDir: filepath.Join(dir, "restored"), RunDir: filepath.Join(dir, "run2")}
	got, err := RunStateRestore(other, StateRestoreOptions{In: out, ExpectTag: "catalog-20261223-0930"}, log)
	if err != nil {
		t.Fatal(err)
	}
	if got["restored"] != true || got["cold_start"] != false {
		t.Errorf("取回的结果不对：%v", got)
	}
	if _, err := RunStateRestore(other, StateRestoreOptions{In: out}, log); err == nil {
		t.Error("数据目录里已经有东西时应当出错")
	}
	if _, err := RunStateRestore(Paths{DataDir: filepath.Join(dir, "restored-wrong-tag")}, StateRestoreOptions{In: out, ExpectTag: "catalog-20261223-1000"}, log); err == nil ||
		!strings.Contains(err.Error(), "不是要取的那一期") {
		t.Errorf("标签不同时应当出错：%v", err)
	}
	if _, err := RunStateRestore(Paths{DataDir: filepath.Join(dir, "restored-nofile")}, StateRestoreOptions{}, log); err == nil {
		t.Error("没有给 --in 时应当出错")
	}

	// package 带上状态附件：说明文件里有 state 一项，数据包核对通过，共 15 个文件。
	pkg := filepath.Join(dir, "package")
	report, err = RunPackage(context.Background(), config.Default(), config.Secrets{}, paths, PackageOptions{OutDir: pkg,
		Repository: "example-org/example-repo", Tag: "catalog-20261223-0930", ColdStart: false, StateFile: out}, log)
	if err != nil {
		t.Fatal(err)
	}
	if s := report["state"].(map[string]any); s["name"] != release.StateName || s["bytes"].(int) <= 0 {
		t.Errorf("package 的结果里应有状态附件：%v", report["state"])
	}
	r := release.Check(pkg, release.CheckOptions{Tag: "catalog-20261223-0930", Repository: "example-org/example-repo"})
	if !r.Passed() || len(r.Files) != 15 {
		t.Errorf("带状态附件的数据包核对应通过、共 15 个文件：%v %d", r.Problems, len(r.Files))
	}
	// 状态包坏了（截掉一半）时不生成数据包。
	broken := filepath.Join(dir, "broken-state")
	b, _ := os.ReadFile(out)
	if err := os.WriteFile(broken, b[:len(b)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RunPackage(context.Background(), config.Default(), config.Secrets{}, paths, PackageOptions{OutDir: filepath.Join(dir, "package2"),
		Repository: "example-org/example-repo", Tag: "catalog-20261223-0930", StateFile: broken}, log); err == nil {
		t.Error("状态包坏了时不应当生成数据包")
	}
}
