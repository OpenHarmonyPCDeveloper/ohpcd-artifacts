// Package jobs 是组件做的几件事：采集、导出、比对。每个函数对应一个子命令。
//
// 每件事的写法相同：先给这件事加锁（同一件事同一时间只跑一个），在自己的库里记一次运行，
// 做完后把结果记回去，并更新状态文件。
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/pipindex"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// ErrAlreadyRunning 表示这件事已有一个运行在进行，这次没有做。
var ErrAlreadyRunning = errors.New("这件事已有运行在进行")

// ErrRegistryAuth 表示制品仓的认证失败：令牌没有配置，或者已经过期、不正确（接口回答 401、403）。
// 流水线按它判断制品仓的清单这一步停下了、这一期不建 Release；进程的退出码是 4（见 ExitCode）。
var ErrRegistryAuth = errors.New("制品仓的认证失败")

// RegistryOptions 是 registry 这件事可调的项。
type RegistryOptions struct {
	Only         []string // 只处理这些项：仓库名（如 pypi）按定时运行的方式同步整个仓库；「仓库名/包名」（如 pypi/numpy）只采集这一个包。空表示设置文件里的全部仓库
	SkipFiles    bool     // 不取文件列表页
	RefetchFiles bool     // 标签没有变的包也重新取文件列表页
}

// MaxPackageItems 是一次运行里「仓库名/包名」这样的项最多有几个。
const MaxPackageItems = 500

// onlyTarget 是 Only 解析出来的两类项。
type onlyTarget struct {
	registries []string      // 要整个同步的仓库，按设置文件里的顺序
	packages   []packageItem // 只采集的包，按给出的顺序，不重复
}

// packageItem 是「仓库名/包名」的一项。
type packageItem struct{ slug, name string }

// parseOnly 解析 Only 的每一项。不认识的仓库、空的包名、包多于 MaxPackageItems 个时返回错误（控制接口按 400 回答）。
func parseOnly(only, known []string) (onlyTarget, error) {
	var t onlyTarget
	seenReg := map[string]bool{}
	// 先按设置文件里的顺序收仓库名。
	for _, k := range known {
		if slices.Contains(only, k) {
			t.registries = append(t.registries, k)
			seenReg[k] = true
		}
	}
	seenPkg := map[packageItem]bool{}
	for _, item := range only {
		item = strings.TrimSpace(item)
		if item == "" || seenReg[item] {
			continue
		}
		slug, name, _ := strings.Cut(item, "/")
		if !slices.Contains(known, slug) {
			return t, fmt.Errorf("only 里的 %q 不认识：仓库 %s 没有配置", item, slug)
		}
		if name == "" || strings.Contains(name, "/") {
			return t, fmt.Errorf("only 里的 %q 不认识：要写成「仓库名/包名」", item)
		}
		it := packageItem{slug: slug, name: name}
		if !seenPkg[it] {
			seenPkg[it] = true
			t.packages = append(t.packages, it)
		}
	}
	if len(t.packages) > MaxPackageItems {
		return t, fmt.Errorf("一次最多只采集 %d 个包，给了 %d 个", MaxPackageItems, len(t.packages))
	}
	return t, nil
}

// FilesStats 是取文件列表页这一步的统计。
type FilesStats struct {
	Checked     int      `json:"checked"`                // 取了页面的包数
	Skipped     int      `json:"skipped"`                // 标签没有变、沿用上一轮文件的包数
	Failed      int      `json:"failed"`                 // 页面没取到的包数
	FailedNames []string `json:"failed_names,omitempty"` // 没取到的包名（最多列 50 个）
	WithoutTag  int      `json:"without_tag"`            // 文件名里的版本对不上任何版本标签的文件数
}

// SizesStats 是取文件大小这一步的统计（架构会话第 52 条、第 53 条）。
type SizesStats struct {
	Fetched      int      `json:"fetched"`                // 取到的版本数
	NotFound     int      `json:"not_found"`              // 接口回答 404 的版本数
	Failed       int      `json:"failed"`                 // 别的失败的版本数（接口回答 401、403 或别的状态码、超时、重试后仍是 5xx、应答读不出来、没有 files）
	UnknownFiles int      `json:"unknown_files"`          // 取到的版本里仍没有大小的文件数（这些版本下一轮再取）
	FailedNames  []string `json:"failed_names,omitempty"` // 没有取到的「包名@版本」与类别（最多列 50 个）
	Stopped      bool     `json:"stopped,omitempty"`      // 连续取不到，这一轮停掉了这一步
}

// RegistryDetails 是 registry 这件事除标准结果以外的细节，记在运行记录里。
type RegistryDetails struct {
	Files           FilesStats   `json:"files"`
	Sizes           SizesStats   `json:"sizes"`
	Counts          *WheelCounts `json:"counts,omitempty"`
	UnnamedVersions int          `json:"unnamed_versions"` // 标签没有名字、没有写成行的个数
	PythonRows      int          `json:"python_rows"`      // 将要写进 python_packages 的行数
	PurgedRows      int          `json:"purged_rows"`      // 按保护规则从平台表的映像里删掉的旧行数
}

