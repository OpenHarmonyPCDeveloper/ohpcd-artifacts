package jobs

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/redact"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 控制套接字（设计第 6.3.2 节）。平台经本机的 Unix 域套接字请组件做一次 registry，再按运行编号查结果。
// 平时没有常驻进程：systemd 的套接字单元在有连接时启动这个程序；没有连接、也没有自己启动的运行在
// 进行时，过一段空闲时间退出。不监听 TCP 端口。

const (
	serveIdleTimeout = 120 * time.Second // 空闲多久退出
	serveKeepAlive   = 30 * time.Second  // 一条连接多久没有请求就关掉；连接都关掉以后才可能空闲退出
	maxRequestBytes  = 64 << 10          // 请求体最多多大
	maxRequestWait   = 10 * time.Second  // 读请求头与请求体最多多久
	maxWaitSeconds   = 300               // 调用方最多等一次运行多久
	serveShutdown    = 3 * time.Second   // 进程退出时最多等自己启动的运行多久
)

// ServeOptions 是控制接口可调的项。
type ServeOptions struct {
	SocketPath  string        // 控制套接字的路径；空表示运行时目录下的 control.sock
	IdleTimeout time.Duration // 没有连接、也没有自己启动的运行在进行时，多久退出；0 表示 120 秒

	run registryRunner // 测试时换成不访问网络的实现
}

// registryRunner 是控制接口启动一次 registry 时调用的：记下运行的开始以后调用 onStart 一次。
type registryRunner func(ctx context.Context, only []string, onStart func(run *store.Run)) (map[string]any, error)

// RunServe 在控制套接字上接收平台的调用，直到空闲退出或者 ctx 结束。
// ctx 结束时，自己启动的运行随之中断：它们的记录写成中断，没有写完的那一部分不保留。
func RunServe(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts ServeOptions, log *slog.Logger) error {
	path := opts.SocketPath
	if path == "" {
		path = p.SocketPath()
	}
	idle := opts.IdleTimeout
	if idle <= 0 {
		idle = serveIdleTimeout
	}
	s := newServe(cfg, sec, p, ctx, opts.run, log)

	ln, own, err := listenControl(path)
	if err != nil {
		return err
	}
	s.path = path
	s.last = time.Now()
	httpSrv := &http.Server{
		Handler:           s,
		ReadHeaderTimeout: maxRequestWait,
		IdleTimeout:       serveKeepAlive,
		ConnState:         s.connState,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(ln) }()
	log.Info("控制接口在监听", "path", path, "idle_seconds", int(idle.Seconds()))

	// 每隔一小会儿看一次是不是空闲了。
	tick := idle / 10
	if tick < 50*time.Millisecond {
		tick = 50 * time.Millisecond
	}
	if tick > time.Second {
		tick = time.Second
	}
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	var runErr error
listen:
	for {
		select {
		case <-ctx.Done():
			log.Info("控制接口退出", "reason", "进程收到停止的请求")
			break listen
		case err := <-serveErr:
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				runErr = fmt.Errorf("控制接口的监听出错: %w", err)
			}
			break listen
		case <-ticker.C:
			if s.idleFor() >= idle {
				log.Info("控制接口空闲，退出", "idle_seconds", int(idle.Seconds()))
				break listen
			}
		}
	}
	_ = httpSrv.Close()
	if own {
		_ = os.Remove(path)
	}
	// 自己启动的运行：等它们把记录写成中断，最多等一小会儿。
	if !s.waitRuns(serveShutdown) {
		log.Warn("退出时有运行还没有停下", "runs", s.runCount())
	}
	return runErr
}

// newServe 造控制接口的处理器。没有配置控制令牌时记一条错误：这个接口会拒绝一切请求。
func newServe(cfg config.Config, sec config.Secrets, p Paths, ctx context.Context, run registryRunner, log *slog.Logger) *serve {
	s := &serve{cfg: cfg, sec: sec, p: p, log: log, ctx: ctx, run: run}
	s.configured = strings.TrimSpace(sec.ControlToken) != ""
	if s.configured {
		s.token = sha256.Sum256([]byte(strings.TrimSpace(sec.ControlToken)))
	} else {
		log.Error("没有配置控制令牌（环境变量 OHPCD_ARTIFACTS_CONTROL_TOKEN）：控制接口拒绝一切请求")
	}
	return s
}

