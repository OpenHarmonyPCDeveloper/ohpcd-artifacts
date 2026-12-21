package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// serveTest 是测试里的一个控制接口：客户端、停止它的办法、它退出的时刻。
type serveTest struct {
	t     *testing.T
	f     *fixture
	c     *http.Client
	path  string
	done  chan error
	stop  context.CancelFunc
	ended bool
}

// startServe 起一个控制接口，等到它能接受连接。run 可以是空的（空的表示真的去做 registry）。
func startServe(t *testing.T, f *fixture, cfg config.Config, sec config.Secrets, idle time.Duration, run registryRunner) *serveTest {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	s := &serveTest{t: t, f: f, path: filepath.Join(f.paths.RunDir, "control.sock"), done: make(chan error, 1), stop: cancel}
	opts := ServeOptions{SocketPath: s.path, IdleTimeout: idle, run: run}
	go func() { s.done <- RunServe(ctx, cfg, sec, f.paths, opts, f.log) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		c, err := net.DialTimeout("unix", s.path, 300*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("控制接口没有起来")
		}
		time.Sleep(20 * time.Millisecond)
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", s.path)
	}}
	s.c = &http.Client{Transport: tr, Timeout: 20 * time.Second}
	t.Cleanup(func() {
		cancel()
		s.waitEnded(10 * time.Second)
		tr.CloseIdleConnections()
	})
	return s
}

// waitEnded 等控制接口退出；已经退出了就直接返回。返回它是不是在 d 之内退出的。
func (s *serveTest) waitEnded(d time.Duration) bool {
	s.t.Helper()
	if s.ended {
		return true
	}
	select {
	case err := <-s.done:
		s.ended = true
		if err != nil {
			s.t.Errorf("控制接口退出时出错：%v", err)
		}
		return true
	case <-time.After(d):
		return false
	}
}

// stillRunning 报告控制接口在之后的 d 之内是不是一直没有退出。
func (s *serveTest) stillRunning(d time.Duration) bool {
	select {
	case err := <-s.done:
		s.ended = true
		s.t.Fatalf("控制接口提前退出了：%v", err)
		return false
	case <-time.After(d):
		return true
	}
}

// do 发一个请求，返回状态码与应答体（JSON）。
func (s *serveTest) do(method, path, token, body string) (int, map[string]any) {
	s.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, "http://localhost"+path, rd)
	if err != nil {
		s.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.c.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s：%v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &out); err != nil {
			s.t.Fatalf("%s %s：应答不是 JSON：%q", method, path, b)
		}
	}
	return resp.StatusCode, out
}

var runIDPattern = regexp.MustCompile(`^\d{8}T\d{6}Z-registry-[0-9a-f]{4}$`)

