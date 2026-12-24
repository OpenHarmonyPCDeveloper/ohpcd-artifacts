package jobs

// due：判断这一次运行要运行哪几件事（《制品采集-流水线运行与发布 设计》第 10.1 节）。
//
// 流水线每一天把四件事完整地运行一次。定时的运行判断的是「这件事今天成功运行过没有」：最近一次成功的运行结束在今天（世界时），
// 就不再运行；否则运行。所以一天里第一次成功的定时运行把四件事都做完，之后的几次都什么也不运行；一次运行失败、或者
// 定时触发被 GitHub 推迟与丢掉时，下一次触发会把没做成的事补上；一整天都没有运行时，第二天的第一次运行把四件事都运行一遍。
// 上一次成功的时间记在组件库里的运行记录里，某一步成功以后才记。
// 手动运行可以指定运行哪几件（这时不做判断），没有指定时全部运行（流水线把这几件事都放进 Jobs）；定时的运行按上面的办法判断。
// 库里还没有成功的记录（冷启动）时全部运行。
// 只读组件自己的库：不加锁、不记运行、不写状态文件。

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// DueJobs 是流水线依次运行的几件事，次序就是运行的次序：support 排在 registry 后面，它用制品仓的数据补充支持列表里的行；
// conan 与 brew 不依赖别的几件事。
var DueJobs = []string{"registry", "conan", "support", "brew"}

// DueOptions 是 due 的选项。
type DueOptions struct {
	Jobs  []string  // 只运行这几件事：给出了就都要运行，不做判断（手动运行没有指定时是 DueJobs 里的全部）。空表示按「今天成功运行过没有」判断 DueJobs 里的全部
	Now   time.Time // 现在的时刻；零值时取当前时间
	Write string    // 把每一件事运行还是不运行写进这个文件，一行一个（「事名 run」或「事名 skip」）；空表示不写
}

// DueItem 是对一件事的判断。
type DueItem struct {
	Job      string `json:"job"`
	Run      bool   `json:"run"`                  // 这一次运行不运行
	LastOKAt string `json:"last_ok_at,omitempty"` // 最近一次成功的运行结束的时刻（世界时）；没有成功的运行时没有这一项
	Reason   string `json:"reason"`               // 运行或不运行的原因
}

// DueReport 是 due 的结果。
type DueReport struct {
	ColdStart bool      `json:"cold_start"` // 组件的库里还没有任何一件事成功的记录
	Jobs      []string  `json:"jobs"`       // 这一次要运行的几件事，按运行的次序；一个都不运行时是空的数组
	Each      []DueItem `json:"each"`       // DueJobs 里每一件事的判断
}

// ErrUnknownJob 表示给出了不认识的事。
var ErrUnknownJob = errors.New("不认识的事")

// startOfUTCDay 是 t 所在这一天（世界时）的零点。
func startOfUTCDay(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// RunDue 判断这一次运行要运行哪几件事。库里还没有运行记录（数据目录里没有库文件）时按冷启动处理：不建库，全部运行。
func RunDue(p Paths, opts DueOptions) (DueReport, error) {
	for _, j := range opts.Jobs {
		if !slices.Contains(DueJobs, j) {
			return DueReport{}, fmt.Errorf("%w：%s（可以是 %s）", ErrUnknownJob, j, strings.Join(DueJobs, "、"))
		}
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	today := startOfUTCDay(now)
	report := DueReport{Jobs: []string{}, Each: make([]DueItem, 0, len(DueJobs))}
	lastOK := map[string]time.Time{}
	if _, err := os.Stat(p.DBPath()); err == nil {
		st, err := OpenStore(p)
		if err != nil {
			return DueReport{}, fmt.Errorf("打开自己的库: %w", err)
		}
		defer st.Close()
		for _, job := range DueJobs {
			ended, err := st.LastOKEndedAt(job)
			if err != nil {
				return DueReport{}, err
			}
			if ended != "" {
				if at, err := store.ParseUTC(ended); err == nil {
					lastOK[job] = at
				}
			}
		}
	}
	anyKnown := false
	for _, job := range DueJobs {
		item := DueItem{Job: job}
		at, known := lastOK[job]
		anyKnown = anyKnown || known
		switch {
		case len(opts.Jobs) > 0 && slices.Contains(opts.Jobs, job):
			item.Run, item.Reason = true, "手动指定"
		case len(opts.Jobs) > 0:
			// 手动指定了几件时就只运行这几件：别的几件即使今天还没有运行也不运行，留给按天判断的那一次运行。
			item.Reason = "没有指定"
		case !known:
			item.Run, item.Reason = true, "还没有成功的记录"
		case at.Before(today):
			item.Run, item.Reason = true, "今天还没有成功运行"
		default:
			item.Reason = "今天已经成功运行过"
		}
		if known {
			item.LastOKAt = store.UTC(at)
		}
		if item.Run {
			report.Jobs = append(report.Jobs, job)
		}
		report.Each = append(report.Each, item)
	}
	report.ColdStart = !anyKnown
	if opts.Write != "" {
		// 文件里一件事一行：「事名 run」或者「事名 skip」。流水线的脚本按行读，不用解析 JSON。
		lines := make([]string, 0, len(report.Each))
		for _, it := range report.Each {
			state := "skip"
			if it.Run {
				state = "run"
			}
			lines = append(lines, it.Job+" "+state)
		}
		if err := os.WriteFile(opts.Write, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return DueReport{}, fmt.Errorf("写出要运行的几件事: %w", err)
		}
	}
	return report, nil
}
