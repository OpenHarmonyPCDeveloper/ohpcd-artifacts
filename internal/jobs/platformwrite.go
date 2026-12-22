package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 切换以后（设置里 platform.write 为真），每件事写完自己的库以后，把这件事涉及的几张映像写进
// 平台的表（设计第 5.1 节）。并行运行期间为假：组件只写自己的库，平台的表由旧采集写，compare 只读。
//
// 写法在 internal/platform 的 write.go：按唯一键插入或更新，再按这张表的删除规则删除。
// 只写 Python 两张表的方式（设置里 platform.tables 恰好是 python_wheels 与 python_packages 两张）下，registry 只写这两张表：
// python_packages 只插入，python_wheels 由组件库的 registry_files 得出的行按文件名插入（internal/platform 的 wheels.go）。

// platformTarget 是要写的一张平台的表和这一次的开关。
type platformTarget struct {
	table string
	opts  platform.ApplyOptions
}

func target(table string) platformTarget { return platformTarget{table: table} }

// supportTargets 是 support 这件事涉及的表。npm_packages 的删除规则不看仓库名，所以没有开关。
func supportTargets() []platformTarget {
	return []platformTarget{target("python_support"), target("python_support_daily"), target("support_sync_state"),
		target("npm_packages"), target("npm_daily"), target("hot_packages_stats")}
}

// registryTargets 是 registry 这件事涉及的表：python_packages 与 reg_packages。
//
// 只写 Python 两张表的方式（设置里 platform.tables 恰好是 python_wheels 与 python_packages 两张，设计第 8.7 节）下只有
// 这两张表：python_packages 只插入（不改已有的行，不删除，不看删除名单），python_wheels 按文件名插入。reg_packages 不写。
//
// 平时（其余的方式）平台上的删除与映像里的删除同时进行（映像里的删除在 WriteRegistryImage）：只有这一次完整地同步过、
// 同步没有出错、取详情失败的包不超过 20% 的仓，才按这个仓删除；只采集给出的几个包时不删除任何行。
// reg_packages 按删除名单里类型不是 pypi 的仓各写一次（带着按这个仓删除），最后再写一次只插入或更新的。
func registryTargets(cfg config.Config, sec config.Secrets, opts RegistryOptions, results []cnb.Result) []platformTarget {
	if cfg.Platform.PythonTables() {
		pp := target("python_packages")
		pp.opts.InsertOnly = true
		pp.opts.SkipDelete = "只写 Python 两张表的方式，不删除任何行"
		return []platformTarget{pp, target("python_wheels")}
	}
	purge := map[string]bool{}
	for _, s := range cfg.PurgeRegistries(sec) {
		purge[strings.ToLower(strings.TrimSpace(s))] = true
	}
	whole := true
	if len(opts.Only) > 0 {
		if tg, err := parseOnly(opts.Only, cfg.Registry.Registries); err != nil || len(tg.registries) == 0 {
			whole = false
		}
	}
	synced := map[string]bool{}   // 这一次同步成功、列表不是空的仓
	detailed := map[string]bool{} // 其中取详情失败的包不超过 20% 的仓（reg_packages 的删除还要过这一道）
	for _, r := range results {
		slug := strings.ToLower(r.Slug)
		synced[slug] = r.Error == "" && r.Pulled > 0
		detailed[slug] = synced[slug] && r.Skipped*5 <= r.Pulled
	}
	// mayDelete 依次看三个条件，返回能不能删；不能删时说出第一个不满足的条件。
	mayDelete := func(slug string, ok bool) (bool, string) {
		switch {
		case !whole:
			return false, "只采集给出的几个包，不删除任何行"
		case !purge[slug]:
			return false, "删除名单里没有 " + slug
		case !ok:
			return false, "这一次没有完整地同步 " + slug + " 仓"
		}
		return true, ""
	}
	out := []platformTarget{target("python_packages")}
	if ok, why := mayDelete("pypi", synced["pypi"]); ok {
		out[0].opts.Purge = true
	} else {
		out[0].opts.SkipDelete = why
	}
	seen := map[string]bool{}
	for _, r := range cfg.Registry.Registries {
		slug := strings.ToLower(strings.TrimSpace(r))
		if slug == "" || slug == "pypi" || !purge[slug] || seen[slug] {
			continue
		}
		seen[slug] = true
		rt := target("reg_packages")
		if ok, why := mayDelete(slug, detailed[slug]); ok {
			rt.opts.Purge, rt.opts.URLPattern = true, "%/"+slug+"/%"
		} else {
			rt.opts.SkipDelete = why
		}
		out = append(out, rt)
	}
	rt := target("reg_packages")
	switch {
	case !whole:
		rt.opts.SkipDelete = "只采集给出的几个包，不删除任何行"
	case len(out) > 1:
		// 前面已经写过（带着删除或带着不删除的原因）；这一次只插入或更新。
		rt.opts.SkipDelete = "前面已经按仓库写过"
	default:
		rt.opts.SkipDelete = "删除名单里没有类型不是 pypi 的仓"
	}
	return append(out, rt)
}