// RunRegistry 做一次 registry 这件事：同步制品仓的各个仓库，再取 pypi 包的文件列表页。只写组件自己的库。
// 返回的结果与平台后端现在 cnb-sync 的结果形状相同。
func RunRegistry(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts RegistryOptions, log *slog.Logger) (report map[string]any, details RegistryDetails, err error) {
	return runRegistry(ctx, cfg, sec, p, opts, nil, log)
}

// runRegistry 同 RunRegistry；记下运行的开始以后调用 onStart 一次（可以是空的），控制接口用它拿运行编号。
func runRegistry(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts RegistryOptions,
	onStart func(run *store.Run), log *slog.Logger) (report map[string]any, details RegistryDetails, err error) {
	err = withRun(ctx, p, "registry", log, onStart, func(ctx context.Context, st *store.Store) (Outcome, error) {
		var err error
		var results []cnb.Result
		report, results, err = registry(ctx, cfg, sec, st, opts, &details, log)
		// 制品仓里有的仓同步成功、有的失败时，成功的那些已经写进映像：与旧采集一样，它们照写进平台的表。
		pres, perr := writePlatform(ctx, cfg, sec, st, registryTargets(cfg, sec, opts, results), log)
		return Outcome{Result: report, Details: details}, errors.Join(err, addPlatformResult(report, pres, perr))
	})
	if report == nil {
		report = reportOf(nil)
	}
	return report, details, err
}

// registry 同步各个仓库，返回结果与每个仓库的同步情况（写平台的表时按它决定删不删）。
func registry(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store, opts RegistryOptions, details *RegistryDetails, log *slog.Logger) (map[string]any, []cnb.Result, error) {
	target, err := parseOnly(opts.Only, cfg.Registry.Registries)
	if err != nil {
		return reportOf(nil), nil, err
	}
	targets := cfg.Registry.Registries
	if len(opts.Only) > 0 {
		targets = target.registries
	}
	ccfg := cnb.Config{
		APIBase:  cfg.Registry.APIBase,
		Group:    cfg.Registry.Group,
		WebBase:  cfg.Registry.WebBase,
		Username: firstNonEmpty(sec.RegistryUser, cfg.Registry.Username),
		Token:    sec.RegistryToken,
		PageSize: cfg.Registry.PageSize,
		Timeout:  time.Duration(cfg.Registry.TimeoutSeconds) * time.Second,
	}
	client := cnb.New(ccfg, log)
	defer client.CloseIdleConnections()

	if !client.HasToken() {
		var results []cnb.Result
		for _, slug := range targets {
			results = append(results, cnb.Result{Slug: slug, Type: cnb.TypeOfSlug(slug), Error: "no token configured"})
		}
		for _, it := range target.packages {
			results = append(results, cnb.Result{Slug: it.slug + "/" + it.name, Type: cnb.TypeOfSlug(it.slug), Error: "no token configured"})
		}
		return reportOf(results), results, fmt.Errorf("%w（连续第 %d 次）：令牌没有配置，同步跳过", ErrRegistryAuth, authFailuresInRow(st))
	}

	now := store.UTC(time.Now())
	var results []cnb.Result
	pypiSynced := false
	var listErrs []error // 列包因为别的原因（不是认证）没有取到的仓库
	for _, slug := range targets {
		out, listErr := cnb.SyncRegistry(ctx, client, ccfg, slug, cfg.Registry.DetailThreads)
		if listErr != nil {
			// 列包没有取到：这一个仓库这一轮什么都不写，不拿残缺的清单去删除旧行。
			// 认证的问题（接口回答 401、403：令牌过期或不正确）当场停下，同一个令牌接下去的请求也会被拒绝；
			// 别的原因记下来，其余的仓库照常同步，最后一起报错。
			results = append(results, out.Result)
			if isAuthStatus(listErr) {
				return reportOf(results), results, fmt.Errorf("%w（连续第 %d 次）：制品仓 %s 的包清单没有取到：%v",
					ErrRegistryAuth, authFailuresInRow(st), slug, listErr)
			}
			listErrs = append(listErrs, fmt.Errorf("制品仓 %s 的包清单没有取到：%w", slug, listErr))
			continue
		}
		written, unnamed := 0, 0
		if len(out.Packages) > 0 {
			var err error
			written, unnamed, err = storeRegistry(ctx, st, slug, out, now)
			if err != nil {
				out.Result.Error = "db write failed: " + err.Error()
			}
		}
		out.Result.Written = written
		// 平台表的映像：写入的规则与删除前的保护都照现行的做法。
		purge := false
		for _, p := range cfg.PurgeRegistries(sec) {
			purge = purge || p == slug
		}
		if len(out.Packages) > 0 && out.Result.Error == "" {
			deleted, err := WriteRegistryImage(ctx, st, ccfg, slug, out, purge, now)
			if err != nil {
				out.Result.Error = "db write failed: " + err.Error()
			} else {
				out.Result.Purged, details.PurgedRows = deleted, details.PurgedRows+deleted
			}
		}
		if cnb.TableOfType(out.Result.Type) == "python_packages" {
			details.UnnamedVersions += unnamed
			details.PythonRows += written
			pypiSynced = pypiSynced || len(out.Packages) > 0
		}
		results = append(results, out.Result)
		log.Info("制品仓同步", "registry", slug, "type", out.Result.Type, "pulled", out.Result.Pulled,
			"written", out.Result.Written, "skipped", out.Result.Skipped, "ok", out.Result.OK())
	}
	if len(listErrs) > 0 {
		return reportOf(results), results, errors.Join(listErrs...)
	}

	// 只采集给出的几个包：不扫整个仓库，不删除任何行。
	if len(target.packages) > 0 {
		single := syncPackages(ctx, st, ccfg, client, target.packages, details, log)
		results = append(results, single...)
		for _, r := range single {
			if r.Pulled > 0 && cnb.TableOfType(r.Type) == "python_packages" {
				pypiSynced = true
			}
		}
	}

	if pypiSynced && !opts.SkipFiles {
		// 只给了包、没有给整个仓库时，文件列表页也只取这几个包的。
		var names []string
		if len(opts.Only) > 0 && len(target.registries) == 0 {
			for _, it := range target.packages {
				names = append(names, it.name)
			}
		}
		if err := storeFiles(ctx, cfg, st, opts, names, &details.Files, log); err != nil {
			return reportOf(results), results, err
		}
		// 文件的大小：文件清单写完以后取，一个版本一次。
		if err := fetchFileSizes(ctx, st, client, names, &details.Sizes, cfg.Registry.DetailThreads, log); err != nil {
			return reportOf(results), results, err
		}
	}
	if pypiSynced {
		counts, err := WheelCountsFromStore(ctx, st)
		if err != nil {
			return reportOf(results), results, err
		}
		details.Counts = &counts
	}
	// 版本详情接口的字段形状：记过一次（数据目录里有记录文件）就不再取。
	recordVersionDetailShape(ctx, st, client, log)
	return reportOf(results), results, nil
}

