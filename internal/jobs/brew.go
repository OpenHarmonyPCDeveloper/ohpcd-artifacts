package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// brew 这件事：更新 brew 配方仓库的检出，运行仓库里的脚本生成配方清单，再把官方配方清单的条数写进去。
// 不写数据库表。做法、失败时的处理照平台后端现在的 collector/brew_sync.py；有两处不同：
// 硬重置这一步失败也算更新失败，遇到锁（另一个程序正在改同一个检出）时等一会儿重试一次（架构会话第 24 条第二节）。

// BrewReport 是 brew 这件事的结果，键与平台后端现在的结果相同。
type BrewReport struct {
	Git       string `json:"git"`                  // 配方仓库的检出怎样了
	Manifest  string `json:"manifest"`             // 生成脚本的结果
	Errors    int    `json:"errors"`               // 生成脚本在标准错误里输出了几行
	CoreCount string `json:"core_count,omitempty"` // 官方配方清单的条数写进去没有
}

// BrewOptions 是 brew 这件事用的几个外部动作，测试时换成不访问本机与网络的实现。
type BrewOptions struct {
	Run      commandRunner                                           // 运行命令行；省略时真的运行
	FetchJWS func(url string, timeout time.Duration) ([]byte, error) // 取官方配方清单；省略时真的访问网络
	OutPath  string                                                  // 这次把清单写到哪里；由 RunBrew 按设置决定，空时用设置里的 out_path
	Wait     func(ctx context.Context, d time.Duration) error        // 更新配方仓库遇到锁以后等待；省略时真的等待，停止请求能打断它
}

// lockRetryWait 是取回或硬重置配方仓库的检出遇到锁（另一个程序正在改同一个检出）以后等待的时间。
// 等旧的一次运行结束，再把取回与硬重置做一遍；只重试一次。
const lockRetryWait = 30 * time.Second

// RunBrew 做一次 brew 这件事。
// 设置里 export.push 为假（并行运行期间）时组件不是发布者，清单不写设置里的 out_path（那是网关读的文件，
// 由旧的同步写着），写到数据目录里的 brew-manifest.json，留着比对（架构会话第 22 条第二节第 1 点）。
func RunBrew(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts BrewOptions, log *slog.Logger) (BrewReport, error) {
	if !cfg.Export.PushEnabled() {
		opts.OutPath = filepath.Join(p.DataDir, dataBrewManifestName)
	}
	var report BrewReport
	err := WithRun(ctx, p, "brew", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		var err error
		report, err = brew(ctx, cfg, opts, log)
		return Outcome{Result: report}, err
	})
	return report, err
}

func brew(ctx context.Context, cfg config.Config, opts BrewOptions, log *slog.Logger) (BrewReport, error) {
	run, fetch, wait := opts.Run, opts.FetchJWS, opts.Wait
	if run == nil {
		run = defaultRunner
	}
	if fetch == nil {
		fetch = fetchJWS
	}
	if wait == nil {
		wait = waitForLock
	}
	b := cfg.Brew
	if opts.OutPath != "" {
		b.OutPath = opts.OutPath
	}
	report := BrewReport{}

	// 1. 更新配方仓库的检出：第一次是克隆，之后是取回并硬重置到远端跟踪分支。
	//    取回与硬重置任何一步失败都算更新失败；报错是锁时等一会儿重试一次。
	git, err := updateBrewRepo(ctx, run, wait, b, log)
	if err != nil {
		// 网络抖动不致命：已有上一次的清单就沿用。
		log.Warn("brew 配方仓库更新失败，沿用旧的清单", "err", err)
		report.Git = "failed: " + err.Error()
		if pathExists(b.OutPath) {
			report.Manifest = "kept-old"
			return report, nil
		}
		return report, err
	}
	report.Git = git

	// 2. 运行生成脚本。退出码 0 或 2 都算成功；到时间没有结束算这件事失败。
	gen := run([]string{b.Python, filepath.Join(b.RepoDir, b.GenScript), "--out", b.OutPath}, 120*time.Second)
	out, errText := strings.TrimSpace(gen.Stdout), strings.TrimSpace(gen.Stderr)
	if gen.TimedOut {
		return report, errCommandTimeout
	}
	report.Manifest = out
	if report.Manifest == "" {
		report.Manifest = errText
	}
	if report.Manifest == "" {
		report.Manifest = fmt.Sprintf("exit=%d", gen.ExitCode)
	}
	if gen.ExitCode != 0 && gen.ExitCode != 2 {
		// 生成脚本缺席或失败：有上一次的清单就沿用。
		if pathExists(b.OutPath) {
			report.Manifest = fmt.Sprintf("kept-old (gen failed: %s)", snippet(errText, 120))
			log.Warn("生成配方清单失败，沿用旧的清单", "err", snippet(errText, 300))
			return report, nil
		}
		return report, fmt.Errorf("生成配方清单失败: %s", snippet(errText, 300))
	}
	report.Errors = 0
	if errText != "" {
		report.Errors = strings.Count(errText, "\n") + 1
	}

	// 3. 把官方配方清单的条数写进去；取不到时保留文件里原来的值。
	if pathExists(b.OutPath) {
		report.CoreCount = injectCoreCount(fetch, b, log)
	}
	log.Info("brew 配方同步完成", "git", report.Git, "manifest", report.Manifest, "core", report.CoreCount)
	return report, nil
}

