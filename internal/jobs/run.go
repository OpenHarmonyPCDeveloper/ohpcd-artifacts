package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/redact"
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

// SocketPath 是控制套接字的位置（第 6.3.2 节）。
func (p Paths) SocketPath() string { return filepath.Join(p.RunDir, "control.sock") }

// 状态文件（设计第 5.3 节）：平台只读这个文件来显示各件事最近一次运行的情况，不调用组件的控制接口。
const (
	StatusSchemaVersion = 1         // 状态文件的版本；平台读到不认识的版本时按未知处理
	ResultRunning       = "running" // 运行中
	ResultOK            = "ok"      // 成功结束
	ResultFailed        = "failed"  // 出错结束
	maxStatusError      = 500       // last_error 最多写多少个字符（按字符数，不按字节）
)

// jobOrder 是状态文件里各件事的顺序。
var jobOrder = []string{"support", "registry", "conan", "brew", "export"}

// JobStatus 是状态文件里一件事的条目：最近一次运行的情况。
type JobStatus struct {
	LastRunID           string `json:"last_run_id"`                     // 运行编号
	LastStartedAt       string `json:"last_started_at"`                 // 开始时间，世界时，RFC 3339，精确到秒
	LastResult          string `json:"last_result"`                     // running | ok | failed
	LastEndedAt         string `json:"last_ended_at,omitempty"`         // 结束时间；运行中还没有
	LastDurationSeconds int    `json:"last_duration_seconds,omitempty"` // 用时（秒）
	LastError           string `json:"last_error,omitempty"`            // 错误摘要，最多 500 个字符
	LastOutcome         string `json:"last_outcome,omitempty"`          // 导出这件事另有结论：unchanged（数据没有变）| changed（有变化）
}

// StatusDoc 是状态文件的完整内容。
type StatusDoc struct {
	SchemaVersion int                  `json:"schema_version"`
	UpdatedAt     string               `json:"updated_at"` // 文件的更新时间
	Jobs          map[string]JobStatus `json:"jobs"`
}

// ReadStatus 读状态文件。文件不存在或读不懂时返回错误，调用方按「未知」处理。
func ReadStatus(p Paths) (StatusDoc, error) {
	var doc StatusDoc
	data, err := os.ReadFile(p.StatusPath())
	if err != nil {
		return doc, err
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return doc, fmt.Errorf("状态文件读不懂: %w", err)
	}
	if doc.Jobs == nil {
		doc.Jobs = map[string]JobStatus{}
	}
	return doc, nil
}

// WriteStatus 更新状态文件里一件事的条目，别的事的条目原样保留。
// 目录的权限 0750、文件的权限 0640；先写同目录下的临时文件，再改名。
// 状态文件写不进去（例如目录不存在）时只记一条日志，不影响运行结果。
func WriteStatus(p Paths, job string, s JobStatus, log *slog.Logger) {
	path := p.StatusPath()
	all := map[string]JobStatus{}
	if doc, err := ReadStatus(p); err == nil {
		all = doc.Jobs
	}
	all[job] = s
	jobs := jsonorder.New()
	for _, name := range jobOrder {
		if st, ok := all[name]; ok {
			jobs.Set(name, jobObject(st))
			delete(all, name)
		}
	}
	others := make([]string, 0, len(all))
	for name := range all {
		others = append(others, name)
	}
	sort.Strings(others)
	for _, name := range others {
		jobs.Set(name, jobObject(all[name]))
	}
	doc := jsonorder.New()
	doc.Set("schema_version", StatusSchemaVersion)
	doc.Set("updated_at", store.UTC(time.Now()))
	doc.Set("jobs", jobs)
	out := append(jsonorder.EncodeIndent(doc), '\n')

	warn := func(step string, err error) { log.Warn("状态文件"+step, "path", path, "err", err) }
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		warn("的目录建不了，不写状态文件", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, out, 0o640); err != nil {
		warn("写不了", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		warn("换不了", err)
		return
	}
	// 已经有的文件改名后权限不变，所以再设一次。
	_ = os.Chmod(path, 0o640)
}

// jobObject 把一件事的条目写成保持顺序的对象：键的顺序见 JobStatus。
func jobObject(s JobStatus) *jsonorder.Object {
	o := jsonorder.New()
	o.Set("last_run_id", s.LastRunID)
	o.Set("last_started_at", s.LastStartedAt)
	o.Set("last_result", s.LastResult)
	if s.LastEndedAt != "" {
		o.Set("last_ended_at", s.LastEndedAt)
		o.Set("last_duration_seconds", s.LastDurationSeconds)
	}
	if s.LastError != "" {
		o.Set("last_error", redact.String(s.LastError))
	}
	if s.LastOutcome != "" {
		o.Set("last_outcome", s.LastOutcome)
	}
	return o
}

// truncateRunes 把一段文字截到最多 n 个字符，末尾加上省略号。
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Acquire 给一件事加锁：同一件事同一时间只跑一个。已有运行时返回 ErrAlreadyRunning。
func Acquire(p Paths, job string) (release func(), err error) { return acquire(p.LockDir(), job) }

// OpenStore 打开自己的库。
func OpenStore(p Paths) (*store.Store, error) { return store.Open(p.DBPath()) }

// ExitCode 把运行里出的错误换成进程的退出码：成功 0，出错 1，已有运行在进行 3，制品仓的认证失败 4。
// 流水线看到 4 时知道制品仓的清单这一步是因为令牌停下的，其余的步骤照常运行，这一期不建 Release。
func ExitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrAlreadyRunning):
		return 3
	case errors.Is(err, ErrRegistryAuth):
		return 4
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
// 运行是因为 ctx 结束才停下来的（控制接口所在的进程要退出）时，这次运行记成中断。
func WithRun(ctx context.Context, p Paths, job string, log *slog.Logger,
	fn func(ctx context.Context, st *store.Store) (Outcome, error)) error {
	return withRun(ctx, p, job, log, nil, fn)
}