// versionDetailShapeFile 是版本详情接口一个应答的字段形状的记录文件，放在数据目录里。有了它，以后的运行不再取这个接口。
const versionDetailShapeFile = "version-detail-shape.json"

// recordVersionDetailShape 取一次「版本详情」接口（一个包的一个版本的详情），把应答的字段形状（字段名与类型，
// 没有值）记进数据目录里的记录文件，并写一条日志。架构会话第 51 条：看这个接口有没有每个文件自己的时间。
//
// 取哪一个版本：组件库里本平台 wheel 文件最多的那个「包、版本」。接口没有取到时只记一条告警，不写记录文件，
// 下一次运行再取；这一步的任何失败都不影响这一次运行别的结果。
func recordVersionDetailShape(ctx context.Context, st *store.Store, c *cnb.Client, log *slog.Logger) {
	path := filepath.Join(filepath.Dir(st.Path()), versionDetailShapeFile)
	if _, err := os.Stat(path); err == nil {
		return
	} else if !os.IsNotExist(err) {
		log.Warn("版本详情接口的字段形状：看记录文件时出错", "err", err)
		return
	}
	var name, version string
	err := st.DB().QueryRowContext(ctx, `SELECT p.name, f.version
	    FROM registry_files f
	    JOIN registry_packages p ON p.id = f.package_id
	    JOIN registry_versions v ON v.package_id = p.id AND v.name = f.version
	    WHERE p.registry = 'pypi' AND p.listed = 1 AND f.is_ohos_wheel = 1 AND v.name <> '' AND v.name <> 'latest'
	    GROUP BY p.id, f.version
	    ORDER BY count(*) DESC, p.name, f.version LIMIT 1`).Scan(&name, &version)
	if errors.Is(err, sql.ErrNoRows) {
		log.Info("版本详情接口的字段形状：组件库里还没有为本平台编译的 wheel 文件，这次不记")
		return
	} else if err != nil {
		log.Warn("版本详情接口的字段形状：选不了取哪一个版本", "err", err)
		return
	}
	v, err := c.VersionDetail(ctx, "pypi", "pypi", name, version)
	if err != nil {
		log.Warn("版本详情接口的字段形状：没有取到，下一次运行再取", "package", name, "version", version, "err", err)
		return
	}
	shape := cnb.ShapeOf(v)
	data, err := json.MarshalIndent(map[string]any{
		"interface": "版本详情", "recorded_at": store.UTC(time.Now()), "registry": "pypi",
		"package": name, "version": version, "fields": shape,
	}, "", "  ")
	if err != nil {
		log.Warn("版本详情接口的字段形状：写不出记录", "err", err)
		return
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		log.Warn("版本详情接口的字段形状：记录文件没有写成，下一次运行再取", "err", err)
		return
	}
	one, _ := json.Marshal(shape)
	log.Info("版本详情接口应答的字段形状（只有字段名与类型，没有值）", "package", name, "version", version,
		"fields", string(one), "file", path)
}

