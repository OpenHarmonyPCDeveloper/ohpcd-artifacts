package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/catalog"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/contract"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// export 这件事：从自己的库生成发布集。数据有变化的文件才换，有文件换了才推送 distro 仓库的 data 分支，
// 指纹变了才重写指纹文件（《制品采集独立化 设计》第 5.2 节、第 7 节）。
//
// 上一批的文件从组件自己的检出里读（远端 data 分支上的内容），不从平台数据库读。

// ExportOptions 是 export 这件事的选项。
type ExportOptions struct {
	NoPush    bool                                                     // 只生成、比较，不推送（切换的第 1 步在测试机上用）
	RunPython func(args []string, timeout time.Duration) commandResult // 运行 distro 仓库里的脚本；省略时真的运行
}

// FileReport 是发布集里一个文件这一次的处理结果。
type FileReport struct {
	Rows    int    `json:"rows,omitempty"`   // 清单的条数（配方清单与签名文件是配方的个数）
	Bytes   int    `json:"bytes"`            // 发布着的字节数
	BlobSHA string `json:"blob_sha"`         // 发布着的 git blob 编号
	State   string `json:"state"`            // changed（这次换了）| added（上一批里没有）| unchanged（沿用上一批）| missing（没有生成出来）
	Reason  string `json:"reason,omitempty"` // 这一批没有生成这个文件的原因（没有生成出来时才有）
}

// ExportReport 是 export 这件事的结果。
type ExportReport struct {
	Outcome      string                `json:"outcome"`          // unchanged（数据没有变）| changed（有变化）
	Changed      []string              `json:"changed"`          // 这次换掉或新加的文件
	Unchanged    []string              `json:"unchanged"`        // 沿用上一批的文件
	Commit       string                `json:"commit,omitempty"` // 推送出去的那次提交
	Pushed       bool                  `json:"pushed"`           // 有没有推送
	Fingerprints string                `json:"fingerprints"`     // 指纹文件：written | unchanged | skipped（原因）
	Manifest     string                `json:"manifest"`         // manifest.json 是怎样得到的
	JWS          string                `json:"jws"`              // brew 签名文件是怎样得到的
	Files        map[string]FileReport `json:"files"`            // 每个文件的处理结果
}

// exportFile 是这一次生成出来的一个文件。
type exportFile struct {
	name    string
	content []byte
	rows    int
	how     string // manifest.json 与签名文件的来历
}

// publishedOrder 是发布集里文件的顺序，也是指纹文件里键的顺序（与现在相同）。新文件排在最后。
func publishedOrder(includeWheels bool) []string {
	order := []string{catalog.PythonStatus, catalog.PythonPackages, catalog.NpmPackages, catalog.ConanPackages, catalog.Manifest, catalog.BrewJWS}
	if includeWheels {
		order = append(order, catalog.PythonWheels)
	}
	return order
}

// RunExport 做一次 export 这件事。设置里 export.push 为假、或命令行给了 --no-push 时只生成、比较，不推送，
// 也不写网关读的指纹文件（指纹写在数据目录里的 fingerprints.json）。
func RunExport(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts ExportOptions, log *slog.Logger) (ExportReport, error) {
	opts.NoPush = opts.NoPush || !cfg.Export.PushEnabled()
	var report ExportReport
	err := WithRun(ctx, p, "export", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		rep, inputs, outputs, err := export(ctx, cfg, sec, p, opts, st, log)
		report = rep
		return Outcome{Result: rep, Inputs: inputs, Outputs: outputs, Verdict: rep.Outcome}, err
	})
	if report.Files == nil {
		report.Files = map[string]FileReport{}
	}
	return report, err
}

