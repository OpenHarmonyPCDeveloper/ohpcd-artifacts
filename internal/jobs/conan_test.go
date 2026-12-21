package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/redact"
)

func TestParseConanListJSON(t *testing.T) {
	got, err := ParseConanListJSON(`{"ohpcd": {"zlib/1.2.13": {}, "boost/1.83.0": {}, "bad": {}, "nolib/1.0": null}, "note": "text"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := []NameVersion{{"boost", "1.83.0"}, {"nolib", "1.0"}, {"zlib", "1.2.13"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("全量的输出：得到 %v，要是 %v", got, want)
	}
	got, err = ParseConanListJSON(`{"zlib": {"versions": {"1.2.13": {}, "1.3": {}}}, "e": {"versions": null}}`)
	if err != nil {
		t.Fatal(err)
	}
	want = []NameVersion{{"zlib", "1.2.13"}, {"zlib", "1.3"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("单个包的输出：得到 %v，要是 %v", got, want)
	}
	for _, empty := range []string{`[1]`, `null`} {
		if got, err := ParseConanListJSON(empty); err != nil || got != nil {
			t.Errorf("%q：得到 %v、%v，要是空的结果", empty, got, err)
		}
	}
	// 空输出、不是 JSON 的输出都算错（现行代码遇到这种情况会直接出错）。
	for _, bad := range []string{`not json`, `{"a":}`, ``} {
		if _, err := ParseConanListJSON(bad); err == nil {
			t.Errorf("%q 应该读不出来", bad)
		}
	}
	// Conan 2 在远程出错时退出码仍是 0，只在 JSON 里写一个 error：要报错，不能当成仓是空的。
	remoteErr := `{"ohpcd": {"error": "Remote https://example.invalid/x doesn't seem like a valid Conan remote. [Remote: ohpcd]"}}`
	if got, err := ParseConanListJSON(remoteErr); err == nil || !strings.Contains(err.Error(), "valid Conan remote") || got != nil {
		t.Errorf("远程出错时应当报错：得到 %v、%v", got, err)
	}
}

func TestRunConan(t *testing.T) {
	t.Setenv("CONAN_HOME", t.TempDir())
	paths := Paths{DataDir: filepath.Join(t.TempDir(), "data"), RunDir: filepath.Join(t.TempDir(), "run")}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{}
	cfg.Conan.Binary, cfg.Conan.Remote = "conan", "ohpcd"

	// 先在映像里放一行：拉取次数、网页地址是平台自己填的，说明是制品仓同步写进去的，同步后都要留着。
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB().Exec(`INSERT INTO reg_packages (name, version, category, description, pull_count, web_url, pusher, created_at, updated_at)
	    VALUES ('zlib', '1.2.13', 'old', '制品仓同步写进去的说明', 42, 'https://example.test/zlib', 'someone', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}

	var gotArgs []string
	var gotTimeout time.Duration
	runner := func(args []string, timeout time.Duration) commandResult {
		gotArgs, gotTimeout = args, timeout
		return commandResult{Stdout: `{"ohpcd": {"zlib/1.2.13": {}, "zlib/1.3": {}, "openssl/3.2.1": {}}}`}
	}
	report, err := RunConan(context.Background(), cfg, config.Secrets{}, paths, ConanOptions{Runner: runner}, log)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"conan", "list", "*", "-f", "json", "-r", "ohpcd"}; !reflect.DeepEqual(gotArgs, want) {
		t.Errorf("命令行参数：得到 %v，要是 %v", gotArgs, want)
	}
	if gotTimeout != 10*time.Minute {
		t.Errorf("超时：得到 %v", gotTimeout)
	}
	if !reflect.DeepEqual(report, map[string]any{"pulled": 3, "written": 3}) {
		t.Errorf("结果：%v", report)
	}

	st, err = OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rows, err := st.DB().Query(`SELECT name, version, category, license, homepage, description, deps, pull_count, web_url, pusher, registry_address
	    FROM reg_packages ORDER BY name, version`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name, version, category, deps string
		var license, homepage, description, registry sql.NullString
		var pull int
		var web, pusher sql.NullString
		if err := rows.Scan(&name, &version, &category, &license, &homepage, &description, &deps, &pull, &web, &pusher, &registry); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s 分类=%s 许可=%v 主页=%v 描述=%v 依赖=%s 拉取=%d 网页=%s 推送者=%s 仓库=%v",
			name, version, category, license.Valid, homepage.Valid, description.Valid, deps, pull, web.String, pusher.String, registry.Valid))
	}
	// 已有的一行（zlib 1.2.13）：分类跟着同步更新，说明、拉取次数、网页地址、推送者留着（conan 取不到说明）。
	want := []string{
		fmt.Sprintf("openssl 3.2.1 分类=%s 许可=false 主页=false 描述=false 依赖=[] 拉取=0 网页= 推送者= 仓库=false", cnb.Classify("openssl", "")),
		fmt.Sprintf("zlib 1.2.13 分类=%s 许可=false 主页=false 描述=true 依赖=[] 拉取=42 网页=https://example.test/zlib 推送者=someone 仓库=false", cnb.Classify("zlib", "")),
		fmt.Sprintf("zlib 1.3 分类=%s 许可=false 主页=false 描述=false 依赖=[] 拉取=0 网页= 推送者= 仓库=false", cnb.Classify("zlib", "")),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("映像里的行：\n得到：\n%s\n要是：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// 列不到包：这次运行记成失败，映像不变。
	for _, tc := range []struct {
		name string
		res  commandResult
		want string
	}{
		{"退出码不是 0", commandResult{ExitCode: 1, Stderr: "ERROR: 远端不可用"}, "退出码 1"},
		{"到时间没有结束", commandResult{ExitCode: -1, TimedOut: true}, "到了时间"},
		{"找不到命令", commandResult{ExitCode: -1, NotFound: true}, "找不到命令 conan"},
		{"输出不是 JSON", commandResult{Stdout: "Conan 2 not found"}, "不是 JSON"},
		{"远程出错（退出码仍是 0，JSON 里写 error）", commandResult{Stdout: `{"ohpcd": {"error": "Remote doesn't seem like a valid Conan remote. [Remote: ohpcd]"}}`}, "远程出错"},
	} {
		runner := func([]string, time.Duration) commandResult { return tc.res }
		report, err := RunConan(context.Background(), cfg, config.Secrets{}, paths, ConanOptions{Runner: runner}, log)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s：得到错误 %v，要包含「%s」", tc.name, err, tc.want)
		}
		if report["pulled"] != 0 || report["written"] != 0 {
			t.Errorf("%s：结果 %v", tc.name, report)
		}
	}
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM reg_packages`).Scan(&n); err != nil || n != 3 {
		t.Errorf("失败之后映像里的行数：%d、%v，要是 3", n, err)
	}
}

// 远程的原话里带着令牌时（架构会话第 18 条第五节）：日志、状态文件与运行记录里写出来的是占位符。
func TestConanRemoteErrorIsRedacted(t *testing.T) {
	const token = "tok-0123456789abcdef"
	redact.Reset()
	t.Cleanup(redact.Reset)
	redact.Register("CNB_REGISTRY_TOKEN", token)
	t.Setenv("CONAN_HOME", t.TempDir())

	paths := Paths{DataDir: filepath.Join(t.TempDir(), "data"), RunDir: filepath.Join(t.TempDir(), "run")}
	var buf bytes.Buffer
	log := slog.New(&redact.Handler{Inner: slog.NewTextHandler(&buf, nil)})
	cfg := config.Config{}
	cfg.Conan.Binary, cfg.Conan.Remote = "conan", "ohpcd"
	remote := "ERROR: Remote 'ohpcd' rejected the request: token " + token + " is not valid\n"
	_, err := RunConan(context.Background(), cfg, config.Secrets{}, paths, ConanOptions{Runner: func([]string, time.Duration) commandResult {
		return commandResult{ExitCode: 1, Stderr: remote}
	}}, log)
	if err == nil {
		t.Fatal("conan 出错时应当报错")
	}
	doc, err := ReadStatus(paths)
	if err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var recorded string
	if err := st.DB().QueryRow(`SELECT error FROM runs WHERE job = 'conan'`).Scan(&recorded); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"日志": buf.String(), "状态文件": doc.Jobs["conan"].LastError, "运行记录": recorded} {
		if strings.Contains(text, token) {
			t.Errorf("%s里还有令牌：%s", name, text)
		}
		if !strings.Contains(text, "[已遮盖:CNB_REGISTRY_TOKEN]") {
			t.Errorf("%s里没有占位符：%s", name, text)
		}
	}
}

// unsetenv 拿掉一个环境变量，测试结束时恢复原值。
func unsetenv(t *testing.T, key string) {
	t.Helper()
	old, had := os.LookupEnv(key)
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if had {
			os.Setenv(key, old)
		}
	})
}

// 运行 Conan 采集以前先检查配置目录（架构会话第 22 条第二节第 2 点）：CONAN_HOME 没有设置、或指到的目录不存在时，
// 不调用 conan，映像与平台的表都不写，这次运行记成失败并写明原因。
func TestRunConanChecksConanHome(t *testing.T) {
	paths := Paths{DataDir: filepath.Join(t.TempDir(), "data"), RunDir: filepath.Join(t.TempDir(), "run")}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{}
	cfg.Conan.Binary, cfg.Conan.Remote = "conan", "ohpcd"
	// 设置里 platform.write 为真而没有连接串：写平台的表那一步一旦被走到，错误里就会多出「写不了平台的表」。
	cfg.Platform.Write = true

	called := 0
	runner := func([]string, time.Duration) commandResult {
		called++
		return commandResult{Stdout: `{"ohpcd": {"zlib/1.2.13": {}}}`}
	}
	missing := filepath.Join(t.TempDir(), "missing")
	for _, tc := range []struct {
		name, home, want string
		unset            bool
	}{
		{"没有设置", "", "CONAN_HOME 没有设置", true},
		{"只写着空白", "  ", "CONAN_HOME 没有设置", false},
		{"目录不存在", missing, "CONAN_HOME 指到的目录不存在（" + missing + "）", false},
	} {
		if tc.unset {
			unsetenv(t, "CONAN_HOME")
		} else {
			t.Setenv("CONAN_HOME", tc.home)
		}
		report, err := RunConan(context.Background(), cfg, config.Secrets{}, paths, ConanOptions{Runner: runner}, log)
		if !errors.Is(err, errConanNotRun) {
			t.Errorf("%s：得到错误 %v，要带着「Conan 采集没有运行」", tc.name, err)
		}
		if err == nil || !strings.HasPrefix(err.Error(), "Conan 采集没有运行：") || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s：错误里要写明「%s」，得到 %v", tc.name, tc.want, err)
		}
		if strings.Contains(err.Error(), "写不了平台的表") {
			t.Errorf("%s：配置目录的检查没有通过，却走到了写平台的表那一步：%v", tc.name, err)
		}
		if !reflect.DeepEqual(report, map[string]any{"pulled": 0, "written": 0}) {
			t.Errorf("%s：结果 %v", tc.name, report)
		}
		doc, err := ReadStatus(paths)
		if err != nil {
			t.Fatal(err)
		}
		if st := doc.Jobs["conan"]; st.LastResult != ResultFailed || !strings.Contains(st.LastError, tc.want) {
			t.Errorf("%s：状态文件里应当记成失败并写明原因，得到 %+v", tc.name, st)
		}
	}
	if called != 0 {
		t.Errorf("配置目录的检查没有通过，conan 却被调用了 %d 次", called)
	}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var n int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM reg_packages`).Scan(&n); err != nil || n != 0 {
		t.Errorf("映像里的行数：%d、%v，要是 0", n, err)
	}

	// 配置目录在：照常运行。
	cfg.Platform.Write = false
	t.Setenv("CONAN_HOME", t.TempDir())
	if report, err := RunConan(context.Background(), cfg, config.Secrets{}, paths, ConanOptions{Runner: runner}, log); err != nil {
		t.Errorf("配置目录在时应当照常列包，得到 %v", err)
	} else if report["pulled"] != 1 {
		t.Errorf("结果 %v", report)
	}
}