// reportOf 把各个仓库的结果汇总成与平台后端现在相同形状的结果。
func reportOf(results []cnb.Result) map[string]any {
	ok := true
	totalPulled, totalWritten, totalSkipped, totalPurged := 0, 0, 0, 0
	regs := make([]map[string]any, 0, len(results))
	for _, r := range results {
		if !r.OK() {
			ok = false
		}
		totalPulled += r.Pulled
		totalWritten += r.Written
		totalSkipped += r.Skipped
		totalPurged += r.Purged
		var errText any // 与现在相同：没有错误时这一项是空值
		if r.Error != "" {
			errText = r.Error
		}
		regs = append(regs, map[string]any{
			"slug": r.Slug, "type": r.Type, "pulled": r.Pulled, "written": r.Written, "purged": r.Purged, "error": errText,
		})
	}
	return map[string]any{
		"ok": ok, "total_pulled": totalPulled, "total_written": totalWritten,
		"total_skipped": totalSkipped, "total_purged": totalPurged, "registries": regs,
	}
}

// isAuthStatus 报告列包出的错误是不是接口回答了 401、403：令牌过期或者不正确。
func isAuthStatus(err error) bool {
	var se cnb.StatusError
	return errors.As(err, &se) && (se.Code == http.StatusUnauthorized || se.Code == http.StatusForbidden)
}

// authFailuresInRow 数出连这一次在内，registry 连续有几次运行是因为制品仓的认证失败而停下的。
// 前几次记在库里的运行记录里；这一次还没有记进去，所以加一。数不出来时按这一次是第一次处理。
// 流水线的运行摘要里要写出同一个原因连续出现了几期（《制品采集-流水线运行与发布 设计》第 6 节）。
func authFailuresInRow(st *store.Store) int {
	n, err := st.ConsecutiveFailures("registry", ErrRegistryAuth.Error())
	if err != nil {
		return 1
	}
	return n + 1
}

// storeRegistry 把一个仓库同步到的内容写进自己的库。
// 返回将要写进平台表的行数，与标签没有名字、没有写成行的个数。
func storeRegistry(ctx context.Context, st *store.Store, slug string, out cnb.Outcome, now string) (written, unnamed int, err error) {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	// 先把这个仓库里的包都记成「现在不在制品仓里」，下面写到的包再改回来。
	// 这样不依赖时间：两次运行落在同一秒里也不会把已经下架的包当成还在。
	if _, err := tx.ExecContext(ctx, `UPDATE registry_packages SET listed = 0 WHERE registry = ?`, slug); err != nil {
		return 0, 0, err
	}
	for _, p := range out.Packages {
		if p.Name == "" {
			continue
		}
		if _, err := upsertPackage(ctx, tx, slug, p, now); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return rowsOf(slug, out.Result.Type, out.Packages)
}

// upsertPackage 写入或更新一个包与它的版本标签，返回这个包在库里的编号。
// 详情取到了才替换版本标签；没取到时保留上一轮的。
func upsertPackage(ctx context.Context, tx *sql.Tx, slug string, p cnb.Package, now string) (int64, error) {
	const upsertPackage = `INSERT INTO registry_packages
	    (registry, name, listed, description, pull_count, address, tag_total, detail_ok, tags_digest, first_seen, last_seen)
	    VALUES (?, ?, 1, ?, ?, ?, ?, ?, ?, ?, ?)
	    ON CONFLICT(registry, name) DO UPDATE SET
	      listed = 1, description = excluded.description, pull_count = excluded.pull_count, address = excluded.address,
	      tag_total = excluded.tag_total, detail_ok = excluded.detail_ok, tags_digest = excluded.tags_digest,
	      last_seen = excluded.last_seen
	    RETURNING id`
	const deleteVersions = `DELETE FROM registry_versions WHERE package_id = ?`
	const insertVersion = `INSERT INTO registry_versions
	    (package_id, name, push_at, pull_count, pusher, description, first_seen, last_seen, sizes_push_at)
	    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

	description := cnb.AsString(p.Detail["desc"])
	if description == "" {
		description = cnb.AsString(p.ListItem["description"])
	}
	pull, ok := cnb.AsInt(p.Detail["pull_count"])
	if !ok {
		pull, _ = cnb.AsInt(p.ListItem["pull_count"])
	}
	tagTotal, _ := cnb.AsInt(p.Detail["tag_total"])
	detailOK := 0
	if len(p.Detail) > 0 {
		detailOK = 1
	}
	var id int64
	err := tx.QueryRowContext(ctx, upsertPackage, slug, p.Name, description, pull,
		cnb.AsString(p.Detail["address"]), tagTotal, detailOK, cnb.TagsDigest(p.Tags), now, now).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("写入制品仓的包 %s: %w", p.Name, err)
	}
	if len(p.Detail) == 0 {
		return id, nil
	}
	// 版本标签全部换成新的以前，记下每个版本上一次取过大小时的推送时间，换完按版本带回去
	// （取文件大小的那一步靠它判断要不要再取这个版本）。
	sizes, err := sizesPushAtOf(ctx, tx, id)
	if err != nil {
		return 0, fmt.Errorf("替换 %s 的版本标签: %w", p.Name, err)
	}
	if _, err := tx.ExecContext(ctx, deleteVersions, id); err != nil {
		return 0, fmt.Errorf("替换 %s 的版本标签: %w", p.Name, err)
	}
	for _, t := range p.Tags {
		pullTag, _ := cnb.AsInt(t["pull_count"])
		name := cnb.AsString(t["name"])
		var carried any
		if s, ok := sizes[name]; ok {
			carried = s
		}
		if _, err := tx.ExecContext(ctx, insertVersion, id, name,
			cnb.AsString(cnb.AsMap(t["last_pusher"])["push_at"]), pullTag,
			cnb.ExtractPusher(p.Detail, t), cnb.AsString(t["desc"]), now, now, carried); err != nil {
			return 0, fmt.Errorf("写入 %s 的版本标签: %w", p.Name, err)
		}
	}
	return id, nil
}

// sizesPushAtOf 读一个包各个版本标签的 sizes_push_at：版本名 → 推送时间（取过大小才有）。
func sizesPushAtOf(ctx context.Context, tx *sql.Tx, packageID int64) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name, sizes_push_at FROM registry_versions WHERE package_id = ? AND sizes_push_at IS NOT NULL`, packageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var name, at string
		if err := rows.Scan(&name, &at); err != nil {
			return nil, err
		}
		out[name] = at
	}
	return out, rows.Err()
}

