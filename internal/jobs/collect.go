package jobs

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// collect：一条命令依次做完采集的几件事，给在本机单独运行组件的设备用（README「下载现成的程序」一节）。
//
// 依次运行 DueJobs 里的四件事：registry、conan、support、brew。每一件事与单独运行它的子命令相同——同样的设置与凭据，
// 各加各的文件锁、各记各的运行记录。四件事互不依赖，所以一件事没有成功不影响后面的几件事；最后把每一件事的情况
// （运行了没有、成功没有、用时、没有成功的原因、这件事自己的报告）写成一份报告，有事情没有成功时退出码不是 0。
// --due 时先按天判断（与流水线的定时运行相同的判断，见 due.go），只运行今天（世界时）还没有成功运行的几件事。

// CollectOptions 是 collect 的选项。
type CollectOptions struct {
	Due bool // 只运行今天（世界时）还没有成功运行的几件事
}

// CollectItem 是 collect 里一件事的情况。
type CollectItem struct {
	Job      string  `json:"job"`
	Run      bool    `json:"run"`                       // 这一次运行了没有
	Reason   string  `json:"reason,omitempty"`          // 没有运行的原因
	OK       bool    `json:"ok"`                        // 这一次运行成功没有；没有运行时为假
	Elapsed  float64 `json:"elapsed_seconds,omitempty"` // 用时（秒）
	ExitCode int     `json:"exit_code,omitempty"`       // 没有成功时这件事的退出码，与单独运行它时相同
	Error    string  `json:"error,omitempty"`           // 没有成功的原因
	Result   any     `json:"result,omitempty"`          // 这件事的报告，与单独运行它时写到标准输出的 result 相同
	Details  any     `json:"details,omitempty"`         // 细节，只有 registry 有
}

// CollectReport 是 collect 的结果。
type CollectReport struct {
	Due      bool          `json:"due"`       // 这一次是不是只运行今天还没有成功运行的几件事
	Jobs     []CollectItem `json:"jobs"`      // 每一件事的情况，按运行的次序
	Failed   int           `json:"failed"`    // 没有成功的事数
	ExitCode int           `json:"exit_code"` // collect 的退出码
}

// collectRunner 运行一件事，交回它的报告、细节与错误，与单独运行它的子命令相同。
type collectRunner func(ctx context.Context) (result, details any, err error)

// RunCollect 依次运行采集的几件事（DueJobs 的次序）：一条命令把四件事做完。每一件事与单独运行它的子命令相同。
// 一件事没有成功（出错、这件事已有运行在进行、制品仓的认证失败）不影响后面的几件事；报告里记着每一件事的情况，
// 有事情没有成功时报告的退出码不是 0。opts.Due 时只运行今天（世界时）还没有成功运行的几件事。
// 只有判断要运行哪几件事时出错才返回错误。
func RunCollect(ctx context.Context, cfg config.Config, sec config.Secrets, p Paths, opts CollectOptions, log *slog.Logger) (CollectReport, error) {
	items := make([]CollectItem, 0, len(DueJobs))
	if opts.Due {
		due, err := RunDue(p, DueOptions{})
		if err != nil {
			return CollectReport{Due: true, Jobs: items}, err
		}
		for _, it := range due.Each {
			// 原因一项是给没有运行的几件事的；要运行的几件事不写。
			item := CollectItem{Job: it.Job, Run: it.Run}
			if !it.Run {
				item.Reason = it.Reason
			}
			items = append(items, item)
		}
	} else {
		for _, job := range DueJobs {
			items = append(items, CollectItem{Job: job, Run: true})
		}
	}
	runners := map[string]collectRunner{
		"registry": func(ctx context.Context) (any, any, error) {
			report, details, err := RunRegistry(ctx, cfg, sec, p, RegistryOptions{}, log)
			return report, details, err
		},
		"conan": func(ctx context.Context) (any, any, error) {
			report, err := RunConan(ctx, cfg, sec, p, ConanOptions{}, log)
			return report, nil, err
		},
		"support": func(ctx context.Context) (any, any, error) {
			report, err := RunSupport(ctx, cfg, sec, p, SupportOptions{}, log)
			return report, nil, err
		},
		"brew": func(ctx context.Context) (any, any, error) {
			report, err := RunBrew(ctx, cfg, sec, p, BrewOptions{}, log)
			return report, nil, err
		},
	}
	report := runCollect(ctx, items, runners)
	report.Due = opts.Due
	return report, nil
}

// runCollect 按次序对要运行的每一件事调用 runners 里对应的函数；没有运行的几件事只带着原因。
func runCollect(ctx context.Context, items []CollectItem, runners map[string]collectRunner) CollectReport {
	report := CollectReport{Jobs: items}
	var codes []int
	for i := range report.Jobs {
		item := &report.Jobs[i]
		if !item.Run {
			continue
		}
		started := time.Now()
		result, details, err := runners[item.Job](ctx)
		item.Elapsed = float64(int(time.Since(started).Seconds()*10)) / 10
		item.Result, item.Details = present(result), present(details)
		if err == nil {
			item.OK = true
			continue
		}
		item.ExitCode, item.Error = ExitCode(err), err.Error()
		report.Failed++
		codes = append(codes, item.ExitCode)
	}
	report.ExitCode = collectExitCode(codes)
	return report
}

// collectExitCode 把没有成功的几件事的退出码合成 collect 的退出码：都成功（或者没有运行的事）是 0；
// 否则取最要紧的一个——有出错的（1）是 1，其次是有已在运行的（3），最后才是制品仓的认证失败（4）。
func collectExitCode(codes []int) int {
	for _, c := range []int{1, 3, 4} {
		if slices.Contains(codes, c) {
			return c
		}
	}
	return 0
}

// present 把没有内容的报告换成 nil，输出里就不带 result、details 这两项（否则会写成 null）。
func present(v any) any {
	if m, ok := v.(map[string]any); ok && m == nil {
		return nil
	}
	return v
}
