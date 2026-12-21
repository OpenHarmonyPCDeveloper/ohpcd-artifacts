package jobs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// seed-adapted：切换的时候运行一次，把平台的表 npm_packages 里现有的适配包行（@ohos-ports/ 下、类型是 adapted）
// 抄进组件自己的库（架构会话第 20 条第二节第 2 点，做法 A）。只抄组件的库里没有的包名，已有的行不覆盖。
// 只读平台的表。
//
// 为什么要抄：旧采集从不删除 @ohos-ports/ 下的适配包行，npm 的搜索接口又返回不全，平台的表里留着搜索
// 现在不返回的包。组件的库是从空开始的，不抄的话切换后发布的 npm 清单会少这些包。
// 旧采集在切换以前还在往平台的表里加行，所以这一步放在切换的步骤里运行一次，不放进定时运行。
//
// 这一步不写状态文件（状态文件里只有定时运行的那几件事，设计第 5.3 节）；运行记录里记下抄进去的包名。

// SeedJob 是这一步在运行记录里的名字。
const SeedJob = "seed-adapted"

// SeedReport 是抄入的结果。
type SeedReport struct {
	PlatformAdapted int `json:"platform_adapted_rows"` // 平台的表里 @ohos-ports/ 下、类型是 adapted 的行
	Inserted        int `json:"inserted"`              // 抄进组件的库的行
	Present         int `json:"already_present"`       // 组件的库里已有同名的行、没有抄的行
}

// RunSeedAdapted 读平台的表（只读），把适配包行抄进组件的库。平台的数据库的地址从环境变量 OHPCD_DB_URL 来。
// 这一步与 support 这件事互斥（两者都写组件库里的 npm_packages）：support 正在运行时返回 ErrAlreadyRunning。
func RunSeedAdapted(ctx context.Context, sec config.Secrets, p Paths, log *slog.Logger) (report SeedReport, err error) {
	if strings.TrimSpace(sec.DatabaseURL) == "" {
		return report, errors.New("没有设置 OHPCD_DB_URL，不能抄入：这一步要读平台的表")
	}
	pdb, err := platform.Open(ctx, sec.DatabaseURL)
	if err != nil {
		return report, err
	}
	defer pdb.Close()
	err = platform.ReadContext(ctx, pdb, func(tx *sql.Tx) error {
		report, err = seedAdapted(ctx, tx, p, log)
		return err
	})
	if err != nil {
		return report, err
	}
	log.Info("抄入完成", "platform_adapted_rows", report.PlatformAdapted, "inserted", report.Inserted, "already_present", report.Present)
	return report, nil
}

// adaptedRow 是平台的表里一行的值。
type adaptedRow struct {
	name, version       string
	platformBinary      int64
	publishedAt         any
	firstSeen, lastSeen string
}

// seedAdapted 把平台的表里（pq，只读）的适配包行抄进组件的库。抄进来的行各列照平台上的值：版本、是否平台二进制、
// 发布时间、第一次与最后一次见到的时间。这些行以后与搜索取到的适配包行一样处理（都不删除）。
func seedAdapted(ctx context.Context, pq platform.Queryer, p Paths, log *slog.Logger) (rep SeedReport, err error) {
	// 大小写要分清，所以不用 LIKE（SQLite 的 LIKE 不分大小写）。
	rows, err := pq.QueryContext(ctx, fmt.Sprintf(`SELECT name, version, is_platform_binary, published_at, first_seen, last_seen
	    FROM npm_packages WHERE type = 'adapted' AND substr(name, 1, %d) = '%s' ORDER BY name`, len(npmScopePrefix), npmScopePrefix))
	if err != nil {
		return rep, fmt.Errorf("读平台的表 npm_packages: %w", err)
	}
	var platformRows []adaptedRow
	for rows.Next() {
		var r adaptedRow
		var version sql.NullString
		var binary sql.NullInt64
		var published, first, last any
		if err := rows.Scan(&r.name, &version, &binary, &published, &first, &last); err != nil {
			rows.Close()
			return rep, err
		}
		r.version, r.platformBinary, r.publishedAt = version.String, binary.Int64, published
		if r.firstSeen, err = utcText(first); err != nil {
			rows.Close()
			return rep, fmt.Errorf("包 %s 的 first_seen: %w", r.name, err)
		}
		if r.lastSeen, err = utcText(last); err != nil {
			rows.Close()
			return rep, fmt.Errorf("包 %s 的 last_seen: %w", r.name, err)
		}
		platformRows = append(platformRows, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return rep, fmt.Errorf("读平台的表 npm_packages: %w", err)
	}
	rows.Close()

	// 与 support 这件事互斥：两者都写组件库里的 npm_packages。
	release, err := Acquire(p, "support")
	if err != nil {
		return rep, fmt.Errorf("support 这件事正在运行，等它结束以后再运行这一步: %w", err)
	}
	defer release()
	st, err := OpenStore(p)
	if err != nil {
		return rep, fmt.Errorf("打开自己的库: %w", err)
	}
	defer st.Close()
	if n, err := st.InterruptStale(SeedJob); err != nil {
		log.Warn("把没有结束的运行记成中断时出错", "job", SeedJob, "err", err)
	} else if n > 0 {
		log.Warn("有运行没有写结束时间，按中断记录", "job", SeedJob, "count", n)
	}
	run, err := st.StartRun(SeedJob, nil)
	if err != nil {
		return rep, err
	}
	fail := func(e error) (SeedReport, error) {
		_ = st.Finish(run, nil, rep, nil, e.Error())
		log.Error("抄入出错", "job", SeedJob, "run_id", run.ID, "err", e)
		return rep, e
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer tx.Rollback()
	var inserted []string
	for _, r := range platformRows {
		var publishedAt any
		if s, ok := utcTextOptional(r.publishedAt); ok {
			publishedAt = s
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO npm_packages (name, version, type, is_platform_binary, published_at, first_seen, last_seen)
		    SELECT ?, ?, 'adapted', ?, ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM npm_packages WHERE name = ?)`,
			r.name, nullString(r.version), r.platformBinary, publishedAt, r.firstSeen, r.lastSeen, r.name)
		if err != nil {
			return fail(fmt.Errorf("写入 %s: %w", r.name, err))
		}
		if n, _ := res.RowsAffected(); n == 1 {
			inserted = append(inserted, r.name)
		}
	}
	if err := tx.Commit(); err != nil {
		return fail(err)
	}
	rep = SeedReport{PlatformAdapted: len(platformRows), Inserted: len(inserted), Present: len(platformRows) - len(inserted)}
	_ = st.Finish(run, nil, rep, map[string]any{"inserted_names": inserted}, "")
	log.Info("运行完成", "job", SeedJob, "run_id", run.ID)
	return rep, nil
}

// utcText 把平台上读出的一个时间值写成组件库里的写法（世界时，精确到秒）：驱动给出的是时间类型；
// 测试里用 SQLite 代替平台的表时是文字。空值是错误（这两列在平台的表里不能为空）。
func utcText(v any) (string, error) {
	s, ok := utcTextOptional(v)
	if !ok {
		return "", errors.New("是空的")
	}
	return s, nil
}

func utcTextOptional(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", false
	case time.Time:
		return store.UTC(x), true
	case string:
		if tm, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(x)); err == nil {
			return store.UTC(tm), true
		}
		return x, x != ""
	}
	return fmt.Sprint(v), true
}
