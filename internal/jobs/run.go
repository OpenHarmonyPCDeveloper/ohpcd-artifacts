package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// Paths 是组件在主机上用的几个目录。
type Paths struct {
	DataDir string // /var/lib/ohpcd-artifacts：库、锁、发布文件的留存副本
	RunDir  string // /run/ohpcd-artifacts：状态文件、控制套接字
}

// DBPath 是自己的库文件的位置。
func (p Paths) DBPath() string { return filepath.Join(p.DataDir, "artifacts.db") }

// LockDir 是放锁文件的目录。
func (p Paths) LockDir() string { return filepath.Join(p.DataDir, "lock") }

// StatusPath 是状态文件的位置。
func (p Paths) StatusPath() string { return filepath.Join(p.RunDir, "status.json") }

// Acquire 给一件事加锁：同一件事同一时间只跑一个。已有运行时返回 ErrAlreadyRunning。
func Acquire(p Paths, job string) (release func(), err error) { return acquire(p.LockDir(), job) }

// JobStatus 是状态文件里一件事的条目。
type JobStatus struct {
	LastStartedAt string `json:"last_started_at,omitempty"`
	LastEndedAt   string `json:"last_ended_at,omitempty"`
	LastResult    string `json:"last_result,omitempty"`  // ok | failed
	LastOutcome   string `json:"last_outcome,omitempty"` // 导出这件事另有结论：unchanged（数据没有变）| changed（有变化）
	LastRunID     string `json:"last_run_id,omitempty"`
	LastError     string `json:"last_error,omitempty"`
}

// WriteStatus 更新状态文件里一件事的条目：上次开始时间、上次结束时间、上次结果。
// 状态文件写不进去（例如目录不存在）时只记一条日志，不影响运行结果。
func WriteStatus(p Paths, job string, s JobStatus, log *slog.Logger) {
	path := p.StatusPath()
	all := map[string]JobStatus{}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &all)
	}
	all[job] = s
	out, err := json.MarshalIndent(map[string]any{"updated_at": store.UTC(time.Now()), "jobs": all}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Warn("状态文件的目录建不了，不写状态文件", "dir", filepath.Dir(path), "err", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o644); err != nil {
		log.Warn("状态文件写不了", "path", path, "err", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		log.Warn("状态文件换不了", "path", path, "err", err)
	}
}

// OpenStore 打开自己的库。
func OpenStore(p Paths) (*store.Store, error) { return store.Open(p.DBPath()) }

// ExitCode 把运行里出的错误换成进程的退出码：成功 0，出错 1，已有运行在进行 3。
func ExitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrAlreadyRunning):
		return 3
	default:
		return 1
	}
}

// Outcome 是一件事做完交回的东西。
type Outcome struct {
	Result  any               // 结果，形状与这件事现在在平台上的结果相同
	Details any               // 细节，只记在运行记录里
	Outputs map[string]string // 各项输出的指纹（名字到十六进制摘要）
	Inputs  map[string]string // 各项输入的指纹；要到运行过程中才算得出来的输入在这里交回
	Verdict string            // 结论。导出这件事填「数据没有变」或「有变化」，别的事不填
}

// WithRun 是每件事共同的流程：加锁、打开库、记一次运行、更新状态文件。
// fn 做这件事本身；它返回的错误不为空时，这次运行记成失败。
func WithRun(ctx context.Context, p Paths, job string, log *slog.Logger,
	fn func(ctx context.Context, st *store.Store) (Outcome, error)) error {
	release, err := Acquire(p, job)
	if err != nil {
		return err
	}
	defer release()

	st, err := OpenStore(p)
	if err != nil {
		return fmt.Errorf("打开自己的库: %w", err)
	}
	defer st.Close()

	status := JobStatus{LastResult: "failed"}
	defer func() { WriteStatus(p, job, status, log) }()

	run, err := st.StartRun(job, nil)
	if err != nil {
		return err
	}
	status.LastRunID, status.LastStartedAt = run.ID, store.UTC(run.StartedAt)
	out, err := fn(ctx, st)
	if out.Inputs != nil {
		_ = st.SetRunInputs(run, out.Inputs)
	}
	if err != nil {
		status.LastError = err.Error()
		_ = st.Finish(run, out.Outputs, out.Result, out.Details, err.Error())
		log.Error("运行出错", "job", job, "run_id", run.ID, "err", err)
		return err
	}
	status.LastResult = "ok"
	status.LastOutcome = out.Verdict
	status.LastEndedAt = store.UTC(time.Now())
	if out.Verdict != "" {
		_ = st.FinishExport(run, out.Verdict, out.Outputs, out.Result, out.Details, "")
	} else {
		_ = st.Finish(run, out.Outputs, out.Result, out.Details, "")
	}
	log.Info("运行完成", "job", job, "run_id", run.ID)
	return nil
}

// LoadConfig 读设置文件。
func LoadConfig(path string) (config.Config, error) { return config.Load(path) }