// conanTargets 是 conan 这件事涉及的表。Conan 采集不删除（设计第 5.1 节）。conan 的命令行列不出说明：
// 映像里的说明是空时保留平台里的说明（架构会话第 20 条第三节第 1 点）。
func conanTargets() []platformTarget {
	rt := target("reg_packages")
	rt.opts.SkipDelete = "Conan 采集不删除"
	rt.opts.KeepEmptyDescription = true
	return []platformTarget{rt}
}

// writePlatform 把几张映像写进平台的表。设置里 platform.write 为假时什么也不做。
// 设置里 platform.tables 没有选的表不写，结果里记一笔（not_selected）。
// 一张表写失败不影响后面的表；出错时结果里带着已经写成的表。
// python_wheels 没有映像：行由组件库得出（platform.Wheels），在 python_packages 写成以后写；python_packages 没有写成时不写它。
func writePlatform(ctx context.Context, cfg config.Config, sec config.Secrets, st *store.Store,
	targets []platformTarget, log *slog.Logger) ([]platform.ApplyResult, error) {
	if !cfg.Platform.Write {
		return nil, nil
	}
	if strings.TrimSpace(sec.DatabaseURL) == "" {
		return nil, errors.New("设置里 platform.write 为真，但没有设置 OHPCD_DB_URL，写不了平台的表")
	}
	pdb, err := platform.Open(ctx, sec.DatabaseURL)
	if err != nil {
		return nil, err
	}
	defer pdb.Close()
	var results []platform.ApplyResult
	var errs []error
	failed := map[string]bool{}
	for _, tg := range targets {
		if !cfg.Platform.Selected(tg.table) {
			results = append(results, platform.ApplyResult{Table: tg.table, NotSelected: true})
			log.Info("设置里 platform.tables 没有选这张表，不写", "table", tg.table)
			continue
		}
		var res platform.ApplyResult
		if tg.table == "python_wheels" {
			if failed["python_packages"] {
				errs = append(errs, errors.New("python_packages 没有写成，不写 python_wheels"))
				failed[tg.table] = true
				continue
			}
			wheels, err := platform.Wheels(ctx, st.DB())
			if err != nil {
				errs = append(errs, err)
				failed[tg.table] = true
				continue
			}
			res, err = platform.ApplyWheels(ctx, pdb, wheels)
			results = append(results, res)
			if err != nil {
				errs = append(errs, fmt.Errorf("写平台的表 python_wheels: %w", err))
				failed[tg.table] = true
				log.Error("写平台的表失败", "table", tg.table, "err", err)
				continue
			}
			log.Info("写了一张平台的表", "table", tg.table, "rows", res.Rows, "inserted", res.Inserted,
				"skipped", res.Skipped, "without_package", res.WithoutPackage, "without_push_time", res.WithoutPushTime)
		} else {
			t, ok := platform.TableByName(tg.table)
			if !ok {
				errs = append(errs, fmt.Errorf("约定的表里没有 %s", tg.table))
				continue
			}
			rows, err := platform.LoadRows(ctx, st.DB(), t.Mirror, platform.InsertColumns(tg.table))
			if err != nil {
				errs = append(errs, err)
				failed[tg.table] = true
				continue
			}
			res, err = platform.Apply(ctx, pdb, t, rows, tg.opts)
			results = append(results, res)
			if err != nil {
				errs = append(errs, err)
				failed[tg.table] = true
				log.Error("写平台的表失败", "table", tg.table, "err", err)
				continue
			}
			log.Info("写了一张平台的表", "table", tg.table, "rows", res.Rows, "deleted", res.Deleted,
				"deleted_latest", res.DeletedLatest, "delete_skipped", res.DeleteSkipped,
				"inserted", res.Inserted, "skipped", res.Skipped)
		}
	}
	return results, errors.Join(errs...)
}

// addPlatformResult 把写平台的表的结果记进这件事的结果里，交给调用方合并错误。
func addPlatformResult(report map[string]any, results []platform.ApplyResult, err error) error {
	if report != nil && len(results) > 0 {
		report["platform"] = results
	}
	return err
}
