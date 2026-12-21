package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// conan 这件事：在本机调用 conan 命令行列出 Conan 制品仓里的包，写 reg_packages 的映像。
// 做法与平台后端现在的 collector/registry_collector.py 相同（不取包详情）。

// runCommand 运行 conan 命令行。测试时换成不调用命令行的实现。
var runCommand commandRunner = defaultRunner

// snippet 取一段文字的开头，按字符而不是按字节截，免得切坏中文。
func snippet(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = append(r[:n], []rune("…")...)
	}
	return string(r)
}

// ParseConanListJSON 解析 `conan list '*' -f json` 的输出，返回每个包的名字与版本。
//
//	全量时：{"<远端>": {"zlib/1.2.13": {}, …}}
//	只列一个包时：{"zlib": {"versions": {"1.2.13": {}}}}
//
// 最外层不是对象时返回空的结果；根本不是 JSON 时返回错误（与现行代码相同）。
func ParseConanListJSON(stdout string) ([]NameVersion, error) {
	if !json.Valid([]byte(stdout)) {
		return nil, fmt.Errorf("conan 的输出不是 JSON")
	}
	if !strings.HasPrefix(strings.TrimSpace(stdout), "{") {
		return nil, nil
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &data); err != nil {
		return nil, fmt.Errorf("conan 的输出不是 JSON：%w", err)
	}
	var out []NameVersion
	// map 的遍历顺序是随机的，所以先按键排序，结果才是确定的。
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	wheel.SortStrings(keys)
	for _, key := range keys {
		var inner map[string]json.RawMessage
		if json.Unmarshal(data[key], &inner) != nil {
			continue
		}
		// Conan 2 在远程出错时（地址不对、没有登录）退出码仍是 0，只在 JSON 里写一个 error。
		// 这种情况要报错，不能当成「仓是空的」（2026-12-21 在测试机上试运行时发现）。
		var errMsg string
		if e, ok := inner["error"]; ok && json.Unmarshal(e, &errMsg) == nil && strings.TrimSpace(errMsg) != "" {
			return nil, fmt.Errorf("conan 报告远程出错：%s", snippet(errMsg, 300))
		}
		if versions, ok := inner["versions"]; ok {
			var vs map[string]json.RawMessage
			if json.Unmarshal(versions, &vs) != nil {
				continue
			}
			names := make([]string, 0, len(vs))
			for v := range vs {
				names = append(names, v)
			}
			wheel.SortStrings(names)
			for _, v := range names {
				out = append(out, NameVersion{Name: key, Version: v})
			}
			continue
		}
		refs := make([]string, 0, len(inner))
		for ref := range inner {
			refs = append(refs, ref)
		}
		wheel.SortStrings(refs)
		for _, ref := range refs {
			if i := strings.LastIndex(ref, "/"); i >= 0 {
				out = append(out, NameVersion{Name: ref[:i], Version: ref[i+1:]})
			}
		}
	}
	return out, nil
}

// ConanOptions 是 conan 这件事的选项。
type ConanOptions struct {
	Runner commandRunner // 省略时真的调用命令行
}

// RunConan 做一次 conan 这件事。列不到包时这次运行记成失败，不写任何东西。
// 设置里 platform.write 为真时，写完映像再把 reg_packages 写进平台的表。
func RunConan(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts ConanOptions, log *slog.Logger) (map[string]any, error) {
	report := map[string]any{"pulled": 0, "written": 0}
	err := WithRun(ctx, p, "conan", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		jerr := conanJob(ctx, cfg, sec, st, opts, report, log)
		if errors.Is(jerr, errConanNotRun) {
			// 配置目录的检查没有通过：映像与平台的表都不写。
			return Outcome{Result: report}, jerr
		}
		pres, perr := writePlatform(ctx, cfg, sec, st, conanTargets(), log)
		return Outcome{Result: report}, errors.Join(jerr, addPlatformResult(report, pres, perr))
	})
	return report, err
}

