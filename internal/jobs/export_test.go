package jobs

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/catalog"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 导出的测试用一个本地仓库当远端：样例发布集提交在它的 data 分支上，组件克隆它、比较、提交、推送。
// distro 仓库里的两个脚本由替身代替：manifest.json 按测试的安排写出来，签名文件每次换一个签名。

type exportFixture struct {
	t          *testing.T
	dir        string
	bare       string // 当远端用的仓库
	distro     string // distro 仓库的检出（里面只有 tools 目录和脚本写出的 manifest.json）
	brew       string // 配方清单
	p          Paths
	cfg        config.Config
	sec        config.Secrets
	seedHead   string // 远端 data 分支最初的提交
	manifest   []byte // 替身这一次写出的 manifest.json
	manifestOK bool   // 替身写不写 manifest.json
	badJWS     bool   // 替身写出不合约定的签名文件
	jwsRuns    int
	jwsSources []string // 每次生成签名文件时用的配方清单
}

func newExportFixture(t *testing.T) *exportFixture {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("本机没有 git")
	}
	f := &exportFixture{t: t, manifestOK: true}
	f.dir = t.TempDir()
	f.bare = filepath.Join(f.dir, "remote.git")
	f.distro = filepath.Join(f.dir, "distro")
	f.brew = filepath.Join(f.dir, "brew-manifest.json")
	f.p = Paths{DataDir: filepath.Join(f.dir, "data"), RunDir: filepath.Join(f.dir, "run")}
	f.sec = config.Secrets{FingerprintsPath: filepath.Join(f.dir, "fingerprints.json")}
	// 签名脚本用的密钥文件：内容不是真的密钥，脚本由替身代替，组件只检查它在不在、能不能打开。
	f.sec.BrewJWSPrivateKey = filepath.Join(f.dir, "brew-key.pem")
	if err := os.WriteFile(f.sec.BrewJWSPrivateKey, []byte("not-a-real-key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(f.distro, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.brew, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.manifest = readSample(t, catalog.Manifest)

	// 远端：空的仓库，样例发布集提交到 data 分支上。
	f.git("", "init", "--quiet", "--bare", "-b", "data", f.bare)
	seed := filepath.Join(f.dir, "seed")
	f.git("", "init", "--quiet", "-b", "data", seed)
	if err := os.MkdirAll(filepath.Join(seed, "catalog"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range publishedOrder(false) {
		if err := os.WriteFile(filepath.Join(seed, "catalog", name), readSample(t, name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.git(seed, "add", "--", "catalog")
	f.git(seed, "-c", "user.name=seeder", "-c", "user.email=seeder@example.invalid", "commit", "--quiet", "-m", "seed")
	f.seedHead = strings.TrimSpace(f.git(seed, "rev-parse", "HEAD"))
	f.git(seed, "push", "--quiet", f.bare, "data")

	f.cfg = config.Config{}
	f.cfg.Export.RepoURL = f.bare
	f.cfg.Export.Branch = "data"
	f.cfg.Export.RepoSlug = "example/project"
	f.cfg.Export.DistroDir = f.distro
	f.cfg.Export.CheckoutDir = filepath.Join(f.dir, "checkout")
	f.cfg.Export.BrewManifest = f.brew
	f.cfg.Export.BrewManifest2 = filepath.Join(f.dir, "none", "manifest.json")
	return f
}

// git 运行一条 git 命令，返回输出。行尾一律按原样处理，不受本机设置的影响。
func (f *exportFixture) git(dir string, args ...string) string {
	f.t.Helper()
	return execGit(f.t, dir, append([]string{"-c", "core.autocrlf=false"}, args...)...)
}

// remoteHead 是远端 data 分支现在的提交。
func (f *exportFixture) remoteHead() string {
	return strings.TrimSpace(f.git(f.bare, "rev-parse", "data"))
}

func execGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v 没有成功: %v\n%s", args, err, out)
	}
	return string(out)
}

// blobOf 是某个提交上发布集里一个文件的 git blob 编号。
func blobOf(t *testing.T, repo, rev, name string) string {
	t.Helper()
	return strings.TrimSpace(execGit(t, repo, "rev-parse", rev+":catalog/"+name))
}

// runPython 是两个脚本的替身。
func (f *exportFixture) runPython(args []string, timeout time.Duration) commandResult {
	f.t.Helper()
	switch filepath.Base(args[1]) {
	case "gen_manifest.py":
		if !f.manifestOK {
			return commandResult{ExitCode: 1, Stderr: "gen_manifest failed"}
		}
		if err := os.WriteFile(filepath.Join(f.distro, catalog.Manifest), f.manifest, 0o644); err != nil {
			return commandResult{ExitCode: 1, Stderr: err.Error()}
		}
		return commandResult{ExitCode: 0}
	case "gen_brew_jws.py":
		var out, source string
		for i := 2; i+1 < len(args); i++ {
			if args[i] == "--out" {
				out = args[i+1]
			}
			if args[i] == "--manifest" {
				source = args[i+1]
			}
		}
		f.jwsRuns++
		f.jwsSources = append(f.jwsSources, source)
		content := f.signedJWS()
		if f.badJWS {
			content = []byte(`{"payload":"W10=","signatures":[{"signature":"x"}]}`)
		}
		if err := os.WriteFile(out, content, 0o644); err != nil {
			return commandResult{ExitCode: 1, Stderr: err.Error()}
		}
		return commandResult{ExitCode: 0}
	}
	return commandResult{ExitCode: 2, Stderr: "unexpected script " + args[1]}
}

// signedJWS 用样例的 payload，换一个签名。
func (f *exportFixture) signedJWS() []byte {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(readSample(f.t, catalog.BrewJWS), &top); err != nil {
		f.t.Fatal(err)
	}
	var sigs []map[string]json.RawMessage
	if err := json.Unmarshal(top["signatures"], &sigs); err != nil {
		f.t.Fatal(err)
	}
	sigs[0]["signature"], _ = json.Marshal(fmt.Sprintf("signature-%d", f.jwsRuns))
	top["signatures"], _ = json.Marshal(sigs)
	out, err := json.Marshal(top)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

func readSample(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "samples", "valid", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// sampleRows 读一份样例清单的条目。
func sampleRows(t *testing.T, name string) []map[string]string {
	t.Helper()
	zr, err := gzip.NewReader(strings.NewReader(string(readSample(t, name))))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Packages []map[string]string `json:"packages"`
	}
	if err := json.Unmarshal(plain, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Packages
}

// seedFromSamples 按样例发布集的内容填平台表的映像，使组件生成的清单与样例是同一批数据。
func seedFromSamples(t *testing.T, st *store.Store) {
	t.Helper()
	now := "2026-12-21T00:00:00Z"
	db := st.DB()
	for _, r := range sampleRows(t, catalog.PythonStatus) {
		flag := "是"
		if r["status"] == "pure_python" {
			flag = "否"
		}
		if _, err := db.Exec(`INSERT INTO py_support (name, version, flag, category, first_seen, last_seen) VALUES (?, ?, ?, ?, ?, ?)`,
			r["name"], r["version"], flag, r["category"], now, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range sampleRows(t, catalog.PythonPackages) {
		if _, err := db.Exec(`INSERT INTO py_packages (name, version, category, status, uploaded_at, created_at, updated_at)
		    VALUES (?, ?, 'utilities', 'adapted', ?, ?, ?)`, r["name"], r["version"], now, now, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range sampleRows(t, catalog.NpmPackages) {
		if _, err := db.Exec(`INSERT INTO npm_packages (name, version, type, first_seen, last_seen) VALUES (?, ?, ?, ?, ?)`,
			r["name"], r["version"], r["type"], now, now); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range sampleRows(t, catalog.ConanPackages) {
		if _, err := db.Exec(`INSERT INTO reg_packages (name, version, created_at, updated_at) VALUES (?, ?, ?, ?)`,
			r["name"], r["version"], now, now); err != nil {
			t.Fatal(err)
		}
	}
}

// execSQL 在组件的库里执行一条语句。
func (f *exportFixture) execSQL(query string) {
	f.t.Helper()
	st, err := OpenStore(f.p)
	if err != nil {
		f.t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB().Exec(query); err != nil {
		f.t.Fatal(err)
	}
}

func (f *exportFixture) run(t *testing.T, opts ExportOptions) (ExportReport, error) {
	t.Helper()
	if opts.RunPython == nil {
		opts.RunPython = f.runPython
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return RunExport(ctx, f.cfg, f.sec, f.p, opts, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

type fingerprintEntry struct {
	BlobSHA string `json:"blob_sha"`
	Bytes   int    `json:"bytes"`
}

// readFingerprints 读指纹文件，按它们在文件里出现的顺序给出文件名。
func readFingerprints(t *testing.T, path string) (ordered []string, files map[string]fingerprintEntry) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Repo  string                      `json:"repo"`
		Files map[string]fingerprintEntry `json:"files"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Repo != "example/project" {
		t.Fatalf("指纹文件里的仓库是 %q", doc.Repo)
	}
	for name := range doc.Files {
		if pos := strings.Index(string(data), `"`+name+`":`); pos < 0 {
			t.Fatalf("指纹文件里找不到 %s", name)
		}
		ordered = append(ordered, name)
	}
	// 按出现的位置排。
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0; j-- {
			a, b := ordered[j-1], ordered[j]
			if strings.Index(string(data), `"`+a+`":`) <= strings.Index(string(data), `"`+b+`":`) {
				break
			}
			ordered[j-1], ordered[j] = b, a
		}
	}
	return ordered, doc.Files
}

func TestRunExport(t *testing.T) {
	f := newExportFixture(t)
	st, err := OpenStore(f.p)
	if err != nil {
		t.Fatal(err)
	}
	seedFromSamples(t, st)
	st.Close()

	// 1. 数据与样例是同一批：六个文件都沿用上一批，不提交；指纹文件第一次写出。
	rep, err := f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("第一次导出出错: %v", err)
	}
	if rep.Outcome != store.OutcomeUnchanged || len(rep.Changed) != 0 || len(rep.Unchanged) != 6 {
		t.Fatalf("第一次导出的结论不对: %+v", rep)
	}
	if rep.Pushed || rep.Commit != "" || f.remoteHead() != f.seedHead {
		t.Fatalf("数据没有变却推送了: %+v", rep)
	}
	if rep.Manifest != "generated" || rep.JWS != "generated" {
		t.Fatalf("manifest.json 与签名文件的来历不对: %q %q", rep.Manifest, rep.JWS)
	}
	if rep.Fingerprints != "written" {
		t.Fatalf("指纹文件第一次应当写出，得到 %q", rep.Fingerprints)
	}
	names, files := readFingerprints(t, f.sec.FingerprintsPath)
	if len(names) != 6 {
		t.Fatalf("指纹文件里应当有 6 个文件，得到 %v", names)
	}
	for i, name := range names {
		if want := publishedOrder(false)[i]; name != want {
			t.Fatalf("指纹文件里第 %d 项是 %s，应当是 %s", i, name, want)
		}
		e := files[name]
		if want := blobOf(t, f.bare, "data", name); e.BlobSHA != want {
			t.Fatalf("%s 的指纹是 %s，分支上是 %s", name, e.BlobSHA, want)
		}
		if rep.Files[name].BlobSHA != e.BlobSHA || rep.Files[name].State != "unchanged" {
			t.Fatalf("结果里 %s 不对: %+v", name, rep.Files[name])
		}
	}
	if rep.Files[catalog.PythonStatus].Rows != 106 || rep.Files[catalog.Manifest].Rows != 3 {
		t.Fatalf("条数不对: %+v", rep.Files)
	}
	firstFingerprints, err := os.ReadFile(f.sec.FingerprintsPath)
	if err != nil {
		t.Fatal(err)
	}

	// 2. 再导出一次，数据没有变：不提交，指纹文件不重写（签名文件又签了一次，配方相同，沿用上一批）。
	jwsBefore := blobOf(t, f.bare, "data", catalog.BrewJWS)
	rep, err = f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("第二次导出出错: %v", err)
	}
	if rep.Outcome != store.OutcomeUnchanged || rep.Fingerprints != "unchanged" || f.jwsRuns != 2 {
		t.Fatalf("第二次导出的结论不对: %+v，签名文件生成了 %d 次", rep, f.jwsRuns)
	}
	if now, _ := os.ReadFile(f.sec.FingerprintsPath); string(now) != string(firstFingerprints) {
		t.Fatal("数据没有变，指纹文件却被重写了")
	}
	if f.remoteHead() != f.seedHead || blobOf(t, f.bare, "data", catalog.BrewJWS) != jwsBefore {
		t.Fatal("数据没有变，分支上却有了新的提交")
	}

	// 3. manifest.json 只有 updated 变了：沿用上一批。
	f.manifest = manifestWithUpdated(t, "2026-12-22T00:00:00Z")
	rep, err = f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("第三次导出出错: %v", err)
	}
	if rep.Files[catalog.Manifest].State != "unchanged" || f.remoteHead() != f.seedHead {
		t.Fatalf("只有 updated 变了却换了文件: %+v", rep.Files[catalog.Manifest])
	}

	// 4. 改一条：python-support 里一个包的分类变了。只换 python-status.json.gz，提交并推送。
	f.execSQL(`UPDATE py_support SET category = 'ai-ml' WHERE name = 'requests'`)
	headBefore := f.remoteHead()
	rep, err = f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("第四次导出出错: %v", err)
	}
	if rep.Outcome != store.OutcomeChanged || strings.Join(rep.Changed, ",") != catalog.PythonStatus || !rep.Pushed || rep.Commit == "" {
		t.Fatalf("改了一条以后的结果不对: %+v", rep)
	}
	if head := f.remoteHead(); head == headBefore || head != rep.Commit {
		t.Fatalf("远端的提交 %s 与结果里的 %s 不一致", head, rep.Commit)
	}
	if msg := strings.TrimSpace(execGit(t, f.bare, "log", "-1", "--format=%s", "data")); !strings.HasPrefix(msg, "data: python-status.json.gz @ ") {
		t.Fatalf("提交说明不对: %q", msg)
	}
	if who := strings.TrimSpace(execGit(t, f.bare, "log", "-1", "--format=%an", "data")); who != "OHPCD Bot" {
		t.Fatalf("提交的作者不对: %q", who)
	}
	for _, name := range publishedOrder(false) {
		if name == catalog.PythonStatus {
			continue
		}
		if blobOf(t, f.bare, "data", name) != blobOf(t, f.bare, f.seedHead, name) {
			t.Fatalf("%s 没有变化，却被换了", name)
		}
	}
	if got := rep.Files[catalog.PythonStatus]; got.State != "changed" || got.BlobSHA != blobOf(t, f.bare, "data", catalog.PythonStatus) {
		t.Fatalf("结果里 python-status 不对: %+v", got)
	}
	if rep.Fingerprints != "written" {
		t.Fatalf("指纹变了，指纹文件却没有重写: %q", rep.Fingerprints)
	}
	_, files = readFingerprints(t, f.sec.FingerprintsPath)
	if files[catalog.PythonStatus].BlobSHA != rep.Files[catalog.PythonStatus].BlobSHA || files[catalog.PythonStatus].Bytes != rep.Files[catalog.PythonStatus].Bytes {
		t.Fatalf("指纹文件里 python-status 的一项与结果不一致: %+v 对 %+v", files[catalog.PythonStatus], rep.Files[catalog.PythonStatus])
	}

	// 5. 打开新文件：python-wheels.json.gz 加进发布集，排在最后。库里先放一个本平台的 wheel
	//（来源表一行都没有时这个文件不生成，见 TestRunExportEmptySourceKeepsPrevious）。
	f.execSQL(`INSERT INTO registry_packages (registry, name, first_seen, last_seen) VALUES ('pypi', 'numpy', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`)
	f.execSQL(`INSERT INTO registry_versions (package_id, name, first_seen, last_seen)
		VALUES ((SELECT id FROM registry_packages WHERE registry = 'pypi' AND name = 'numpy'), '2.3.1', '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`)
	f.execSQL(`INSERT INTO registry_files (package_id, version, filename, kind, python_tag, abi_tag, platform_tag, is_ohos_wheel, first_seen, last_seen)
		VALUES ((SELECT id FROM registry_packages WHERE registry = 'pypi' AND name = 'numpy'), '2.3.1', 'numpy-2.3.1-cp312-cp312-ohos_aarch64.whl', 'wheel', 'cp312', 'cp312', 'ohos_aarch64', 1, '2026-12-21T00:00:00Z', '2026-12-21T00:00:00Z')`)
	f.cfg.Export.IncludeWheels = true
	rep, err = f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("第五次导出出错: %v", err)
	}
	if strings.Join(rep.Changed, ",") != catalog.PythonWheels || rep.Files[catalog.PythonWheels].State != "added" {
		t.Fatalf("登记新文件的结果不对: %+v", rep)
	}
	names, _ = readFingerprints(t, f.sec.FingerprintsPath)
	if len(names) != 7 || names[6] != catalog.PythonWheels {
		t.Fatalf("指纹文件里应当有 7 个文件，新文件排在最后，得到 %v", names)
	}
	f.cfg.Export.IncludeWheels = false

	// 6. 不推送：数据变了，只写进检出，不提交。
	f.execSQL(`DELETE FROM npm_packages WHERE name = '0http'`)
	headBefore = f.remoteHead()
	rep, err = f.run(t, ExportOptions{NoPush: true})
	if err != nil {
		t.Fatalf("第六次导出出错: %v", err)
	}
	if rep.Pushed || rep.Commit != "" || strings.Join(rep.Changed, ",") != catalog.NpmPackages || f.remoteHead() != headBefore {
		t.Fatalf("不推送的时候却推送了: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(f.cfg.Export.CheckoutDir, "catalog", catalog.NpmPackages)); err != nil {
		t.Fatalf("不推送时换掉的文件也应当写进检出: %v", err)
	}
	// 再运行一次：检出先重置到远端，上一次没有推送的改动不留下，所以这一批仍然与远端不同。
	rep, err = f.run(t, ExportOptions{NoPush: true})
	if err != nil {
		t.Fatalf("第七次导出出错: %v", err)
	}
	if strings.Join(rep.Changed, ",") != catalog.NpmPackages || f.remoteHead() != headBefore {
		t.Fatalf("没有推送的改动留在了检出里: %+v", rep)
	}

	// 7. 签名文件不合约定：这一次运行失败，不推送。
	f.badJWS = true
	rep, err = f.run(t, ExportOptions{})
	if err == nil || !strings.Contains(err.Error(), "不合约定") {
		t.Fatalf("签名文件不合约定时应当停下来，得到 %v", err)
	}
	if f.remoteHead() != headBefore {
		t.Fatal("不合约定的一批被推送了")
	}
}

// manifestWithUpdated 把样例的 manifest.json 换一个 updated。
func manifestWithUpdated(t *testing.T, updated string) []byte {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(readSample(t, catalog.Manifest), &doc); err != nil {
		t.Fatal(err)
	}
	doc["updated"], _ = json.Marshal(updated)
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRunExportSkippedFilesKeepPrevious(t *testing.T) {
	f := newExportFixture(t)
	// 配方清单不在了：签名文件这一步跳过；manifest.json 的脚本失败：也跳过。两个文件都沿用上一批。
	f.cfg.Export.BrewManifest = filepath.Join(f.dir, "none", "a.json")
	f.cfg.Export.BrewManifest2 = filepath.Join(f.dir, "none", "b.json")
	f.manifestOK = false
	st, err := OpenStore(f.p)
	if err != nil {
		t.Fatal(err)
	}
	seedFromSamples(t, st)
	st.Close()
	rep, err := f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("导出出错: %v", err)
	}
	if !strings.HasPrefix(rep.Manifest, "skipped: ") || !strings.HasPrefix(rep.JWS, "skipped: ") {
		t.Fatalf("两个脚本都没有运行成功，来历不对: %q %q", rep.Manifest, rep.JWS)
	}
	if rep.Files[catalog.Manifest].State != "unchanged" || rep.Files[catalog.BrewJWS].State != "unchanged" {
		t.Fatalf("没有生成的两个文件应当沿用上一批: %+v", rep.Files)
	}
	if rep.Outcome != store.OutcomeUnchanged {
		t.Fatalf("结论不对: %+v", rep)
	}
	// 指纹文件按分支上发布着的文件算，所以两个沿用的文件也有指纹。
	names, _ := readFingerprints(t, f.sec.FingerprintsPath)
	if len(names) != 6 {
		t.Fatalf("指纹文件里应当有 6 个文件，得到 %v", names)
	}
}

// 签名脚本在密钥文件不存在时会在那个位置新生成一把密钥来签名。所以组件在运行脚本以前先检查密钥文件：
// 没有给位置、文件不存在、不是普通文件时不运行脚本，签名文件沿用上一批，结果里写明原因；原因里不带路径
// （架构会话第 27 条第四节）。其余的文件照常处理。
func TestRunExportChecksSigningKeyBeforeScript(t *testing.T) {
	cases := []struct {
		name   string
		key    func(f *exportFixture) string
		reason string
	}{
		{"没有给位置", func(f *exportFixture) string { return "" }, "没有给出签名私钥文件的位置"},
		{"文件不存在", func(f *exportFixture) string { return filepath.Join(f.dir, "none", "key.pem") }, "签名私钥文件不存在"},
		{"不是普通文件", func(f *exportFixture) string { return f.dir }, "签名私钥文件不是普通文件"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newExportFixture(t)
			f.cfg.Export.IncludeWheels = true
			f.sec.BrewJWSPrivateKey = c.key(f)
			st := mustOpen(t, f.p)
			seedFromSamples(t, st)
			st.Close()
			rep, err := f.run(t, ExportOptions{})
			if err != nil {
				t.Fatalf("导出出错: %v", err)
			}
			if rep.JWS != "skipped: "+c.reason {
				t.Fatalf("签名文件的来历不对: %q", rep.JWS)
			}
			if f.jwsRuns != 0 {
				t.Fatalf("密钥文件不能用时不应当运行签名脚本，运行了 %d 次", f.jwsRuns)
			}
			if fr := rep.Files[catalog.BrewJWS]; fr.State != "unchanged" {
				t.Fatalf("签名文件应当沿用上一批: %+v", fr)
			}
			if rep.Manifest != "generated" || rep.Pushed {
				t.Fatalf("其余各项照常处理；这一批没有变化，不推送: %+v", rep)
			}
		})
	}
}

// 密钥文件能用时才运行签名脚本，并且只运行一次。
func TestRunExportRunsSigningScriptWithUsableKey(t *testing.T) {
	f := newExportFixture(t)
	st := mustOpen(t, f.p)
	seedFromSamples(t, st)
	st.Close()
	rep, err := f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("导出出错: %v", err)
	}
	if rep.JWS != "generated" || f.jwsRuns != 1 {
		t.Fatalf("密钥文件能用时应当运行一次签名脚本: %q，运行了 %d 次", rep.JWS, f.jwsRuns)
	}
}

func mustOpen(t *testing.T, p Paths) *store.Store {
	t.Helper()
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// 来源表一行都没有的清单不生成：上一批有这个文件就沿用，没有就记为 missing 并写明原因。
// 2026-12-21 在测试机上第一次试运行时，还没有运行过 support，export 把 packages 为 null 的
// python-status.json.gz 写了出来，被格式核对拦下、整件事出错。
func TestRunExportEmptySourceKeepsPrevious(t *testing.T) {
	f := newExportFixture(t)
	f.cfg.Export.IncludeWheels = true
	// 不往库里写任何一行：四张来源表与 wheel 的来源都是空的。
	rep, err := f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("导出出错: %v", err)
	}
	lists := []string{catalog.PythonStatus, catalog.PythonPackages, catalog.NpmPackages, catalog.ConanPackages}
	for _, name := range lists {
		fr := rep.Files[name]
		if fr.State != "unchanged" || fr.Reason != "来源表没有行" || fr.Rows != 0 {
			t.Fatalf("%s 应当沿用上一批并写明原因: %+v", name, fr)
		}
	}
	if fr := rep.Files[catalog.PythonWheels]; fr.State != "missing" || fr.Reason != "来源表没有行" {
		t.Fatalf("python-wheels.json.gz 上一批里没有，应当记为 missing 并写明原因: %+v", fr)
	}
	if rep.Outcome != store.OutcomeUnchanged || len(rep.Changed) != 0 || rep.Pushed || rep.Commit != "" {
		t.Fatalf("空的来源表不能换掉任何文件: %+v", rep)
	}
	if rep.Manifest != "generated" || rep.JWS != "generated" {
		t.Fatalf("两个脚本不受来源表影响: %q %q", rep.Manifest, rep.JWS)
	}
	names, _ := readFingerprints(t, f.sec.FingerprintsPath)
	if len(names) != 6 {
		t.Fatalf("指纹文件里应当只有发布着的 6 个文件，得到 %v", names)
	}
}

func TestPushDataNeedsTokenForHTTP(t *testing.T) {
	dir := t.TempDir()
	_, err := pushData(dir, config.Export{RepoURL: "https://example.invalid/x.git", Branch: "data"}, config.Secrets{},
		[]string{"manifest.json"}, "2026-12-21T00:00:00Z")
	if err == nil || !strings.Contains(err.Error(), "OHPCD_GIT_PUSH_TOKEN") {
		t.Fatalf("仓库地址是 https 而没有令牌时应当报错，得到 %v", err)
	}
}

func TestWriteFingerprintsStates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fp", "fingerprints.json")
	doc := func(at, sha string) []byte {
		return []byte(fmt.Sprintf(`{"generated_at":%q,"repo":"a/b","files":{"manifest.json":{"blob_sha":%q,"bytes":2}}}`, at, sha))
	}
	if s, err := writeFingerprints("", doc("t1", "1")); err != nil || s != "skipped: 没有给出指纹文件的位置" {
		t.Fatalf("没有给出位置时应当跳过: %q %v", s, err)
	}
	if s, err := writeFingerprints(path, doc("t1", "1")); err != nil || s != "written" {
		t.Fatalf("第一次应当写出: %q %v", s, err)
	}
	if s, err := writeFingerprints(path, doc("t2", "1")); err != nil || s != "unchanged" {
		t.Fatalf("指纹没有变时不应当重写: %q %v", s, err)
	}
	if s, err := writeFingerprints(path, doc("t3", "9")); err != nil || s != "written" {
		t.Fatalf("指纹变了应当重写: %q %v", s, err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"blob_sha":"9"`) {
		t.Fatalf("重写以后的内容不对: %s", data)
	}
}

// 只生成、不推送时组件不是发布者：不写网关读的指纹文件（环境变量 DISCOVERY_FINGERPRINTS_PATH 指到的文件），
// 指纹写在数据目录里；brew 这件事写在数据目录里的配方清单，生成签名文件时先用它。
// 这一次导出会推送时才写网关读的那一份（架构会话第 22 条第二节第 1 点）。
func TestRunExportNoPushKeepsGatewayFileUnwritten(t *testing.T) {
	f := newExportFixture(t)
	st, err := OpenStore(f.p)
	if err != nil {
		t.Fatal(err)
	}
	seedFromSamples(t, st)
	st.Close()
	gateway := f.sec.FingerprintsPath
	dataCopy := filepath.Join(f.p.DataDir, dataFingerprintsName)
	if _, err := os.Stat(gateway); !os.IsNotExist(err) {
		t.Fatalf("测试开始时网关读的文件应当还不存在：%v", err)
	}
	// brew 这件事在不推送时写在数据目录里的配方清单。
	dataManifest := filepath.Join(f.p.DataDir, dataBrewManifestName)
	if err := os.WriteFile(dataManifest, []byte("[]\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. 设置里 export.push 为假：指纹写在数据目录里，网关读的文件不写。
	push := false
	f.cfg.Export.Push = &push
	rep, err := f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("不推送的导出出错: %v", err)
	}
	if rep.Pushed || rep.Fingerprints != "written" {
		t.Fatalf("不推送的导出的结果不对: %+v", rep)
	}
	if _, err := os.Stat(gateway); !os.IsNotExist(err) {
		t.Fatalf("不推送时不应写网关读的指纹文件，检查 %s 得到 %v", gateway, err)
	}
	names, _ := readFingerprints(t, dataCopy)
	if len(names) != 6 {
		t.Fatalf("数据目录里的指纹文件应当有 6 个文件，得到 %v", names)
	}
	if len(f.jwsSources) != 1 || f.jwsSources[0] != dataManifest {
		t.Fatalf("不推送时生成签名文件应当先用数据目录里的配方清单，得到 %v", f.jwsSources)
	}

	// 2. 设置里推送、这一次带了 --no-push：仍然不写网关读的文件；数据目录里的指纹没有变，不重写。
	cfgPush := true
	f.cfg.Export.Push = &cfgPush
	before, _ := os.ReadFile(dataCopy)
	info, _ := os.Stat(dataCopy)
	rep, err = f.run(t, ExportOptions{NoPush: true})
	if err != nil {
		t.Fatalf("带 --no-push 的导出出错: %v", err)
	}
	if rep.Fingerprints != "unchanged" {
		t.Fatalf("指纹没有变，数据目录里的指纹文件不应重写: %+v", rep)
	}
	if now, _ := os.Stat(dataCopy); !now.ModTime().Equal(info.ModTime()) || string(before) != string(mustRead(t, dataCopy)) {
		t.Fatal("指纹没有变，数据目录里的指纹文件却被重写了")
	}
	if _, err := os.Stat(gateway); !os.IsNotExist(err) {
		t.Fatalf("带 --no-push 时不应写网关读的指纹文件，检查 %s 得到 %v", gateway, err)
	}
	if len(f.jwsSources) != 2 || f.jwsSources[1] != f.cfg.Export.BrewManifest {
		t.Fatalf("设置里推送时生成签名文件应当用设置里的配方清单，得到 %v", f.jwsSources)
	}

	// 3. 设置里推送、这一次没有带 --no-push：写网关读的那一份，文件与指纹和数据目录里的那一份相同（生成时间不算）。
	rep, err = f.run(t, ExportOptions{})
	if err != nil {
		t.Fatalf("推送的导出出错: %v", err)
	}
	if rep.Fingerprints != "written" {
		t.Fatalf("第一次写网关读的指纹文件应当是写出: %+v", rep)
	}
	gotNames, gotFiles := readFingerprints(t, gateway)
	wantNames, wantFiles := readFingerprints(t, dataCopy)
	if !reflect.DeepEqual(gotNames, wantNames) || !reflect.DeepEqual(gotFiles, wantFiles) {
		t.Fatalf("网关读的指纹文件与数据目录里的不相同：\n%v %v\n%v %v", gotNames, gotFiles, wantNames, wantFiles)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