// slowCNB 是一个慢一点的制品仓：每个请求先等 d，再转给 target。
func slowCNB(t *testing.T, target *httptest.Server, d time.Duration) *httptest.Server {
	t.Helper()
	u, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(d)
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

var testSecrets = config.Secrets{RegistryUser: "cnb", RegistryToken: "t", ControlToken: "t0ken"}

func TestServeAuth(t *testing.T) {
	f := newFixture(t)
	// 没有配置令牌：拒绝一切请求。
	s := startServe(t, f, f.config(), config.Secrets{}, time.Minute, nil)
	if code, body := s.do("GET", "/v1/status", "", ""); code != 500 || body["error"] != "not_configured" {
		t.Fatalf("没有配置令牌时应当拒绝请求（500 not_configured），得到 %d %v", code, body)
	}
	s.stop()
	s.waitEnded(10 * time.Second)

	// 配置了令牌：没带或者带错都是 401；带对了才是 200。
	s = startServe(t, f, f.config(), testSecrets, time.Minute, nil)
	for _, token := range []string{"", "wrong"} {
		if code, body := s.do("GET", "/v1/status", token, ""); code != 401 || body["error"] != "unauthorized" {
			t.Fatalf("令牌不对时应当是 401，得到 %d %v", code, body)
		}
	}
	if code, body := s.do("GET", "/v1/status", "t0ken", ""); code != 200 || body["schema_version"] != float64(StatusSchemaVersion) {
		t.Fatalf("令牌对了应当是 200 与一份空的状态，得到 %d %v", code, body)
	}
}

func TestServeBadRequests(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, f.config(), testSecrets, time.Minute, nil)
	cases := []struct {
		method, path, body string
		code               int
		message            string // 应答的 message 里应当有的一段
	}{
		{"POST", "/v1/runs", `{`, 400, "JSON"},
		{"POST", "/v1/runs", ``, 400, "空的"},
		{"POST", "/v1/runs", `{"job":"support"}`, 400, "registry"},
		{"POST", "/v1/runs", `{"job":"registry","only":["nope/x"]}`, 400, "没有配置"},
		{"POST", "/v1/runs", `{"job":"registry","only":["pypi/a/b"]}`, 400, "仓库名/包名"},
		{"POST", "/v1/runs", `{"job":"registry","wait_seconds":301}`, 400, "300"},
		{"POST", "/v1/runs", `{"job":"registry","wait_seconds":-1}`, 400, "300"},
		{"POST", "/v1/runs", `{"job":"registry"} {"x":1}`, 400, "多余"},
		{"POST", "/v1/runs", `{"job":"registry","wait_seconds":"20"}`, 400, "JSON"},
		{"PUT", "/v1/runs", `{}`, 405, ""},
		{"DELETE", "/v1/status", ``, 405, ""},
		{"GET", "/v1/other", ``, 404, ""},
		{"GET", "/v1/runs/", ``, 404, ""},
	}
	for _, c := range cases {
		code, body := s.do(c.method, c.path, "t0ken", c.body)
		if code != c.code {
			t.Errorf("%s %s %s：应当是 %d，得到 %d %v", c.method, c.path, c.body, c.code, code, body)
			continue
		}
		if c.code == 400 && !strings.Contains(fmt.Sprint(body["message"]), c.message) {
			t.Errorf("%s %s：原因里应当有「%s」，得到 %v", c.method, c.body, c.message, body)
		}
	}
	// 请求体太大也是 400。直接调用处理器：经网络发一个发不完的请求体，调用方未必收得到应答。
	h := newServe(f.config(), testSecrets, f.paths, context.Background(), nil, f.log)
	req := httptest.NewRequest("POST", "/v1/runs", strings.NewReader(`{"job":"registry","only":["`+strings.Repeat("a", 70<<10)+`"]}`))
	req.Header.Set("Authorization", "Bearer t0ken")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "太大") {
		t.Errorf("请求体太大时应当是 400，得到 %d %s", rec.Code, rec.Body.String())
	}
	// 这些请求都没有启动运行。
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.LastRun("registry"); err != store.ErrNotFound {
		t.Errorf("不合法的请求不应当留下运行记录：%v", err)
	}
}

// TestServeRunSucceeds：真的做一次 registry。运行在等待的时间之内结束，一次拿到完整的结果。
func TestServeRunSucceeds(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	s := startServe(t, f, f.config(), testSecrets, time.Minute, nil)
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","only":["pypi"],"wait_seconds":30}`)
	if code != 200 || body["state"] != "succeeded" || body["job"] != "registry" {
		t.Fatalf("运行完成时应当是 200 succeeded，得到 %d %v", code, body)
	}
	id := fmt.Sprint(body["run_id"])
	if !runIDPattern.MatchString(id) || body["started_at"] == "" || body["finished_at"] == "" {
		t.Fatalf("运行编号与时间不对：%v", body)
	}
	result, _ := body["result"].(map[string]any)
	if result["ok"] != true {
		t.Fatalf("结果里 ok 应当是真：%v", body)
	}
	regs, _ := result["registries"].([]any)
	if len(regs) != 1 {
		t.Fatalf("只同步 pypi，结果里应当只有一个仓库：%v", result)
	}
	if reg := regs[0].(map[string]any); reg["slug"] != "pypi" || reg["pulled"] != float64(1) {
		t.Fatalf("pypi 的结果不对：%v", reg)
	}

	// 按编号查：内容相同。不存在的编号是 404。
	code, body = s.do("GET", "/v1/runs/"+id, "t0ken", "")
	if code != 200 || body["state"] != "succeeded" || body["run_id"] != id {
		t.Fatalf("按编号查运行不对：%d %v", code, body)
	}
	if again := body["result"].(map[string]any); again["ok"] != true {
		t.Fatalf("按编号查时应当带结果：%v", body)
	}
	if code, body := s.do("GET", "/v1/runs/20261221T000000Z-registry-0000", "t0ken", ""); code != 404 || body["error"] != "not_found" {
		t.Fatalf("编号不存在时应当是 404，得到 %d %v", code, body)
	}

	// 状态文件：registry 这件事的上次运行是成功的，编号是这一次。
	code, body = s.do("GET", "/v1/status", "t0ken", "")
	jobs, _ := body["jobs"].(map[string]any)
	reg, _ := jobs["registry"].(map[string]any)
	if code != 200 || reg["last_result"] != "ok" || reg["last_run_id"] != id {
		t.Fatalf("状态文件的内容不对：%d %v", code, body)
	}
}