// rowsOf 数出一批包将要写进平台表的行数（python_packages 每个版本一行，reg_packages 每个包一行）。
func rowsOf(slug, typ string, pkgs []cnb.Package) (written, unnamed int, err error) {
	if cnb.TableOfType(typ) == "python_packages" {
		rows, n := cnb.PyRows(cnb.Config{}, slug, pkgs)
		return len(rows), n, nil
	}
	for _, p := range pkgs {
		if _, ok := cnb.MapToRegRow(cnb.Config{}, slug, p.ListItem, p.Detail); ok {
			written++
		}
	}
	return written, 0, nil
}

// syncPackages 只采集给出的几个包：取每一个包的详情与全部版本标签，写进自己的库与平台表的映像。
// 不扫整个仓库，不删除任何行。制品仓里没有这个包时，这一项的结果里写明，运行照常进行。
func syncPackages(ctx context.Context, st *store.Store, ccfg cnb.Config, client *cnb.Client, items []packageItem, details *RegistryDetails, log *slog.Logger) []cnb.Result {
	now := store.UTC(time.Now())
	results := make([]cnb.Result, 0, len(items))
	for _, it := range items {
		res := cnb.Result{Slug: it.slug + "/" + it.name, Type: cnb.TypeOfSlug(it.slug)}
		p, err := cnb.FetchPackage(ctx, client, it.slug, it.name)
		switch {
		case errors.Is(err, cnb.ErrNotFound):
			res.Error = cnb.ErrNotFound.Error()
		case err != nil:
			res.Error = "detail failed: " + err.Error()
		default:
			res.Pulled = 1
			tx, err := st.DB().BeginTx(ctx, nil)
			var unnamed int
			if err == nil {
				_, err = upsertPackage(ctx, tx, it.slug, p, now)
				if err == nil {
					err = tx.Commit()
				} else {
					tx.Rollback()
				}
			}
			if err != nil {
				res.Error = "db write failed: " + err.Error()
			} else {
				var written int
				written, unnamed, err = rowsOf(it.slug, res.Type, []cnb.Package{p})
				if err == nil {
					res.Written = written
					_, err = WriteRegistryImage(ctx, st, ccfg, it.slug, cnb.Outcome{Result: res, Packages: []cnb.Package{p}}, false, now)
				}
				if err != nil {
					res.Error = "db write failed: " + err.Error()
				} else if cnb.TableOfType(res.Type) == "python_packages" {
					details.UnnamedVersions += unnamed
					details.PythonRows += written
				}
			}
		}
		results = append(results, res)
		log.Info("采集一个包", "registry", it.slug, "package", it.name, "written", res.Written, "ok", res.OK())
	}
	return results
}

// fileTarget 是文件列表页要处理的一个包。
type fileTarget struct {
	id              int64
	name            string
	tagsDigest      string // 现在的版本标签摘要
	filesTagsDigest string // 上次取页面时的版本标签摘要
	filesCheckedAt  string // 上次取页面的时间
	filesStatus     string // 上次取页面的结果
}

