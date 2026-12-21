package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// compare：并行运行期间，把组件将要写进平台表的内容（组件库里 8 张表的映像，加上由 registry_files
// 得出的 python_wheels）与旧采集写进平台表的内容逐表比较（设计第 10 节第 3 步）。
// 只读平台的表。比的是行与列的内容，不比行数：行数不同本身就是差别，列在结果里。

// CompareReport 是一次比对的结果。
type CompareReport struct {
	GeneratedAt  string                 `json:"generated_at"`
	Tables       []platform.TableResult `json:"tables"`
	Notes        []string               `json:"notes,omitempty"`
	Unexplained  int                    `json:"unexplained_rows"`         // 不能用「latest 行」「时间列」「计数只增」解释的差别的行数
	EmptyOnOther []string               `json:"empty_on_other,omitempty"` // 平台上是空的、现在也没有别的程序写的表
	OK           bool                   `json:"ok"`
}

// CompareOptions 是比对的选项。
type CompareOptions struct {
	MaxExamples int // 每类差别最多列几条例子；0 用缺省的 20
}

// RunCompare 做一次比对。差别本身不是错误：有差别时报告里 ok 是假，函数不返回错误。
func RunCompare(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, log *slog.Logger) (CompareReport, error) {
	return RunCompareWith(ctx, cfg, sec, p, CompareOptions{}, log)
}

// RunCompareWith 按给出的选项做一次比对。
func RunCompareWith(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts CompareOptions, log *slog.Logger) (CompareReport, error) {
	rep := CompareReport{GeneratedAt: store.UTC(time.Now())}
	if sec.DatabaseURL == "" {
		return rep, fmt.Errorf("没有设置 OHPCD_DB_URL，不能比对：这个子命令要读平台的表")
	}
	pdb, err := platform.Open(ctx, sec.DatabaseURL)
	if err != nil {
		return rep, err
	}
	defer pdb.Close()
	st, err := OpenStore(p)
	if err != nil {
		return rep, err
	}
	defer st.Close()

	err = platform.ReadContext(ctx, pdb, func(tx *sql.Tx) error {
		for _, t := range platform.Tables {
			pcols, err := platform.Columns(ctx, tx, t.Name)
			if err != nil {
				return err
			}
			res, err := compareOne(ctx, st.DB(), tx, t, pcols, opts.MaxExamples)
			if err != nil {
				return err
			}
			// 平台上是空的表，现在也没有别的程序写（python_wheels）：组件有行不算需要解释的差别。
			if t.Name == "python_wheels" && res.PlatformRows == 0 && res.ComponentRows > 0 {
				rep.EmptyOnOther = append(rep.EmptyOnOther, t.Name)
				res.Examples = nil
			} else {
				rep.Unexplained += res.Unexplained()
			}
			rep.Tables = append(rep.Tables, res)
			log.Info("比对了一张表", "table", t.Name, "component", res.ComponentRows, "platform", res.PlatformRows,
				"only_component", res.OnlyComponent, "only_platform", res.OnlyPlatform, "different", res.Different,
				"same", res.Same, "allowed_latest", res.AllowedLatest, "counter_only", res.CounterOnly,
				"explained", explainedRows(res))
		}
		return nil
	})
	if err != nil {
		return rep, err
	}
	rep.Notes = append(rep.Notes,
		"不比的列：两边写入的时刻不同的时间列",
		"允许的差别：平台上有而组件没有的行里，版本写作 latest 的行；这些行的键按包名列在 allowed_latest_keys",
		"已经解释的差别（每张表的 explained）：分类更新、平台上版本写作 latest 的行、每日快照各留各的行、样例库模板带的示例行；不算需要解释的差别",
		"计数只增：两边都有的行里，只有 pull_count 一列不同、并且组件的数不小于平台的数的行；每张表写明有多少行（counter_only_rows），不算需要解释",
		"python_wheels 不比 size：文件列表页不带大小（设计第 13 节第 2 项）")
	rep.OK = rep.Unexplained == 0
	return rep, nil
}

// explainedRows 是一张表里已经解释的差别的行数（各类的和）。
func explainedRows(r platform.TableResult) int {
	n := 0
	for _, e := range r.Explained {
		n += e.Rows
	}
	return n
}

