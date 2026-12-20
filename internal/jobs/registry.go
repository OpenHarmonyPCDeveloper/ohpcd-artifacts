// Package jobs 是组件做的几件事：采集、导出、比对。每个函数对应一个子命令。
//
// 每件事的写法相同：先给这件事加锁（同一件事同一时间只跑一个），在自己的库里记一次运行，
// 做完后把结果记回去，并更新状态文件。
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/pipindex"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/wheel"
)

// ErrAlreadyRunning 表示这件事已有一个运行在进行，这次没有做。
var ErrAlreadyRunning = errors.New("这件事已有运行在进行")

// RegistryOptions 是 registry 这件事可调的项。
type RegistryOptions struct {
	Only         []string // 只同步这些仓库名；空表示设置文件里的全部仓库
	SkipFiles    bool     // 不取文件列表页
	RefetchFiles bool     // 标签没有变的包也重新取文件列表页
}

// FilesStats 是取文件列表页这一步的统计。
type FilesStats struct {
	Checked     int      `json:"checked"`                // 取了页面的包数
	Skipped     int      `json:"skipped"`                // 标签没有变、沿用上一轮文件的包数
	Failed      int      `json:"failed"`                 // 页面没取到的包数
	FailedNames []string `json:"failed_names,omitempty"` // 没取到的包名（最多列 50 个）
	WithoutTag  int      `json:"without_tag"`            // 文件名里的版本对不上任何版本标签的文件数
}

// RegistryDetails 是 registry 这件事除标准结果以外的细节，记在运行记录里。
type RegistryDetails struct {
	Files           FilesStats   `json:"files"`
	Counts          *WheelCounts `json:"counts,omitempty"`
	UnnamedVersions int          `json:"unnamed_versions"` // 标签没有名字、没有写成行的个数
	PythonRows      int          `json:"python_rows"`      // 将要写进 python_packages 的行数
	PurgedRows      int          `json:"purged_rows"`      // 按保护规则从平台表的映像里删掉的旧行数
}

// RunRegistry 做一次 registry 这件事：同步制品仓的各个仓库，再取 pypi 包的文件列表页。只写组件自己的库。
// 返回的结果与平台后端现在 cnb-sync 的结果形状相同。
func RunRegistry(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts RegistryOptions, log *slog.Logger) (report map[string]any, details RegistryDetails, err error) {
	err = WithRun(ctx, p, "registry", log, func(ctx context.Context, st *store.Store) (Outcome, error) {
		var err error
		report, err = registry(ctx, cfg, sec, st, opts, &details, log)
		return Outcome{Result: report, Details: details}, err
	})
	if report == nil {
		report = reportOf(nil)
	}
	return report, details, err
}

