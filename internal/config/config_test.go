package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// 凭据都从环境变量读，GITHUB_API_TOKEN 也在里面：组件启动时把它登记进 redact，存状态时也按它检查状态文件里有没有出现令牌。
func TestSecretsFromEnvIncludesGitHubToken(t *testing.T) {
	t.Setenv("GITHUB_API_TOKEN", "test-gh-0123456789")
	t.Setenv("CNB_REGISTRY_TOKEN", "t-cnb")
	sec := SecretsFromEnv()
	if sec.GitHubToken != "test-gh-0123456789" || sec.RegistryToken != "t-cnb" {
		t.Error("没有从环境变量读到 GITHUB_API_TOKEN 与 CNB_REGISTRY_TOKEN")
	}
	listed := map[string]bool{}
	for _, kv := range sec.Credentials() {
		listed[kv[0]] = true
	}
	for _, name := range []string{"GITHUB_API_TOKEN", "CNB_REGISTRY_TOKEN", "CNB_REGISTRY_USER"} {
		if !listed[name] {
			t.Errorf("凭据的清单里应有 %s：%v", name, listed)
		}
	}
	for _, name := range []string{"CNB_PURGE_REGISTRIES", "DISCOVERY_FINGERPRINTS_PATH"} {
		if listed[name] {
			t.Errorf("不是凭据的 %s 不应在清单里：%v", name, listed)
		}
	}
}

// platform.tables：没有写时这件事涉及的表都写；写了时只写列出的表，表名不分大小写、去掉首尾空白、合并重复的、忽略空项。
func TestPlatformTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// 没有设置文件：都写，不是只写 Python 两张表的方式。
	cfg, err := Load(filepath.Join(t.TempDir(), "none.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Platform.Tables) != 0 || !cfg.Platform.Selected("reg_packages") || cfg.Platform.PythonTables() {
		t.Fatalf("没有写 platform.tables 时应当都写：%+v", cfg.Platform)
	}
	write("platform:\n  write: true\n")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Platform.Write || len(cfg.Platform.Tables) != 0 || !cfg.Platform.Selected("python_wheels") || cfg.Platform.PythonTables() {
		t.Fatalf("没有写 platform.tables 时应当都写：%+v", cfg.Platform)
	}
	// 只写 Python 两张表：顺序、大小写、空白、重复都不要紧。
	write("platform:\n  tables: [' Python_Wheels ', 'python_packages', 'python_packages', '', PYTHON_PACKAGES]\n")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"python_wheels", "python_packages"}; !reflect.DeepEqual(cfg.Platform.Tables, want) {
		t.Fatalf("platform.tables 应当整理成 %v，得到 %v", want, cfg.Platform.Tables)
	}
	if !cfg.Platform.PythonTables() || !cfg.Platform.Selected("python_packages") || !cfg.Platform.Selected("PYTHON_WHEELS") {
		t.Fatalf("两张表都应当被选上：%+v", cfg.Platform)
	}
	for _, other := range []string{"reg_packages", "python_support", "npm_packages", "python_wheels_extra"} {
		if cfg.Platform.Selected(other) {
			t.Errorf("platform.tables 里没有 %s，不应当选上", other)
		}
	}
	// 只选别的表：不是只写 Python 两张表的方式，python_wheels 没有被选上。
	write("platform:\n  tables: [python_support]\n")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Platform.PythonTables() || cfg.Platform.Selected("python_wheels") || cfg.Platform.Selected("python_packages") || !cfg.Platform.Selected("python_support") {
		t.Fatalf("只选 python_support 时不对：%+v", cfg.Platform)
	}
	// 不是约定的表：拒绝。
	write("platform:\n  tables: [python_packages, nope]\n")
	if _, err = Load(path); err == nil || !strings.Contains(err.Error(), "nope 不是约定的表") {
		t.Fatalf("不是约定的表应当报错：%v", err)
	}
	// 写了 python_wheels 时只能写这两张表：少了 python_packages、多了别的表都拒绝。
	for _, tables := range []string{"[python_wheels]", "[python_wheels, python_packages, reg_packages]"} {
		write("platform:\n  tables: " + tables + "\n")
		_, err = Load(path)
		if err == nil || !strings.Contains(err.Error(), "有 python_wheels 时只能写 python_wheels 与 python_packages 这两张表") {
			t.Fatalf("platform.tables 为 %s 时应当报错，得到 %v", tables, err)
		}
	}
	// 设置里选了的表，其余的项照常生效。
	write("platform:\n  write: true\n  tables: [python_packages, python_wheels]\nregistry:\n  page_size: 25\n")
	cfg, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Platform.Write || !cfg.Platform.PythonTables() || cfg.Registry.PageSize != 25 {
		t.Fatalf("其余的项应当照常读进来：%+v %+v", cfg.Platform, cfg.Registry)
	}
}
