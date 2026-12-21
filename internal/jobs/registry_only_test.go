package jobs

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// countRows 数组件的库里符合条件的行为数。
func countRows(t *testing.T, st *store.Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func entriesOf(report map[string]any) []map[string]any {
	return report["registries"].([]map[string]any)
}

func TestRunRegistryOnlyOnePackage(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") +
		anchor("numpy-1.26.4-cp312-cp312-ohos_aarch64.whl", "b1") + "</body></html>"
	f.pages["charset-normalizer"] = "<html><body>" + anchor("charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "e1") + "</body></html>"
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatalf("第一次运行出错：%v", err)
	}

	// 1. 只采集 numpy：它在制品仓里多了一个版本。别的包不动，没有删除任何行，文件列表页只取了 numpy。
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4", "2.3.0"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	f.pages["numpy"] += anchor("numpy-2.3.0-cp312-cp312-ohos_aarch64.whl", "a5")
	report, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: []string{"pypi/numpy"}}, f.log)
	if err != nil {
		t.Fatalf("只采集一个包时出错：%v", err)
	}
	regs := entriesOf(report)
	if len(regs) != 1 || regs[0]["slug"] != "pypi/numpy" || regs[0]["type"] != "pypi" || regs[0]["pulled"] != 1 || regs[0]["written"] != 3 || regs[0]["purged"] != 0 {
		t.Fatalf("只采集一个包的结果不对：%v", regs)
	}
	if err, _ := regs[0]["error"].(string); err != "" {
		t.Fatalf("不应当有错误：%v", regs[0])
	}
	if report["ok"] != true || report["total_written"] != 3 || details.Files.Checked != 1 || details.Files.Failed != 0 {
		t.Fatalf("汇总或文件列表页的统计不对：%v %+v", report, details.Files)
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n := countRows(t, st, `SELECT COUNT(*) FROM py_packages WHERE name = 'numpy'`); n != 3 {
		t.Fatalf("numpy 应当有 3 行：%d", n)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM py_packages WHERE name = 'charset-normalizer'`); n != 2 {
		t.Fatalf("charset-normalizer 的 2 行不应当动：%d", n)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM registry_versions v JOIN registry_packages p ON p.id = v.package_id WHERE p.name = 'numpy' AND p.registry = 'pypi'`); n != 3 {
		t.Fatalf("numpy 的版本标签应当有 3 个：%d", n)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM registry_files`); n != 4 {
		t.Fatalf("文件清单应当是 numpy 3 个、charset-normalizer 1 个：%d", n)
	}
	// 再运行一次，标签没有变：不重新取文件列表页。
	report, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: []string{"pypi/numpy"}}, f.log)
	if err != nil || details.Files.Checked != 0 || details.Files.Skipped != 1 {
		t.Fatalf("标签没有变时不应当重新取文件列表页：%v %+v", err, details.Files)
	}
	if report["total_written"] != 3 {
		t.Fatalf("结果不对：%v", report)
	}

	// 2. 制品仓里没有这个包：运行照常成功，这一项写明，别的行不变。
	f.missing["nope"] = true
	report, _, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: []string{"pypi/nope"}}, f.log)
	if err != nil {
		t.Fatalf("制品仓里没有这个包时运行不应当出错：%v", err)
	}
	regs = entriesOf(report)
	if len(regs) != 1 || regs[0]["slug"] != "pypi/nope" || regs[0]["pulled"] != 0 || regs[0]["error"] != "制品仓里没有这个包" {
		t.Fatalf("制品仓里没有这个包时的结果不对：%v", regs)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM py_packages`); n != 5 {
		t.Fatalf("行数不应当变：%d", n)
	}

	// 3. 不认识的仓库、写法不对、包太多：报错，什么都不做。
	for _, only := range [][]string{{"docker/numpy"}, {"pypi/"}, {"pypi/a/b"}, {"docker"}} {
		if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: only}, f.log); err == nil {
			t.Errorf("only 为 %v 时应当报错", only)
		}
	}
	var many []string
	for i := range MaxPackageItems + 1 {
		many = append(many, fmt.Sprintf("pypi/p%d", i))
	}
	if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: many}, f.log); err == nil || !strings.Contains(err.Error(), "500") {
		t.Errorf("包多于 %d 个时应当报错，得到 %v", MaxPackageItems, err)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM py_packages`); n != 5 {
		t.Fatalf("报错的运行不应当改动数据：%d", n)
	}

	// 4. 包从制品仓的列表里不见了：只采集别的包时不删除它的行。
	f.pypiList = []map[string]any{pkg("charset-normalizer", "3.4.9", "3.4.7")}
	if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: []string{"pypi/charset-normalizer"}}, f.log); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM py_packages WHERE name = 'numpy'`); n != 3 {
		t.Fatalf("只采集一个包时不应当删除别的包：%d", n)
	}

	// 5. 仓库与包可以混在一起给：仓库按定时运行的方式同步。
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6"), pkg("charset-normalizer", "3.4.9")}
	report, _, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{Only: []string{"pypi", "pypi/numpy", "pypi/numpy"}}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if regs = entriesOf(report); len(regs) != 2 || regs[0]["slug"] != "pypi" || regs[1]["slug"] != "pypi/numpy" {
		t.Fatalf("仓库与包混在一起给的结果不对：%v", regs)
	}
}