// storeFiles 取 pypi 仓每个包的文件列表页，写进自己的库。names 不为空时只处理这几个包。
// 版本标签变了的包、上一轮没取到的包，每一轮都取。标签没有变的包每天（UTC）第一次运行时取一次：
// 维护者可以给已有的版本补传文件，不产生新的版本标签，只看版本标签会漏掉这样的文件。
// 当天已经取到的包，这一天的其余运行不再取，沿用已有的文件。--refetch-files 让全部的包都取。
// 页面没取到的包保留上一轮的文件，下一轮再取。
func storeFiles(ctx context.Context, cfg config.Config, st *store.Store, opts RegistryOptions, names []string, stats *FilesStats, log *slog.Logger) error {
	query := `SELECT id, name, tags_digest, files_tags_digest, files_checked_at, files_status
	    FROM registry_packages WHERE registry = 'pypi' AND listed = 1`
	args := []any{}
	if len(names) > 0 {
		query += ` AND name IN (` + strings.Repeat("?,", len(names)-1) + `?)`
		for _, n := range names {
			args = append(args, n)
		}
	}
	rows, err := st.DB().QueryContext(ctx, query+` ORDER BY name`, args...)
	if err != nil {
		return err
	}
	var targets []fileTarget
	for rows.Next() {
		var t fileTarget
		var digest, filesDigest, checked, status sql.NullString
		if err := rows.Scan(&t.id, &t.name, &digest, &filesDigest, &checked, &status); err != nil {
			rows.Close()
			return err
		}
		t.tagsDigest, t.filesTagsDigest, t.filesCheckedAt, t.filesStatus =
			digest.String, filesDigest.String, checked.String, status.String
		targets = append(targets, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	now := time.Now().UTC()
	var todo []fileTarget
	for _, t := range targets {
		unchanged := t.filesStatus == "ok" && t.tagsDigest != "" && t.tagsDigest == t.filesTagsDigest
		if !opts.RefetchFiles && unchanged && checkedToday(t.filesCheckedAt, now) {
			stats.Skipped++
			continue
		}
		todo = append(todo, t)
	}

	client := pipindex.NewClient(cfg.Files.IndexBase, time.Duration(cfg.Files.TimeoutSeconds)*time.Second, log)
	defer client.CloseIdleConnections()

	type fetched struct {
		target  fileTarget
		entries []pipindex.Entry
		err     error
	}
	queue := make(chan fileTarget)
	results := make(chan fetched)
	workers := cfg.Files.Threads
	if workers > len(todo) {
		workers = len(todo)
	}
	for range workers {
		go func() {
			for t := range queue {
				entries, err := client.Fetch(ctx, t.name)
				results <- fetched{target: t, entries: entries, err: err}
			}
		}()
	}
	go func() {
		for _, t := range todo {
			if ctx.Err() != nil {
				break
			}
			queue <- t
		}
		close(queue)
	}()
	// 工人每取完一页就送一个结果，这里按要取的个数收齐。
	for range todo {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f := <-results
		if f.err != nil {
			stats.Failed++
			if len(stats.FailedNames) < 50 {
				stats.FailedNames = append(stats.FailedNames, f.target.name)
			}
			_, _ = st.DB().ExecContext(ctx, `UPDATE registry_packages SET files_status = ? WHERE id = ?`,
				"error: "+f.err.Error(), f.target.id)
			log.Warn("文件列表页没有取到", "package", f.target.name, "err", f.err)
			continue
		}
		withoutTag, err := replaceFiles(ctx, st, f.target, f.entries, now)
		if err != nil {
			return err
		}
		stats.Checked++
		stats.WithoutTag += withoutTag
	}
	// 每一轮都写出这一轮取了多少个包的文件列表页、因为当天已经取过而跳过多少个、没取到多少个：
	// 在测试机和生产上只读核对「每天一次」是否属实，以及某一轮比平时长是不是因为它（架构会话第 11 条）。
	log.Info("文件列表页取完", "checked", stats.Checked, "skipped", stats.Skipped, "failed", stats.Failed)
	return nil
}

// replaceFiles 用新取到的一页替换一个包的文件清单。已有的文件大小按文件名带过去；文件清单里出现了以前没有的本平台
// wheel 文件时（维护者给已有的版本补传了文件），清掉这些文件所属版本标签的 sizes_push_at，让取文件大小的那一步再取一次这个版本。
func replaceFiles(ctx context.Context, st *store.Store, t fileTarget, entries []pipindex.Entry, now time.Time) (withoutTag int, err error) {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	tags := map[string]bool{}
	rows, err := tx.QueryContext(ctx, `SELECT name FROM registry_versions WHERE package_id = ?`, t.id)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return 0, err
		}
		tags[name] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	// 换掉以前记下已有的文件大小：文件名 → 大小。
	sizes := map[string]sql.NullInt64{}
	rows, err = tx.QueryContext(ctx, `SELECT filename, size FROM registry_files WHERE package_id = ?`, t.id)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var fn string
		var size sql.NullInt64
		if err := rows.Scan(&fn, &size); err != nil {
			rows.Close()
			return 0, err
		}
		sizes[fn] = size
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM registry_files WHERE package_id = ?`, t.id); err != nil {
		return 0, err
	}
	seen := map[string]bool{}
	refetch := map[string]bool{}
	for _, e := range entries {
		if seen[e.Filename] {
			continue
		}
		seen[e.Filename] = true
		f := wheel.ParseFilename(e.Filename)
		if f.Kind != wheel.KindOther && !tags[f.Version] {
			withoutTag++
		}
		ohos := 0
		if f.IsOhosWheel() {
			ohos = 1
			if _, had := sizes[e.Filename]; !had {
				refetch[f.Version] = true
			}
		}
		var requires any
		if e.RequiresPython != "" {
			requires = e.RequiresPython
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO registry_files
		    (package_id, version, filename, kind, build_tag, python_tag, abi_tag, platform_tag, sha256, size,
		     requires_python, is_ohos_wheel, first_seen, last_seen)
		    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			t.id, f.Version, f.Filename, f.Kind, f.Build, f.Python, f.ABI, f.Platform, e.SHA256, sizes[e.Filename],
			requires, ohos, store.UTC(now), store.UTC(now)); err != nil {
			return 0, fmt.Errorf("写入 %s 的文件 %s: %w", t.name, f.Filename, err)
		}
	}
	for version := range refetch {
		if _, err := tx.ExecContext(ctx, `UPDATE registry_versions SET sizes_push_at = NULL WHERE package_id = ? AND name = ?`, t.id, version); err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE registry_packages SET files_status = 'ok', files_checked_at = ?, files_tags_digest = ?
	                              WHERE id = ?`, store.UTC(now), t.tagsDigest, t.id); err != nil {
		return 0, err
	}
	return withoutTag, tx.Commit()
}