type serve struct {
	cfg        config.Config
	sec        config.Secrets
	p          Paths
	log        *slog.Logger
	path       string
	configured bool            // 有没有配置控制令牌
	token      [32]byte        // 控制令牌的摘要
	ctx        context.Context // 自己启动的运行用的 ctx：不跟随单个请求，进程退出时才结束
	run        registryRunner

	mu    sync.Mutex
	conns int       // 现在开着的连接数
	runs  int       // 自己启动的、还没有结束的运行数
	last  time.Time // 最近一次有连接、有请求或者有运行结束的时刻
}

// listenControl 拿到控制套接字的监听者。套接字由 systemd 的套接字单元传来时（LISTEN_FDS、LISTEN_PID）
// 用传来的那一个；否则自己建，套接字文件的权限 0600。own 表示套接字文件是不是自己建的（退出时要删掉）。
func listenControl(path string) (ln net.Listener, own bool, err error) {
	if l, ok, err := systemdListener(); ok || err != nil {
		return l, false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, false, err
	}
	if _, err := os.Stat(path); err == nil {
		// 上一次留下的文件。先确认没有别的程序在它上面监听，再删掉。
		if c, derr := net.DialTimeout("unix", path, time.Second); derr == nil {
			c.Close()
			return nil, false, fmt.Errorf("控制套接字 %s 已经有程序在用", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, false, err
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, false, fmt.Errorf("监听控制套接字 %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, false, err
	}
	return l, true, nil
}

// systemdListener 在由 systemd 的套接字单元启动时（环境里有 LISTEN_FDS 与 LISTEN_PID）拿它传来的套接字。
// 不是这样启动时 ok 是假。
func systemdListener() (ln net.Listener, ok bool, err error) {
	if os.Getenv("LISTEN_PID") != strconv.Itoa(os.Getpid()) {
		return nil, false, nil
	}
	n, err := strconv.Atoi(os.Getenv("LISTEN_FDS"))
	if err != nil || n != 1 {
		return nil, false, fmt.Errorf("systemd 传来的套接字有 %s 个，控制接口只要一个", os.Getenv("LISTEN_FDS"))
	}
	f := os.NewFile(3, "control.sock") // 由套接字单元启动时，套接字一定在描述字 3 上
	l, err := net.FileListener(f)
	if err != nil {
		return nil, false, fmt.Errorf("用 systemd 传来的套接字: %w", err)
	}
	return l, true, nil
}

func (s *serve) connState(_ net.Conn, st http.ConnState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch st {
	case http.StateNew:
		s.conns++
		s.last = time.Now()
	case http.StateClosed, http.StateHijacked:
		s.conns--
		s.last = time.Now()
	}
}

func (s *serve) runBegin() {
	s.mu.Lock()
	s.runs++
	s.last = time.Now()
	s.mu.Unlock()
}

func (s *serve) runEnd() {
	s.mu.Lock()
	s.runs--
	s.last = time.Now()
	s.mu.Unlock()
}

// idleFor 是从最近一次有连接、有请求或者有运行结束到现在过了多久；有连接或者有运行在进行时是 0。
func (s *serve) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns > 0 || s.runs > 0 {
		return 0
	}
	return time.Since(s.last)
}

func (s *serve) runCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runs
}

// waitRuns 等自己启动的运行都结束，最多等 d。返回是不是都结束了。
func (s *serve) waitRuns(d time.Duration) bool {
	deadline := time.Now().Add(d)
	for s.runCount() > 0 {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// runBody 是一次运行的应答：POST /v1/runs 运行完成时与 GET /v1/runs/{run_id} 的内容。
type runBody struct {
	RunID      string          `json:"run_id"`
	Job        string          `json:"job"`
	State      string          `json:"state"` // running | succeeded | failed | interrupted
	StartedAt  string          `json:"started_at"`
	FinishedAt string          `json:"finished_at,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"` // 运行成功时的结果，形状与定时运行的结果相同
	Error      string          `json:"error,omitempty"`  // 运行失败或者中断时的原因
}

// errorBody 是出错时的应答。Error 是给程序看的代号，Message 是给人看的原因。
type errorBody struct {
	Error     string `json:"error"`
	RunID     string `json:"run_id,omitempty"`
	StartedAt string `json:"started_at,omitempty"`
	Message   string `json:"message,omitempty"`
}

type runRequest struct {
	Job         string   `json:"job"`          // 现在只有 registry
	Only        []string `json:"only"`         // 仓库名或者「仓库名/包名」；省略表示设置文件里的全部仓库
	WaitSeconds int      `json:"wait_seconds"` // 最多等运行多久，0 到 300；省略时是 0
}

type startInfo struct{ id, startedAt string }

type runOutcome struct {
	report map[string]any
	err    error
}

func (s *serve) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	w.Header().Set("Content-Type", "application/json")
	if !s.authorized(w, r) {
		return
	}
	s.touch()
	sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v1/runs":
		s.postRun(sw, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/runs/"):
		s.getRun(sw, r)
	case r.Method == http.MethodGet && r.URL.Path == "/v1/status":
		s.getStatus(sw, r)
	case r.URL.Path == "/v1/runs" || r.URL.Path == "/v1/status" || strings.HasPrefix(r.URL.Path, "/v1/runs/"):
		sw.Header().Set("Allow", "POST, GET")
		writeJSON(sw, http.StatusMethodNotAllowed, errorBody{Error: "method_not_allowed", Message: "这个接口不接受这种请求方法"})
	default:
		writeJSON(sw, http.StatusNotFound, errorBody{Error: "not_found", Message: "没有这个接口"})
	}
	s.log.Info("控制接口：请求", "method", r.Method, "path", r.URL.Path, "status", sw.status,
		"duration_ms", time.Since(started).Milliseconds())
}

func (s *serve) touch() {
	s.mu.Lock()
	s.last = time.Now()
	s.mu.Unlock()
}

// authorized 核对请求头 Authorization: Bearer <令牌>。没有配置令牌时拒绝一切请求（500）；
// 没带令牌或者令牌不对时返回 401。比较用摘要与恒定时间的办法。
func (s *serve) authorized(w http.ResponseWriter, r *http.Request) bool {
	if !s.configured {
		s.log.Error("控制接口没有配置令牌，拒绝请求", "method", r.Method, "path", r.URL.Path)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "not_configured",
			Message: "组件没有配置控制令牌（环境变量 OHPCD_ARTIFACTS_CONTROL_TOKEN）"})
		return false
	}
	scheme, rest, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	rest = strings.TrimSpace(rest)
	got := sha256.Sum256([]byte(rest))
	if !strings.EqualFold(scheme, "Bearer") || rest == "" || subtle.ConstantTimeCompare(got[:], s.token[:]) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		writeJSON(w, http.StatusUnauthorized, errorBody{Error: "unauthorized", Message: "令牌不对"})
		return false
	}
	return true
}