func export(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts ExportOptions, st *store.Store, log *slog.Logger) (report ExportReport, inputs, outputs map[string]string, err error) {
	ex := cfg.Export
	report = ExportReport{Changed: []string{}, Unchanged: []string{}, Files: map[string]FileReport{}}
	inputs, outputs = map[string]string{}, map[string]string{}
	order := publishedOrder(ex.IncludeWheels)

	// 1. 组件自己的检出：第一次是克隆，之后取回并重置到远端的 data 分支。上一批的文件从这里读。
	co := ex.CheckoutDir
	if err := prepareCheckout(ex); err != nil {
		return report, inputs, outputs, err
	}
	previous, err := readPublished(co, ex.Branch, order)
	if err != nil {
		return report, inputs, outputs, err
	}

	// 2. 生成这一批的文件。
	built := map[string]exportFile{}
	notBuilt := map[string]string{} // 这一批没有生成的文件 → 原因
	generatedAt := store.UTC(time.Now())
	staging := filepath.Join(p.DataDir, "export-staging")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return report, inputs, outputs, err
	}
	type listSpec struct{ name, kind, eco, table string }
	for _, spec := range []listSpec{
		{catalog.PythonStatus, "status", "python", ""},
		{catalog.PythonPackages, "packages", "python", "py_packages"},
		{catalog.NpmPackages, "packages", "node", ""},
		{catalog.ConanPackages, "status", "c-cpp", "reg_packages"},
	} {
		var packages any
		var rows int
		switch spec.name {
		case catalog.PythonStatus:
			e, err := catalog.BuildPythonStatus(ctx, st)
			if err != nil {
				return report, inputs, outputs, err
			}
			packages, rows = e, len(e)
			// 三种状态各有多少个包（按包名数，与网站支持列表接口的 stats 相同），记在运行日志里。
			c := catalog.StatusCounts(e)
			log.Info("python-status 三种状态的包数", "adapted", c[catalog.StatusAdapted],
				"pure_python", c[catalog.StatusPurePython], "in_progress", c[catalog.StatusInProgress])
		case catalog.NpmPackages:
			e, err := catalog.BuildNpm(ctx, st)
			if err != nil {
				return report, inputs, outputs, err
			}
			packages, rows = e, len(e)
		default:
			e, err := catalog.BuildNameVersions(ctx, st, spec.table)
			if err != nil {
				return report, inputs, outputs, err
			}
			packages, rows = e, len(e)
		}
		if rows == 0 {
			// 来源表一行都没有：这件事还没有运行过，或者运行失败了。空的清单不能换掉发布着的清单，
			// 所以这一批不生成这个文件，上一批的文件照旧（2026-12-21 在测试机上第一次试运行时发现）。
			notBuilt[spec.name] = "来源表没有行"
			log.Warn("清单的来源表没有行，这一批不生成这个文件", "file", spec.name)
			continue
		}
		doc := catalog.Doc{SchemaVersion: 1, GeneratedAt: generatedAt, Kind: spec.kind, Ecosystem: spec.eco,
			RowsTotal: rows, Packages: packages, Note: catalog.Note}
		content, err := catalogEncode(doc)
		if err != nil {
			return report, inputs, outputs, err
		}
		built[spec.name] = exportFile{name: spec.name, content: content, rows: rows}
	}
	if ex.IncludeWheels {
		doc, err := catalog.BuildWheels(ctx, st)
		if err != nil {
			return report, inputs, outputs, err
		}
		doc.GeneratedAt = generatedAt
		if len(doc.Packages) == 0 {
			notBuilt[catalog.PythonWheels] = "来源表没有行"
			log.Warn("清单的来源表没有行，这一批不生成这个文件", "file", catalog.PythonWheels)
		} else {
			slices.SortFunc(doc.Packages, func(a, b catalog.WheelsEntry) int {
				if c := strings.Compare(a.Name, b.Name); c != 0 {
					return c
				}
				return strings.Compare(a.Version, b.Version)
			})
			for i := range doc.Packages {
				slices.SortFunc(doc.Packages[i].Extra.Wheels, func(a, b catalog.WheelItem) int { return strings.Compare(a.Filename, b.Filename) })
				slices.Sort(doc.Packages[i].Extra.Runtimes)
			}
			content, err := catalogEncode(doc)
			if err != nil {
				return report, inputs, outputs, err
			}
			built[catalog.PythonWheels] = exportFile{name: catalog.PythonWheels, content: content, rows: doc.RowsTotal}
		}
	}

	// manifest.json：调用 distro 仓库里的脚本（脚本把文件写进它所在的仓库）。
	run := opts.RunPython
	if run == nil {
		run = defaultRunner
	}
	res := run([]string{ex.Python, filepath.Join(ex.DistroDir, "tools", "gen_manifest.py")}, 120*time.Second)
	report.Manifest = "generated"
	if res.ExitCode != 0 {
		report.Manifest = "skipped: " + manifestSkipReason(res)
	} else if content, err := os.ReadFile(filepath.Join(ex.DistroDir, "manifest.json")); err != nil {
		report.Manifest = "skipped: 脚本没有写出 manifest.json"
	} else {
		built[catalog.Manifest] = exportFile{name: catalog.Manifest, content: content, rows: manifestRows(content)}
	}

	// brew 签名文件：调用 distro 仓库里的脚本，输入是 brew 这件事写出的配方清单（没有时用配方仓库自带的）。
	// 并行运行期间（设置里 export.push 为假）brew 这件事把清单写在数据目录里（见 RunBrew），先读那一份。
	source := ""
	candidates := []string{ex.BrewManifest, ex.BrewManifest2}
	if !ex.PushEnabled() {
		candidates = append([]string{filepath.Join(p.DataDir, dataBrewManifestName)}, candidates...)
	}
	for _, cand := range candidates {
		if pathExists(cand) {
			source = cand
			break
		}
	}
	report.JWS = "generated"
	keyProblem := brewJWSKeyProblem(sec.BrewJWSPrivateKey)
	switch {
	case source == "":
		report.JWS = "skipped: 没有配方清单"
	case keyProblem != nil:
		// 签名脚本在密钥文件不存在时会在那个位置新生成一把密钥来签名，这样的签名读的一方核对不过。
		// 所以密钥文件不在、或者打不开时不运行脚本，签名文件沿用上一批（架构会话第 27 条第四节）。
		report.JWS = "skipped: " + keyProblem.Error()
		log.Warn("签名私钥文件不能用，不运行签名脚本", "reason", keyProblem.Error())
	default:
		outPath := filepath.Join(staging, catalog.BrewJWS)
		res := run([]string{ex.Python, filepath.Join(ex.DistroDir, "tools", "gen_brew_jws.py"), "--manifest", source, "--out", outPath}, 60*time.Second)
		if res.ExitCode != 0 {
			report.JWS = "skipped: " + manifestSkipReason(res)
		} else if content, err := os.ReadFile(outPath); err != nil {
			report.JWS = "skipped: 脚本没有写出签名文件"
		} else {
			built[catalog.BrewJWS] = exportFile{name: catalog.BrewJWS, content: content, rows: jwsRows(content)}
		}
	}

	// 3. 逐个文件与上一批比较。没有变的沿用上一批的文件；有变的写进检出的 catalog/ 目录。
	catalogDir := filepath.Join(co, "catalog")
	for _, name := range order {
		prev := previous[name]
		file, ok := built[name]
		state := ""
		switch {
		case !ok:
			state = "missing"
			if len(prev.content) > 0 {
				state = "unchanged"
			}
		case len(prev.content) == 0:
			state = "added"
		default:
			same, err := catalog.SameBatch(name, prev.content, file.content)
			if err != nil {
				return report, inputs, outputs, err
			}
			if same {
				state = "unchanged"
			} else {
				state = "changed"
			}
		}
		if digest, err := catalog.ContentDigest(name, file.content); err == nil && digest != "" {
			inputs[name] = digest
		}
		switch state {
		case "unchanged":
			report.Unchanged = append(report.Unchanged, name)
		case "missing":
			log.Warn("发布集里缺一个文件：这一批没有生成出来，上一批里也没有", "file", name)
		default:
			if err := os.MkdirAll(catalogDir, 0o755); err != nil {
				return report, inputs, outputs, err
			}
			if err := os.WriteFile(filepath.Join(catalogDir, name), file.content, 0o644); err != nil {
				return report, inputs, outputs, fmt.Errorf("写 %s: %w", name, err)
			}
			report.Changed = append(report.Changed, name)
		}
		report.Files[name] = FileReport{Rows: file.rows, State: state, Reason: notBuilt[name]}
	}

	// 4. 推送之前核对这一批：每个文件都要合乎《制品数据发布格式 约定》，不合就停下来，不推送。
	for _, name := range order {
		d := contract.Load(catalogDir, name)
		if strings.HasPrefix(d.Err, "读取失败") {
			continue // 上面已经记成 missing
		}
		if v := contract.Check(name, d); len(v.Problems) > 0 {
			return report, inputs, outputs, fmt.Errorf("%s 不合约定，不推送：%s", name, strings.Join(v.Problems, "；"))
		}
	}

	// 5. 有文件换了才提交、推送。
	if len(report.Changed) > 0 && !opts.NoPush {
		commit, err := pushData(co, ex, sec, report.Changed, generatedAt)
		if err != nil {
			return report, inputs, outputs, err
		}
		report.Commit, report.Pushed = commit, true
	}
	report.Outcome = store.OutcomeUnchanged
	if len(report.Changed) > 0 {
		report.Outcome = store.OutcomeChanged
	}

	// 6. 指纹：按分支上发布着的文件算。指纹变了才重写指纹文件。
	for _, name := range order {
		if report.Files[name].State == "missing" {
			continue
		}
		sha, err := gitx(co, time.Minute, "rev-parse", "HEAD:catalog/"+name)
		if err != nil {
			return report, inputs, outputs, err
		}
		size, err := gitx(co, time.Minute, "cat-file", "-s", "HEAD:catalog/"+name)
		if err != nil {
			return report, inputs, outputs, err
		}
		f := report.Files[name]
		f.BlobSHA, f.Bytes = strings.TrimSpace(sha), atoi(strings.TrimSpace(size))
		report.Files[name] = f
		outputs[name] = f.BlobSHA
	}
	fpDoc := fingerprintsDoc(ex.RepoSlug, generatedAt, order, report.Files)
	outputs["fingerprints"] = contract.SHA256Hex(fpDoc)
	// 指纹文件是网关读的，发现文档按它生成；它描述的是 data 分支上发布着的文件。这一次导出会推送时组件是发布者，
	// 才写网关读的那一份（环境变量 DISCOVERY_FINGERPRINTS_PATH 指到的文件）。只生成、不推送时（设置里 export.push 为假，
	// 或命令行给了 --no-push）data 分支还是旧的导出在推送，指纹文件也由它写；组件把指纹写在数据目录里留着比对
	//（架构会话第 22 条第二节第 1 点）。
	fpPath := filepath.Join(p.DataDir, dataFingerprintsName)
	if !opts.NoPush {
		fpPath = sec.FingerprintsPath
	}
	report.Fingerprints, err = writeFingerprints(fpPath, fpDoc)
	if err != nil {
		return report, inputs, outputs, err
	}
	log.Info("导出完成", "outcome", report.Outcome, "changed", strings.Join(report.Changed, ","),
		"pushed", report.Pushed, "fingerprints", report.Fingerprints, "fingerprints_file", fpPath)
	return report, inputs, outputs, nil
}