func registry(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store, opts RegistryOptions, details *RegistryDetails, log *slog.Logger) (map[string]any, error) {
	targets := cfg.Registry.Registries
	if len(opts.Only) > 0 {
		targets = keepStrings(targets, opts.Only)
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
		return reportOf(results), errors.New("制品仓的令牌没有配置，同步跳过")
	}

	now := store.UTC(time.Now())
	var results []cnb.Result
	pypiSynced := false
	for _, slug := range targets {
		out := cnb.SyncRegistry(ctx, client, ccfg, slug, cfg.Registry.DetailThreads)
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

	if pypiSynced && !opts.SkipFiles {
		if err := storeFiles(ctx, cfg, st, opts, &details.Files, log); err != nil {
			return reportOf(results), err
		}
	}
	if pypiSynced {
		counts, err := WheelCountsFromStore(ctx, st)
		if err != nil {
			return reportOf(results), err
		}
		details.Counts = &counts
	}
	return reportOf(results), nil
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

// storeRegistry 把一个仓库同步到的内容写进自己的库。
// 返回将要写进平台表的行数，与标签没有名字、没有写成行的个数。
func storeRegistry(ctx context.Context, st *store.Store, slug string, out cnb.Outcome, now string) (written, unnamed int, err error) {
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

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
	    (package_id, name, push_at, pull_count, pusher, description, first_seen, last_seen)
	    VALUES (?, ?, ?, ?, ?, ?, ?, ?)`

	// 先把这个仓库里的包都记成「现在不在制品仓里」，下面写到的包再改回来。
	// 这样不依赖时间：两次运行落在同一秒里也不会把已经下架的包当成还在。
	if _, err := tx.ExecContext(ctx, `UPDATE registry_packages SET listed = 0 WHERE registry = ?`, slug); err != nil {
		return 0, 0, err
	}
	for _, p := range out.Packages {
		if p.Name == "" {
			continue
		}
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
			return 0, 0, fmt.Errorf("写入制品仓的包 %s: %w", p.Name, err)
		}
		// 详情取到了才替换版本标签；没取到时保留上一轮的。
		if len(p.Detail) == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, deleteVersions, id); err != nil {
			return 0, 0, fmt.Errorf("替换 %s 的版本标签: %w", p.Name, err)
		}
		for _, t := range p.Tags {
			pullTag, _ := cnb.AsInt(t["pull_count"])
			if _, err := tx.ExecContext(ctx, insertVersion, id, cnb.AsString(t["name"]),
				cnb.AsString(cnb.AsMap(t["last_pusher"])["push_at"]), pullTag,
				cnb.ExtractPusher(p.Detail, t), cnb.AsString(t["desc"]), now, now); err != nil {
				return 0, 0, fmt.Errorf("写入 %s 的版本标签: %w", p.Name, err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}

	if cnb.TableOfType(out.Result.Type) == "python_packages" {
		rows, n := cnb.PyRows(cnb.Config{}, slug, out.Packages)
		return len(rows), n, nil
	}
	count := 0
	for _, p := range out.Packages {
		if _, ok := cnb.MapToRegRow(cnb.Config{}, slug, p.ListItem, p.Detail); ok {
			count++
		}
	}
	return count, 0, nil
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

// storeFiles 取 pypi 仓每个包的文件列表页，写进自己的库。
// 标签没有变、上次取到了、距上次不满设置的小时数的包不再取，沿用上一轮的文件。
// 页面没取到的包保留上一轮的文件，下一轮再取。
func storeFiles(ctx context.Context, cfg config.Config, st *store.Store, opts RegistryOptions, stats *FilesStats, log *slog.Logger) error {
	rows, err := st.DB().QueryContext(ctx, `SELECT id, name, tags_digest, files_tags_digest, files_checked_at, files_status
	    FROM registry_packages WHERE registry = 'pypi' AND listed = 1 ORDER BY name`)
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
		if !opts.RefetchFiles && unchanged && withinHours(t.filesCheckedAt, cfg.Files.RefetchUnchangedHours, now) {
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
	return nil
}

// replaceFiles 用新取到的一页替换一个包的文件清单。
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

	if _, err := tx.ExecContext(ctx, `DELETE FROM registry_files WHERE package_id = ?`, t.id); err != nil {
		return 0, err
	}
	seen := map[string]bool{}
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
		}
		var requires any
		if e.RequiresPython != "" {
			requires = e.RequiresPython
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO registry_files
		    (package_id, version, filename, kind, build_tag, python_tag, abi_tag, platform_tag, sha256, size,
		     requires_python, is_ohos_wheel, first_seen, last_seen)
		    VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, ?)`,
			t.id, f.Version, f.Filename, f.Kind, f.Build, f.Python, f.ABI, f.Platform, e.SHA256,
			requires, ohos, store.UTC(now), store.UTC(now)); err != nil {
			return 0, fmt.Errorf("写入 %s 的文件 %s: %w", t.name, f.Filename, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE registry_packages SET files_status = 'ok', files_checked_at = ?, files_tags_digest = ?
	                              WHERE id = ?`, store.UTC(now), t.tagsDigest, t.id); err != nil {
		return 0, err
	}
	return withoutTag, tx.Commit()
}

// withinHours 报告时刻 t（库里写的 UTC 写法；空表示没有记录）离 now 是不是不满 hours 个小时。
func withinHours(t string, hours int, now time.Time) bool {
	if t == "" {
		return false
	}
	parsed, err := store.ParseUTC(t)
	if err != nil {
		return false
	}
	return now.Sub(parsed) < time.Duration(hours)*time.Hour
}

func keepStrings(all, keep []string) []string {
	var out []string
	for _, s := range all {
		for _, k := range keep {
			if s == k {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