// withRun 同 WithRun，另外在记下运行的开始以后调用 onStart 一次（可以是空的）。
// 控制接口靠它拿到运行编号，才能在运行还没有结束时先回答调用方。
func withRun(ctx context.Context, p Paths, job string, log *slog.Logger, onStart func(run *store.Run),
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

	// 上一次运行没有写结束时间（进程被杀掉、机器断电）：按中断记录。
	if n, err := st.InterruptStale(job); err != nil {
		log.Warn("把没有结束的运行记成中断时出错", "job", job, "err", err)
	} else if n > 0 {
		log.Warn("有运行没有写结束时间，按中断记录", "job", job, "count", n)
	}

	run, err := st.StartRun(job, nil)
	if err != nil {
		return err
	}
	// 开始时写一次（运行中），结束时再写一次：成功、失败都写结束时间与用时。
	status := JobStatus{LastRunID: run.ID, LastStartedAt: store.UTC(run.StartedAt), LastResult: ResultRunning}
	WriteStatus(p, job, status, log)
	if onStart != nil {
		onStart(run)
	}
	defer func() {
		ended := time.Now()
		status.LastEndedAt = store.UTC(ended)
		status.LastDurationSeconds = int(ended.Sub(run.StartedAt).Seconds())
		if status.LastResult == ResultRunning {
			// 没有走到成功或失败那一步（例如运行中途退出）：按失败记录。
			status.LastResult, status.LastError = ResultFailed, "运行没有走到结束那一步"
		}
		status.LastError = truncateRunes(status.LastError, maxStatusError)
		WriteStatus(p, job, status, log)
	}()
	out, err := fn(ctx, st)
	if out.Inputs != nil {
		_ = st.SetRunInputs(run, out.Inputs)
	}
	// 运行记录与状态文件里的文字先把凭据的值换成占位符（见 internal/redact）。
	result, details := redactedJSON(out.Result), redactedJSON(out.Details)
	if ctx.Err() != nil {
		// ctx 已经结束：运行是被打断的。不管这件事有没有报错，都按中断记录；
		// 已经做完的那一部分留在库里，这一次的结果不作数。
		status.LastResult, status.LastError = ResultFailed, redact.String("运行被中断: "+ctx.Err().Error())
		_ = st.Interrupt(run, status.LastError)
		log.Warn("运行被中断", "job", job, "run_id", run.ID)
		return ctx.Err()
	}
	if err != nil {
		status.LastResult, status.LastError = ResultFailed, redact.String(err.Error())
		_ = st.Finish(run, out.Outputs, result, details, status.LastError)
		log.Error("运行出错", "job", job, "run_id", run.ID, "err", err)
		return err
	}
	status.LastResult = ResultOK
	status.LastOutcome = out.Verdict
	if out.Verdict != "" {
		_ = st.FinishExport(run, out.Verdict, out.Outputs, result, details, "")
	} else {
		_ = st.Finish(run, out.Outputs, result, details, "")
	}
	log.Info("运行完成", "job", job, "run_id", run.ID)
	return nil
}

// redactedJSON 把结果或细节写成 JSON 文本，并把其中的凭据值换成占位符。
// 写不成 JSON 的原样交回：记运行记录时照旧报错。
func redactedJSON(v any) any {
	if v == nil {
		return nil
	}
	raw, err := redact.JSON(v)
	if err != nil {
		return v
	}
	return raw
}

// LoadConfig 读设置文件。
func LoadConfig(path string) (config.Config, error) { return config.Load(path) }