// 并行运行期间（设置里 export.push 为假，或这一次导出带了 --no-push）组件不是发布者，网关读的两个文件
// （指纹文件、配方清单）由旧的导出写着。组件把它们写在数据目录里的这两个文件里，留着比对（架构会话第 22 条第二节第 1 点）。
const (
	dataFingerprintsName = "fingerprints.json"
	dataBrewManifestName = "brew-manifest.json"
)

// catalogEncode 把一份清单写成紧凑的 JSON（键按字符顺序，与现在发布的文件相同），再用固定的方式压缩。
func catalogEncode(doc any) ([]byte, error) {
	raw, err := jsonorder.EncodeSorted(doc)
	if err != nil {
		return nil, err
	}
	return catalog.Gzip(raw)
}

// brewJWSKeyProblem 检查签名脚本要用的密钥文件：给了位置、是普通文件、能打开；都满足时返回 nil。
// 原因的文字里不写路径。
func brewJWSKeyProblem(path string) error {
	if path == "" {
		return errors.New("没有给出签名私钥文件的位置")
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errors.New("签名私钥文件不存在")
		}
		return fmt.Errorf("签名私钥文件不能查看（%v）", errnoText(err))
	}
	if !info.Mode().IsRegular() {
		return errors.New("签名私钥文件不是普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("签名私钥文件打不开（%v）", errnoText(err))
	}
	f.Close()
	return nil
}