// compareOne 比一张表。pcols 是平台上一张表实际有的列（RunCompare 查好交进来，测试里可以直接给）；
// maxExamples 是每类差别最多列几条例子。两边的列取都有并且不比的列以外的部分，按组件库里映像的列的顺序。
func compareOne(ctx context.Context, sdb *sql.DB, pq platform.Queryer, t platform.Table, pcols []string, maxExamples int) (platform.TableResult, error) {
	var ccols []string
	var err error
	if t.Mirror != "" {
		if ccols, err = sqliteColumns(ctx, sdb, t.Mirror); err != nil {
			return platform.TableResult{}, err
		}
	} else {
		ccols = []string{"filename", "arch", "python_tag", "abi_tag", "platform_tag", "sha256"}
	}
	have := map[string]bool{}
	for _, c := range pcols {
		have[c] = true
	}
	// 键先放进来：配对要用；其余按映像的列的顺序。
	var cols []string
	for _, k := range t.Keys {
		if !have[k] {
			return platform.TableResult{}, fmt.Errorf("平台的表 %s 没有键列 %s", t.Name, k)
		}
		cols = append(cols, k)
	}
	for _, c := range ccols {
		if have[c] && !contains(cols, c) {
			cols = append(cols, c)
		}
	}
	compared, _ := platform.CommonColumns(cols)

	var crows []platform.Row
	if t.Mirror != "" {
		if crows, err = platform.LoadRows(ctx, sdb, t.Mirror, compared); err != nil {
			return platform.TableResult{}, err
		}
	} else if crows, err = wheelRows(ctx, sdb); err != nil {
		return platform.TableResult{}, err
	}
	prows, err := platform.LoadRows(ctx, pq, t.Name, compared)
	if err != nil {
		return platform.TableResult{}, err
	}
	return platform.CompareRowsLimit(t, compared, crows, prows, maxExamples), nil
}

// wheelRows 从 registry_files 得出将要写进 python_wheels 的行：平台标记是 ohos_aarch64 的 wheel。
func wheelRows(ctx context.Context, db *sql.DB) ([]platform.Row, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.filename AS filename, 'aarch64' AS arch, f.python_tag, f.abi_tag,
	    f.platform_tag, f.sha256 FROM registry_files f JOIN registry_packages p ON p.id = f.package_id
	    WHERE f.is_ohos_wheel = 1 AND p.listed = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []platform.Row
	for rows.Next() {
		r := platform.Row{}
		var filename, arch, py, abi, plat, sha sql.NullString
		if err := rows.Scan(&filename, &arch, &py, &abi, &plat, &sha); err != nil {
			return nil, err
		}
		r["filename"], r["arch"], r["python_tag"], r["abi_tag"], r["platform_tag"], r["sha256"] =
			filename.String, arch.String, py.String, abi.String, plat.String, sha.String
		out = append(out, r)
	}
	return out, rows.Err()
}

func sqliteColumns(ctx context.Context, db *sql.DB, table string) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, fmt.Errorf("读组件库的表 %s 的列: %w", table, err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// CompareExitCode 是比对结果的退出码：没有要解释的差别 0，有差别 1。
func CompareExitCode(rep CompareReport) int {
	if rep.OK {
		return 0
	}
	return 1
}

// CompareSummary 是给人看的几行：每张表一行。
func CompareSummary(rep CompareReport) string {
	var b strings.Builder
	for _, r := range rep.Tables {
		fmt.Fprintf(&b, "%s: 组件 %d 行，平台 %d 行；只在组件 %d，只在平台 %d，值不同 %d，相同 %d",
			r.Table, r.ComponentRows, r.PlatformRows, r.OnlyComponent, r.OnlyPlatform, r.Different, r.Same)
		if r.AllowedLatest > 0 {
			fmt.Fprintf(&b, "；允许的 latest 行 %d", r.AllowedLatest)
		}
		if r.CounterOnly > 0 {
			fmt.Fprintf(&b, "；计数只增 %d", r.CounterOnly)
		}
		for _, e := range r.Explained {
			fmt.Fprintf(&b, "；已解释：%s %d", e.Label, e.Rows)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "需要解释的差别共 %d 行", rep.Unexplained)
	return b.String()
}