// sizeTarget 是要取文件大小的一个「包、版本」。
type sizeTarget struct {
	id      int64  // registry_versions.id
	pkgID   int64  // registry_packages.id
	name    string // 包名
	version string // 版本标签
	pushAt  string // 这个版本标签现在的推送时间；没有时是空串
}

// maxWheelSize 是平台的 python_wheels.size 能写的最大的数：那一列是 4 个字节的整数（参照库里只读查过）。
const maxWheelSize = int64(math.MaxInt32)

// sizeFailLimit 是一轮里连续多少个版本取不到，就停掉这一步（架构会话第 53 条：接口整体出问题时，每一轮不发出几千个失败的请求）。
const sizeFailLimit = 20

// fetchFileSizes 取有本平台 wheel 文件的包版本的文件大小，写进自己的库：版本详情接口一个版本一次，
// 应答里 files 的每一项按文件名写到 registry_files.size（架构会话第 52 条、第 53 条）。
//
// 只取这样的版本：上一次取到大小时的推送时间（registry_versions.sizes_push_at）与这个版本现在的推送时间不同，或者没有取过。
// 取到以后把 sizes_push_at 写成现在的推送时间，推送时间没有变的版本以后不再请求；取到以后仍有文件没有大小的版本不改它，下一轮再取。
// names 不为空时只处理这几个包。
//
// 取不到（接口回答 404 或别的状态码、超时、应答读不出来）时只记一条告警，不改 sizes_push_at，下一轮再取；这一步的失败不让这一轮失败。
// 连续 sizeFailLimit 个版本取不到时，这一轮停掉这一步并记告警，下一轮再取。
// 写库出错时返回错误（与取文件列表页这一步相同）。
func fetchFileSizes(ctx context.Context, st *store.Store, client *cnb.Client, names []string, stats *SizesStats, workers int, log *slog.Logger) error {
	query := `SELECT v.id, v.package_id, p.name, v.name, COALESCE(v.push_at, '')
	    FROM registry_versions v
	    JOIN registry_packages p ON p.id = v.package_id
	    JOIN registry_files f ON f.package_id = v.package_id AND f.version = v.name
	    WHERE p.registry = 'pypi' AND p.listed = 1 AND f.is_ohos_wheel = 1 AND v.name <> '' AND v.name <> 'latest'
	      AND COALESCE(v.sizes_push_at, '') <> COALESCE(v.push_at, '')`
	args := []any{}
	if len(names) > 0 {
		query += ` AND p.name IN (` + strings.Repeat("?,", len(names)-1) + `?)`
		for _, n := range names {
			args = append(args, n)
		}
	}
	rows, err := st.DB().QueryContext(ctx, query+` GROUP BY v.id ORDER BY p.name, v.name`, args...)
	if err != nil {
		return err
	}
	var todo []sizeTarget
	for rows.Next() {
		var t sizeTarget
		if err := rows.Scan(&t.id, &t.pkgID, &t.name, &t.version, &t.pushAt); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(todo) == 0 {
		return nil
	}
	if workers <= 0 {
		workers = 10
	}
	if workers > len(todo) {
		workers = len(todo)
	}

	type fetched struct {
		target sizeTarget
		files  []cnb.VersionFile
		err    error
		took   time.Duration // 这一次请求用了多久（含重试时等待的时间）
	}
	queue := make(chan sizeTarget)
	results := make(chan fetched)
	stop := make(chan struct{})
	var stopOnce sync.Once
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for t := range queue {
				sent := time.Now()
				v, err := client.VersionDetail(ctx, "pypi", "pypi", t.name, t.version)
				var files []cnb.VersionFile
				if err == nil {
					files, err = cnb.VersionFiles(v)
				}
				results <- fetched{target: t, files: files, err: err, took: time.Since(sent)}
			}
		}()
	}
	go func() {
		defer close(queue)
		for _, t := range todo {
			// 停下以后不再交出新的版本。select 在几个分支都能走时是随机选的，所以每交出一个以前先单独看一次有没有停下；
			// 这样停下的那一刻已经在进行的请求（至多 workers 个）做完为止，不会再多。
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			default:
			}
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case queue <- t:
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	started := time.Now()
	streak := 0
	// 这一次请求用了多久：最短、平均、最长（重试时等待的时间也算在里面）。
	var requests int
	var took, tookMin, tookMax time.Duration
	for f := range results {
		if ctx.Err() != nil {
			continue
		}
		requests++
		took += f.took
		if requests == 1 || f.took < tookMin {
			tookMin = f.took
		}
		if f.took > tookMax {
			tookMax = f.took
		}
		if f.err != nil {
			category := sizeFailureCategory(f.err)
			if isNotFound(f.err) {
				stats.NotFound++
			} else {
				stats.Failed++
			}
			if len(stats.FailedNames) < 50 {
				stats.FailedNames = append(stats.FailedNames, f.target.name+"@"+f.target.version+"（"+category+"）")
			}
			log.Warn("文件的大小没有取到，下一轮再取", "package", f.target.name, "version", f.target.version, "category", category, "err", f.err)
			streak++
			if streak >= sizeFailLimit {
				stats.Stopped = true
				stopOnce.Do(func() { close(stop) })
				log.Warn("文件的大小连续取不到，这一轮停掉取大小这一步，下一轮再取", "failed_in_a_row", streak)
			}
			continue
		}
		streak = 0
		if err := applySizes(ctx, st, f.target, f.files, stats, log); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var mean time.Duration
	if requests > 0 {
		mean = took / time.Duration(requests)
	}
	log.Info("文件的大小取完", "requests", requests, "fetched", stats.Fetched, "not_found", stats.NotFound, "failed", stats.Failed,
		"unknown_files", stats.UnknownFiles, "stopped", stats.Stopped,
		"request_ms_min", tookMin.Milliseconds(), "request_ms_mean", mean.Milliseconds(), "request_ms_max", tookMax.Milliseconds(),
		"seconds", time.Since(started).Seconds())
	return nil
}

// isNotFound 报告一个版本的大小没有取到，是不是因为接口回答 404。
func isNotFound(err error) bool {
	var se cnb.StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}

// sizeFailureCategory 说出一个版本的大小没有取到的原因类别（写进告警与结果）。
func sizeFailureCategory(err error) string {
	var se cnb.StatusError
	if errors.As(err, &se) {
		return fmt.Sprintf("接口回答 %d", se.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "超时"
	}
	if errors.Is(err, cnb.ErrNoFiles) {
		return "应答里没有 files"
	}
	return "应答读不出来"
}

// applySizes 把一个版本详情应答里的文件大小写进库，并把 sizes_push_at 写成现在的推送时间。
// 应答里没有大小的文件不动；这一版本里仍有本平台 wheel 文件没有大小时不改 sizes_push_at（下一轮再取），记一条告警。
func applySizes(ctx context.Context, st *store.Store, t sizeTarget, files []cnb.VersionFile, stats *SizesStats, log *slog.Logger) error {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, f := range files {
		if !f.OK {
			continue
		}
		if f.Size > maxWheelSize {
			log.Warn("文件的大小超出平台表能写的范围，按取不到处理", "package", t.name, "version", t.version, "file", f.Name, "size", f.Size)
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE registry_files SET size = ? WHERE package_id = ? AND filename = ?`, f.Size, t.pkgID, f.Name); err != nil {
			return err
		}
	}
	var unknown int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM registry_files
	    WHERE package_id = ? AND version = ? AND is_ohos_wheel = 1 AND size IS NULL`, t.pkgID, t.version).Scan(&unknown); err != nil {
		return err
	}
	if unknown == 0 {
		var carried any
		if t.pushAt != "" {
			carried = t.pushAt
		}
		if _, err := tx.ExecContext(ctx, `UPDATE registry_versions SET sizes_push_at = ? WHERE id = ?`, carried, t.id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	stats.Fetched++
	if unknown > 0 {
		stats.UnknownFiles += unknown
		log.Warn("取到了版本详情，但这个版本里仍有文件没有大小，下一轮再取", "package", t.name, "version", t.version, "files", unknown)
	}
	return nil
}

// checkedToday 报告时刻 t（库里写的 UTC 写法）是不是在今天（UTC）。空或读不出来时是 false。
func checkedToday(t string, now time.Time) bool {
	parsed, err := store.ParseUTC(t)
	if err != nil {
		return false
	}
	y, m, d := parsed.UTC().Date()
	ny, nm, nd := now.UTC().Date()
	return y == ny && m == nm && d == nd
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