// errnoText 取文件操作出错时系统的原因（例如 permission denied），不带路径。
func errnoText(err error) string {
	if u := errors.Unwrap(err); u != nil {
		return u.Error()
	}
	return "原因不明"
}

func manifestSkipReason(res commandResult) string {
	if res.TimedOut {
		return "脚本到时间没有结束"
	}
	if text := snippet(res.Stderr, 120); text != "" {
		return text
	}
	if text := snippet(res.Stdout, 120); text != "" {
		return text
	}
	return fmt.Sprintf("退出码 %d", res.ExitCode)
}

// manifestRows 数 manifest.json 里的包有几个。
func manifestRows(content []byte) int {
	var doc struct {
		Packages map[string]json.RawMessage `json:"packages"`
	}
	if json.Unmarshal(content, &doc) != nil {
		return 0
	}
	return len(doc.Packages)
}

// jwsRows 数 brew 签名文件的 payload 里有几个配方。
func jwsRows(content []byte) int {
	var doc struct {
		Payload string `json:"payload"`
	}
	if json.Unmarshal(content, &doc) != nil {
		return 0
	}
	var list []json.RawMessage
	if json.Unmarshal([]byte(doc.Payload), &list) != nil {
		return 0
	}
	return len(list)
}

// prepareCheckout 准备组件自己的检出：第一次是克隆（只取 data 分支），之后取回并重置到远端的 data 分支。
// 只在组件自己的检出里操作，不动 /opt/ohpcd-distro。
func prepareCheckout(ex config.Export) error {
	co := ex.CheckoutDir
	if !pathExists(filepath.Join(co, ".git")) {
		if err := os.MkdirAll(filepath.Dir(co), 0o755); err != nil {
			return err
		}
		if _, err := gitx("", 5*time.Minute, "clone", "--quiet", "--branch", ex.Branch, "--single-branch", ex.RepoURL, co); err != nil {
			return fmt.Errorf("克隆 distro 仓库的 %s 分支: %w", ex.Branch, err)
		}
		if _, err := gitx(co, time.Minute, "config", "core.autocrlf", "false"); err != nil {
			return err
		}
	}
	if _, err := gitx(co, 2*time.Minute, "fetch", "--quiet", "origin", ex.Branch); err != nil {
		return err
	}
	if _, err := gitx(co, time.Minute, "checkout", "--quiet", ex.Branch); err != nil {
		return err
	}
	if _, err := gitx(co, time.Minute, "reset", "--quiet", "--hard", "origin/"+ex.Branch); err != nil {
		return err
	}
	return nil
}