// slowRegistry 造一个每次调用要等一会的制品仓配置：只采集一个包的运行要一秒左右才结束。
func slowRegistry(t *testing.T, f *fixture, d time.Duration) config.Config {
	t.Helper()
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	cfg := f.config()
	cfg.Registry.APIBase = slowCNB(t, f.cnb, d).URL
	return cfg
}

// TestServeRunStillRunning：到了等待的时间还在运行：先回答 202，之后按编号查到结果。
func TestServeRunStillRunning(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, slowRegistry(t, f, 400*time.Millisecond), testSecrets, time.Minute, nil)
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","only":["pypi/numpy"],"wait_seconds":0}`)
	if code != 202 || body["state"] != "running" || body["started_at"] == "" {
		t.Fatalf("不等待时应当是 202 running，得到 %d %v", code, body)
	}
	id := fmt.Sprint(body["run_id"])
	if _, has := body["result"]; has {
		t.Fatalf("运行还没有结束，不应带结果：%v", body)
	}
	// 按编号查：还在运行。
	code, body = s.do("GET", "/v1/runs/"+id, "t0ken", "")
	if code != 200 || body["state"] != "running" {
		t.Fatalf("运行中按编号查应当是 running：%d %v", code, body)
	}
	// 等到运行结束。
	deadline := time.Now().Add(15 * time.Second)
	for body["state"] == "running" && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		code, body = s.do("GET", "/v1/runs/"+id, "t0ken", "")
	}
	if code != 200 || body["state"] != "succeeded" || body["result"] == nil || body["finished_at"] == "" {
		t.Fatalf("运行结束后按编号查应当是 succeeded 并带结果：%d %v", code, body)
	}
	regs := body["result"].(map[string]any)["registries"].([]any)
	if reg := regs[len(regs)-1].(map[string]any); reg["slug"] != "pypi/numpy" || reg["pulled"] != float64(1) {
		t.Fatalf("只采集一个包的结果不对：%v", body)
	}
}

// TestServeRunFailed：运行本身出了错。POST 收到 500，按编号查是 failed。
func TestServeRunFailed(t *testing.T) {
	f := newFixture(t)
	// 没有制品仓的令牌：运行以失败结束。
	s := startServe(t, f, f.config(), config.Secrets{ControlToken: "t0ken"}, time.Minute, nil)
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","wait_seconds":30}`)
	if code != 500 || body["error"] != "run_failed" || !runIDPattern.MatchString(fmt.Sprint(body["run_id"])) {
		t.Fatalf("运行失败时应当是 500 run_failed 并带运行编号，得到 %d %v", code, body)
	}
	id := fmt.Sprint(body["run_id"])
	code, body = s.do("GET", "/v1/runs/"+id, "t0ken", "")
	if code != 200 || body["state"] != "failed" || !strings.Contains(fmt.Sprint(body["error"]), "令牌没有配置") {
		t.Fatalf("按编号查失败的运行不对：%d %v", code, body)
	}
	if _, has := body["result"]; has {
		t.Fatalf("失败的运行没有结果：%v", body)
	}
}

// TestServeAlreadyRunning：定时器启动的那一次还在运行时，再请求是 409，运行编号是正在运行的那一次。
func TestServeAlreadyRunning(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, f.config(), testSecrets, time.Minute, nil)
	// 拿着 registry 这件事的锁，并在库里记下一次「运行中」的运行：与定时器的运行一样。
	release, err := Acquire(f.paths, "registry")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run, err := st.StartRun("registry", nil)
	if err != nil {
		t.Fatal(err)
	}
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","wait_seconds":0}`)
	if code != 409 || body["error"] != "already_running" || body["run_id"] != run.ID || body["started_at"] != store.UTC(run.StartedAt) {
		t.Fatalf("已有运行在进行时应当是 409 并带那一次的编号，得到 %d %v", code, body)
	}
	if code, body := s.do("GET", "/v1/runs/"+run.ID, "t0ken", ""); code != 200 || body["state"] != "running" {
		t.Fatalf("拿着锁的进程还在，按编号查应当是 running：%d %v", code, body)
	}
}