// errConanNotRun 表示 Conan 采集在列包以前就停下了：配置目录的检查没有通过，映像与平台的表都没有写。
var errConanNotRun = errors.New("Conan 采集没有运行")

// conanHomeProblem 检查 Conan 采集要用的配置目录。conan 从环境变量 CONAN_HOME 找它的配置目录（制品仓登记在那里）；
// 没有设置时它会在运行用户的主目录里新建一个，那里没有登记制品仓，采集必然失败，还会在主目录里留下文件
// （2026-12-21 在测试机上核对脚本漏传这个变量时发生过，架构会话第 22 条第二节第 2 点）。
// 所以 CONAN_HOME 没有设置、或指到的目录不存在时，这件事不运行。
func conanHomeProblem() error {
	home := strings.TrimSpace(os.Getenv("CONAN_HOME"))
	if home == "" {
		return errors.New("CONAN_HOME 没有设置：服务单元文件里设置了它，手工运行时要把它带在环境里")
	}
	if info, err := os.Stat(home); err != nil || !info.IsDir() {
		return fmt.Errorf("CONAN_HOME 指到的目录不存在（%s）", home)
	}
	return nil
}

// conanJob 用 conan 列出制品仓里的全部包，写进 reg_packages 的映像。
func conanJob(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store, opts ConanOptions,
	report map[string]any, log *slog.Logger) error {
	if err := conanHomeProblem(); err != nil {
		err = fmt.Errorf("%w：%w", errConanNotRun, err)
		log.Error("Conan 采集没有运行", "err", err)
		return err
	}
	packages, err := listConanPackages(opts.Runner, cfg.Conan.Binary, cfg.Conan.Remote)
	if err != nil {
		log.Error("用 conan 列包失败", "err", err)
		return err
	}
	report["pulled"] = len(packages)
	if len(packages) == 0 {
		log.Info("Conan 仓为空，无包可采集")
		return nil
	}
	written, err := writeConanImage(ctx, st, packages, store.UTC(time.Now()))
	if err != nil {
		return err
	}
	report["written"] = written
	log.Info("Conan 采集完成", "pulled", len(packages), "written", written)
	return nil
}

// listConanPackages 调 conan 列出制品仓里的全部包。
func listConanPackages(runner commandRunner, binary, remote string) ([]NameVersion, error) {
	if runner == nil {
		runner = runCommand
	}
	args := []string{binary, "list", "*", "-f", "json"}
	if remote != "" {
		args = append(args, "-r", remote)
	}
	res := runner(args, 600*time.Second)
	switch {
	case res.NotFound:
		return nil, fmt.Errorf("找不到命令 %s", binary)
	case res.TimedOut:
		return nil, fmt.Errorf("conan list 到了时间还没有结束")
	case res.ExitCode != 0:
		return nil, fmt.Errorf("conan list 没有成功（退出码 %d）：%s", res.ExitCode, snippet(res.Stderr, 200))
	}
	return ParseConanListJSON(res.Stdout)
}

// writeConanImage 把 Conan 仓里的包写进 reg_packages 的映像：分类按包名判断，许可、主页、依赖都写成空
// （现行代码就是这样）。conan 的命令行列不出说明：已有的行保留原来的说明（制品仓同步写进去的），
// 也保留拉取次数、网页地址、推送者与仓库地址。不删除任何行。
func writeConanImage(ctx context.Context, st *store.Store, packages []NameVersion, ts string) (int, error) {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, pkg := range packages {
		if _, err := tx.ExecContext(ctx, regPackagesInsertKeepDescription,
			pkg.Name, pkg.Version, cnb.Classify(pkg.Name, ""), nil, ts, ts,
			"", 0, "", "", ts); err != nil {
			return 0, fmt.Errorf("写入 %s %s: %w", pkg.Name, pkg.Version, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(packages), nil
}