// postRun 启动一次 registry 并按 wait_seconds 等它。请求不合法时返回 400，不启动运行。
func (s *serve) postRun(w http.ResponseWriter, r *http.Request) {
	req, ok := s.readRunRequest(w, r)
	if !ok {
		return
	}
	started := make(chan startInfo, 1)
	done := make(chan runOutcome, 1)
	s.runBegin()
	go func() {
		defer s.runEnd()
		report, err := s.runner()(s.ctx, req.Only, func(run *store.Run) {
			started <- startInfo{id: run.ID, startedAt: store.UTC(run.StartedAt)}
		})
		done <- runOutcome{report: report, err: err}
	}()

	var info startInfo
	select {
	case out := <-done:
		// 还没有记下开始就结束了：是同一件事已有运行在进行，或者组件内部出了错。
		if errors.Is(out.err, ErrAlreadyRunning) {
			id, at := s.runningRun("registry")
			writeJSON(w, http.StatusConflict, errorBody{Error: "already_running", RunID: id, StartedAt: at})
			return
		}
		s.log.Error("控制接口启动的运行没有开始", "err", out.err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal_error", Message: out.err.Error()})
		return
	case info = <-started:
	case <-r.Context().Done():
		return // 调用方断开了：运行照常进行
	}
	if req.WaitSeconds <= 0 {
		writeJSON(w, http.StatusAccepted, runBody{RunID: info.id, Job: "registry", State: store.StatusRunning, StartedAt: info.startedAt})
		return
	}
	select {
	case out := <-done:
		if out.err != nil {
			// 运行本身出了错。记录里有这次运行，按编号查询时状态是 failed。
			writeJSON(w, http.StatusInternalServerError, errorBody{Error: "run_failed", RunID: info.id,
				StartedAt: info.startedAt, Message: out.err.Error()})
			return
		}
		body := runBody{RunID: info.id, Job: "registry", State: "succeeded", StartedAt: info.startedAt,
			FinishedAt: store.UTC(time.Now())}
		if rec, err := s.lookup(info.id); err == nil {
			body.FinishedAt = rec.EndedAt
		}
		body.Result, _ = json.Marshal(out.report)
		writeJSON(w, http.StatusOK, body)
	case <-time.After(time.Duration(req.WaitSeconds) * time.Second):
		writeJSON(w, http.StatusAccepted, runBody{RunID: info.id, Job: "registry", State: store.StatusRunning, StartedAt: info.startedAt})
	case <-r.Context().Done():
		// 等待期间调用方断开：不取消运行。调用方可以按编号再查。
	}
}

// readRunRequest 读请求体并核对每一项。不合法时写 400。
func (s *serve) readRunRequest(w http.ResponseWriter, r *http.Request) (runRequest, bool) {
	var req runRequest
	bad := func(msg string) bool {
		writeJSON(w, http.StatusBadRequest, errorBody{Error: "bad_request", Message: msg})
		return false
	}
	ctx, cancel := context.WithTimeout(r.Context(), maxRequestWait)
	defer cancel()
	r = r.WithContext(ctx)
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBytes))
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return req, bad("请求体太大")
		}
		if errors.Is(err, io.EOF) {
			return req, bad("请求体是空的，要是一个 JSON 对象")
		}
		return req, bad("请求体不是合法的 JSON：" + firstLine(err.Error()))
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return req, bad("请求体里有多余的内容")
	}
	if req.Job != "registry" {
		return req, bad("job 只能是 registry")
	}
	if req.WaitSeconds < 0 || req.WaitSeconds > maxWaitSeconds {
		return req, bad(fmt.Sprintf("wait_seconds 要在 0 到 %d 之间", maxWaitSeconds))
	}
	if _, err := parseOnly(req.Only, s.cfg.Registry.Registries); err != nil {
		return req, bad(err.Error())
	}
	return req, true
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return truncateRunes(s, 200)
}