// updateBrewRepo 镜像式更新配方仓库：对强推、改写历史都不敏感。返回状态描述。
// 取回或硬重置失败时返回错误（不接着在更新以前的文件上生成清单）；报错是锁——另一个程序
// （接管前一天还在运行的旧采集程序）正在改同一个检出——时等一会儿再取回、硬重置一次。
func updateBrewRepo(ctx context.Context, run commandRunner, wait func(context.Context, time.Duration) error, b config.Brew, log *slog.Logger) (string, error) {
	if !pathExists(filepath.Join(b.RepoDir, ".git")) {
		res := run([]string{"git", "clone", "--quiet", b.RepoURL, b.RepoDir}, 300*time.Second)
		if res.ExitCode != 0 {
			return "", fmt.Errorf("clone 失败（%s）: %s", commandFailure(res), snippet(res.Stderr, 300))
		}
		return "cloned", nil
	}
	before := brewHead(run, b)
	git, err := fetchAndResetBrew(run, b, before)
	if err != nil && isGitLockError(err.Error()) {
		log.Warn("brew 配方仓库的检出正被别的程序更新，稍后重试", "err", err, "wait", lockRetryWait.String())
		if werr := wait(ctx, lockRetryWait); werr != nil {
			return "", werr
		}
		git, err = fetchAndResetBrew(run, b, before)
	}
	return git, err
}

// fetchAndResetBrew 取回远端，再硬重置到当前分支的远端跟踪分支。before 是这次更新以前的提交。
func fetchAndResetBrew(run commandRunner, b config.Brew, before string) (string, error) {
	res := run([]string{"git", "-C", b.RepoDir, "fetch", "--quiet", "origin"}, 120*time.Second)
	if res.ExitCode != 0 {
		return "", fmt.Errorf("fetch 失败（%s）: %s", commandFailure(res), snippet(res.Stderr, 300))
	}
	res = run([]string{"git", "-C", b.RepoDir, "reset", "--quiet", "--hard", "@{upstream}"}, 120*time.Second)
	if res.ExitCode != 0 {
		return "", fmt.Errorf("reset 失败（%s）: %s", commandFailure(res), snippet(res.Stderr, 300))
	}
	after := brewHead(run, b)
	if before == after {
		return "up-to-date", nil
	}
	return fmt.Sprintf("updated %s -> %s", before, after), nil
}

func brewHead(run commandRunner, b config.Brew) string {
	return strings.TrimSpace(run([]string{"git", "-C", b.RepoDir, "rev-parse", "--short", "HEAD"}, 120*time.Second).Stdout)
}

// isGitLockError 判断 git 的报错是不是「锁已经存在」：git 改索引或引用以前先建锁文件，
// 另一个程序正在改时建不了（2026-12-21 用 git 2.46 核实过的两种报错：
// "cannot lock ref 'refs/remotes/origin/main': Unable to create '…/main.lock': File exists."、
// "Unable to create '…/index.lock': File exists."）。
func isGitLockError(msg string) bool {
	return strings.Contains(msg, "cannot lock ref") ||
		(strings.Contains(msg, "lock") && strings.Contains(msg, "File exists"))
}

// waitForLock 等待 d；等待期间收到停止请求（ctx 结束）就不再等。
func waitForLock(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// fetchJWS 取官方配方清单（约 12 MB）。只返回成功时的内容。
func fetchJWS(url string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ohpcd-brew-sync")
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512<<20))
}

// countCoreFormulas 数官方配方清单里有多少个配方。清单是 {payload: "<JSON 字符串>", signatures: […]}，
// payload 是明文的 JSON 数组。
func countCoreFormulas(raw []byte) (int, error) {
	var jws struct {
		Payload string `json:"payload"`
	}
	if err := json.Unmarshal(raw, &jws); err != nil {
		return 0, err
	}
	var formulas []json.RawMessage
	if err := json.Unmarshal([]byte(jws.Payload), &formulas); err != nil {
		return 0, err
	}
	return len(formulas), nil
}

// injectCoreCount 把 core_formula_count 写进配方清单，返回状态描述。
// 写回时键的顺序与写法保持原样，新键加在末尾。取不到官方清单时保留原来的值。
func injectCoreCount(fetch func(string, time.Duration) ([]byte, error), b config.Brew, log *slog.Logger) string {
	raw, fetchErr := fetch(b.CoreJWSURL, time.Duration(b.TimeoutSecs)*time.Second)
	count := 0
	if fetchErr == nil {
		count, fetchErr = countCoreFormulas(raw)
	}
	if fetchErr != nil {
		log.Warn("官方配方清单取不到或读不了，保留原来的条数", "err", fetchErr)
	}
	data, err := os.ReadFile(b.OutPath)
	if err != nil {
		return fmt.Sprintf("manifest-read-failed: %v", err)
	}
	obj, err := jsonorder.Parse(data)
	if err != nil {
		return fmt.Sprintf("manifest-read-failed: %v", err)
	}
	if fetchErr != nil {
		if old, ok := obj.Get("core_formula_count"); ok && old != nil {
			return fmt.Sprintf("kept-old (%v)", old)
		}
		return "skipped (no old value)"
	}
	obj.Set("core_formula_count", count)
	tmp := strings.TrimSuffix(b.OutPath, filepath.Ext(b.OutPath)) + ".tmp"
	if err := os.WriteFile(tmp, jsonorder.EncodeIndent(obj), 0o644); err != nil {
		return fmt.Sprintf("manifest-write-failed: %v", err)
	}
	if err := os.Rename(tmp, b.OutPath); err != nil {
		os.Remove(tmp)
		return fmt.Sprintf("manifest-write-failed: %v", err)
	}
	return fmt.Sprintf("updated %d", count)
}