// publishedFile 是上一批发布集里的一个文件。
type publishedFile struct {
	sha     string
	content []byte
}

// readPublished 读取远端 data 分支上 catalog/ 目录里这一批涉及的文件。
func readPublished(co, branch string, names []string) (map[string]publishedFile, error) {
	out := map[string]publishedFile{}
	listing, err := gitx(co, time.Minute, "ls-tree", "origin/"+branch, "catalog/")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(listing, "\n") {
		parts := strings.Fields(line)
		if len(parts) < 4 {
			continue
		}
		name := strings.TrimPrefix(parts[3], "catalog/")
		if !slices.Contains(names, name) {
			continue
		}
		content, err := gitx(co, time.Minute, "cat-file", "blob", parts[2])
		if err != nil {
			return nil, err
		}
		out[name] = publishedFile{sha: parts[2], content: []byte(content)}
	}
	return out, nil
}

// pushData 把换掉的文件提交并推送到 data 分支，返回提交的编号。
// 推送的令牌不写进命令的参数：git 的凭据助手从环境变量 OHPCD_GIT_PUSH_TOKEN 里取。
func pushData(co string, ex config.Export, sec config.Secrets, changed []string, generatedAt string) (string, error) {
	if strings.HasPrefix(ex.RepoURL, "http") && sec.GitPushToken == "" {
		return "", fmt.Errorf("推送 %s 的令牌没有配置（OHPCD_GIT_PUSH_TOKEN），这一次没有推送", ex.Branch)
	}
	names := slices.Clone(changed)
	slices.Sort(names)
	args := []string{"add", "--"}
	for _, n := range names {
		args = append(args, "catalog/"+n)
	}
	if _, err := gitx(co, time.Minute, args...); err != nil {
		return "", err
	}
	message := fmt.Sprintf("data: %s @ %s", strings.Join(names, ", "), generatedAt)
	authorName, authorEmail := ex.CommitName, ex.CommitEmail
	if authorName == "" || authorEmail == "" {
		// 没有设置提交人时用默认的机器人身份，不让 git 去猜。
		def := config.Default().Export
		if authorName == "" {
			authorName = def.CommitName
		}
		if authorEmail == "" {
			authorEmail = def.CommitEmail
		}
	}
	if _, err := gitx(co, time.Minute, "-c", "user.name="+authorName, "-c", "user.email="+authorEmail,
		"commit", "--quiet", "-m", message); err != nil {
		return "", err
	}
	commit, err := gitx(co, time.Minute, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	helper := `!f() { echo username=oauth2; echo "password=$OHPCD_GIT_PUSH_TOKEN"; }; f`
	_, err = gitx(co, 5*time.Minute, "-c", "credential.helper=", "-c", "credential.helper="+helper,
		"push", "--quiet", "origin", ex.Branch+":"+ex.Branch)
	if err != nil {
		return "", fmt.Errorf("推送到 %s 分支: %w", ex.Branch, err)
	}
	return strings.TrimSpace(commit), nil
}

// fingerprintsDoc 生成指纹文件的内容。键的顺序与现在相同：四个清单、manifest.json、签名文件，新文件排在最后。
func fingerprintsDoc(repo, generatedAt string, order []string, files map[string]FileReport) []byte {
	doc := jsonorder.New()
	doc.Set("generated_at", generatedAt)
	doc.Set("repo", repo)
	entries := jsonorder.New()
	for _, name := range order {
		f := files[name]
		if f.BlobSHA == "" {
			continue
		}
		e := jsonorder.New()
		e.Set("blob_sha", f.BlobSHA)
		e.Set("bytes", f.Bytes)
		entries.Set(name, e)
	}
	doc.Set("files", entries)
	return jsonorder.EncodeCompact(doc)
}

// writeFingerprints 把指纹写进指纹文件。指纹没有变时不重写（文件的修改时间不变，网关不会重新生成发现文档）。
func writeFingerprints(path string, doc []byte) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "skipped: 没有给出指纹文件的位置", nil
	}
	if old, err := os.ReadFile(path); err == nil && sameFingerprints(old, doc) {
		return "unchanged", nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, doc, 0o644); err != nil {
		return "", fmt.Errorf("写指纹文件: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", fmt.Errorf("指纹文件换不成新的: %w", err)
	}
	return "written", nil
}

// sameFingerprints 报告已有的指纹文件与新内容的 files 部分是不是相同（生成时间不算）。
func sameFingerprints(old, next []byte) bool {
	load := func(data []byte) map[string]any {
		var doc map[string]any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&doc); err != nil {
			return nil
		}
		return doc
	}
	a, b := load(old), load(next)
	return a != nil && b != nil && reflect.DeepEqual(a["files"], b["files"]) && a["repo"] == b["repo"]
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}