// TestServeInterruptedShown：记成「运行中」、但拿着锁的进程已经不在了的运行，查询时是中断。
func TestServeInterruptedShown(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, f.config(), testSecrets, time.Minute, nil)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run, err := st.StartRun("registry", nil)
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(f.paths.LockDir(), "registry.lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
		t.Fatal(err)
	}
	// 锁文件里是一个不存在的进程号。
	if err := os.WriteFile(lock, []byte("2147483646\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := s.do("GET", "/v1/runs/"+run.ID, "t0ken", "")
	if code != 200 || body["state"] != "interrupted" || body["error"] == "" {
		t.Fatalf("拿着锁的进程已经退出时应当显示为中断：%d %v", code, body)
	}
	// 锁文件里是这个测试进程：还在运行。
	if err := os.WriteFile(lock, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, body := s.do("GET", "/v1/runs/"+run.ID, "t0ken", ""); code != 200 || body["state"] != "running" {
		t.Fatalf("拿着锁的进程还在时应当是 running：%d %v", code, body)
	}
}

// TestServeIdleExit：没有连接、也没有运行时，空闲一段时间以后自己退出，并删掉自己建的套接字文件。
func TestServeIdleExit(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, f.config(), testSecrets, 300*time.Millisecond, nil)
	if !s.waitEnded(5 * time.Second) {
		t.Fatal("控制接口空闲以后没有退出")
	}
	if _, err := os.Stat(s.path); !os.IsNotExist(err) {
		t.Errorf("退出时应当删掉套接字文件：%v", err)
	}
	// 退出以后连不上了。
	if c, err := net.DialTimeout("unix", s.path, 300*time.Millisecond); err == nil {
		c.Close()
		t.Error("退出以后不应当还能连上")
	}
}

// TestServeWaitsForRun：自己启动的运行还在进行时，空闲也不退出；运行结束以后才退出。
func TestServeWaitsForRun(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, slowRegistry(t, f, 400*time.Millisecond), testSecrets, 300*time.Millisecond, nil)
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","only":["pypi/numpy"],"wait_seconds":0}`)
	if code != 202 {
		t.Fatalf("应当是 202，得到 %d %v", code, body)
	}
	// 调用方不再用这条连接：关掉它。连接还开着的时候控制接口不算空闲。
	s.c.CloseIdleConnections()
	// 空闲时间（300 毫秒）过去了，运行还在进行：不退出。
	s.stillRunning(700 * time.Millisecond)
	if !s.waitEnded(20 * time.Second) {
		t.Fatal("运行结束以后控制接口没有退出")
	}
}

// TestServeOpenConnectionKeepsItUp：调用方还开着一条连接（哪怕没有在请求）时不算空闲；
// 连接关掉以后才退出。连接上 30 秒没有请求时组件自己关掉它，所以调用方一直开着连接也留不住这个进程。
func TestServeOpenConnectionKeepsItUp(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, f.config(), testSecrets, 300*time.Millisecond, nil)
	if code, _ := s.do("GET", "/v1/status", "t0ken", ""); code != 200 {
		t.Fatalf("应当是 200，得到 %d", code)
	}
	s.stillRunning(900 * time.Millisecond)
	s.c.CloseIdleConnections()
	if !s.waitEnded(5 * time.Second) {
		t.Fatal("连接关掉以后控制接口没有退出")
	}
}

// TestServeShutdownInterruptsRun：进程收到停止的请求时，自己启动的运行记成中断。
func TestServeShutdownInterruptsRun(t *testing.T) {
	f := newFixture(t)
	s := startServe(t, f, slowRegistry(t, f, 2*time.Second), testSecrets, time.Minute, nil)
	code, body := s.do("POST", "/v1/runs", "t0ken", `{"job":"registry","only":["pypi/numpy"],"wait_seconds":0}`)
	if code != 202 {
		t.Fatalf("应当是 202，得到 %d %v", code, body)
	}
	s.stop()
	if !s.waitEnded(15 * time.Second) {
		t.Fatal("收到停止的请求以后控制接口没有退出")
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec, err := st.GetRun(fmt.Sprint(body["run_id"]))
	if err != nil {
		t.Fatal(err)
	}
	if rec.Status != store.StatusInterrupted || rec.EndedAt == "" || !strings.Contains(rec.Error, "中断") {
		t.Fatalf("停止时运行应当记成中断：%+v", rec)
	}
	doc, err := ReadStatus(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	if js := doc.Jobs["registry"]; js.LastResult != ResultFailed || !strings.Contains(js.LastError, "中断") {
		t.Fatalf("状态文件里应当是失败并写明中断：%+v", js)
	}
}