func (s *serve) runner() registryRunner {
	if s.run != nil {
		return s.run
	}
	return func(ctx context.Context, only []string, onStart func(run *store.Run)) (map[string]any, error) {
		report, _, err := runRegistry(ctx, s.cfg, s.sec, s.p, RegistryOptions{Only: only}, onStart, s.log)
		return report, err
	}
}

// runningRun 找某一件事里记成「运行中」的最近一次运行，用来回答「已经在运行」的那一次是哪一次。
// 调用到这里的时候锁一定被别的运行拿着，但那个运行可能刚开始、还没有记下开始：最多等两秒。
func (s *serve) runningRun(job string) (id, startedAt string) {
	st, err := OpenStore(s.p)
	if err != nil {
		return "", ""
	}
	defer st.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		run, err := st.RunningRun(job)
		if err == nil {
			return run.ID, store.UTC(run.StartedAt)
		}
		if err != store.ErrNotFound || time.Now().After(deadline) {
			return "", ""
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// lookup 按编号取一次运行的记录。
func (s *serve) lookup(id string) (*store.RunRecord, error) {
	st, err := OpenStore(s.p)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	return st.GetRun(id)
}

// getRun 回答 GET /v1/runs/{run_id}。记成「运行中」、但拿着锁的进程已经不在了的运行，是中断的运行。
func (s *serve) getRun(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/runs/")
	if id == "" || strings.ContainsAny(id, "/") {
		writeJSON(w, http.StatusNotFound, errorBody{Error: "not_found", Message: "没有这一次运行"})
		return
	}
	rec, err := s.lookup(id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, errorBody{Error: "not_found", Message: "没有这一次运行"})
		return
	}
	if err != nil {
		s.log.Error("读运行记录出错", "run_id", id, "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal_error", Message: "读运行记录出错"})
		return
	}
	body := runBody{RunID: rec.ID, Job: rec.Job, State: rec.Status, StartedAt: store.UTC(rec.StartedAt),
		FinishedAt: rec.EndedAt, Error: rec.Error}
	switch rec.Status {
	case store.StatusRunning:
		if !lockHolderAlive(s.p.LockDir(), rec.Job) {
			body.State, body.Error = store.StatusInterrupted, "运行所在的进程已经退出，运行没有做完"
		}
	case store.StatusOK:
		body.State = "succeeded"
		body.Result = rec.Result
	}
	writeJSON(w, http.StatusOK, body)
}

// getStatus 回答 GET /v1/status：与状态文件的内容相同。状态文件还没有时，各件事都是空的。
func (s *serve) getStatus(w http.ResponseWriter, _ *http.Request) {
	doc, err := ReadStatus(s.p)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.log.Error("读状态文件出错", "err", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{Error: "internal_error", Message: "读状态文件出错"})
		return
	}
	if doc.Jobs == nil {
		doc.Jobs = map[string]JobStatus{}
	}
	if doc.SchemaVersion == 0 {
		doc.SchemaVersion = StatusSchemaVersion
	}
	writeJSON(w, http.StatusOK, doc)
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// writeJSON 写出应答：先把凭据的值换成占位符。写不成 JSON 的照旧交给编码器（它写不出内容）。
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if raw, err := redact.JSON(v); err == nil {
		_, _ = w.Write(append(raw, '\n'))
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}
