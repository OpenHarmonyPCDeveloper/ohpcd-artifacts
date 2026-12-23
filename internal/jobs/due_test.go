package jobs

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

var runSeq int

// recordRun 在库里记一次已经结束的运行：某件事、结果、结束的时刻。
func recordRun(t *testing.T, st *store.Store, job, status string, ended time.Time, errText string) {
	t.Helper()
	runSeq++
	at := store.UTC(ended)
	if _, err := st.DB().Exec(`INSERT INTO runs (run_id, job, started_at, ended_at, status, error) VALUES (?, ?, ?, ?, ?, ?)`,
		fmt.Sprintf("run-%d", runSeq), job, at, at, status, errText); err != nil {
		t.Fatal(err)
	}
}

// due 按周期判断这一次要运行哪几件事：每一件事看上一次成功的时间；库里没有记录时全部运行；手动给出的几件不看周期。
func TestRunDue(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	paths := Paths{DataDir: t.TempDir(), RunDir: t.TempDir()}
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	reasons := func(r DueReport) map[string]string {
		out := map[string]string{}
		for _, it := range r.Each {
			out[it.Job] = it.Reason
		}
		return out
	}

	// 数据目录里还没有库：按冷启动处理，全部运行；这时不建库（恢复状态在它以前，建库是采集那一步的事）。
	list := paths.RunDir + "/jobs.txt"
	report, err := RunDue(paths, DueOptions{Now: now, Write: list})
	if err != nil {
		t.Fatal(err)
	}
	if !report.ColdStart || !reflect.DeepEqual(report.Jobs, DueJobs) {
		t.Errorf("没有库时应按冷启动处理、全部运行：%+v", report)
	}
	if reasons(report)["brew"] != "还没有成功的记录" {
		t.Errorf("原因应写明还没有成功的记录：%v", reasons(report))
	}
	if b, err := os.ReadFile(list); err != nil || string(b) != "registry run\nconan run\nsupport run\nbrew run\n" {
		t.Errorf("--write 写出的文件应当一件事一行：%q，%v", b, err)
	}
	if _, err := os.Stat(paths.DBPath()); !os.IsNotExist(err) {
		t.Errorf("冷启动时不该建库：%v", err)
	}

	// 有运行记录：registry（周期 6 小时）与 brew（周期 1 小时）还没有到周期，conan 与 support 到了。
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	recordRun(t, st, "registry", store.StatusOK, ago(2*time.Hour), "")
	recordRun(t, st, "conan", store.StatusOK, ago(7*time.Hour), "")
	recordRun(t, st, "support", store.StatusOK, ago(25*time.Hour), "")
	recordRun(t, st, "brew", store.StatusOK, ago(10*time.Minute), "")
	// conan 最近的一次运行失败了：上一次成功的时间没有变，它仍然到了周期，下一次运行补上。
	recordRun(t, st, "conan", store.StatusFailed, ago(time.Hour), "接口连不上")
	st.Close()
	report, err = RunDue(paths, DueOptions{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if report.ColdStart || !reflect.DeepEqual(report.Jobs, []string{"conan", "support"}) {
		t.Errorf("到了周期的只有 conan 与 support：%+v", report)
	}
	if got := reasons(report); got["registry"] != "没有到周期" || got["conan"] != "到了周期" || got["brew"] != "没有到周期" {
		t.Errorf("原因不对：%v", got)
	}
	for _, it := range report.Each {
		if it.Job == "conan" && (it.LastOKAt != store.UTC(ago(7*time.Hour)) || it.PeriodHours != 6) {
			t.Errorf("conan 应写着上一次成功的时刻与周期：%+v", it)
		}
	}

	// 手动指定：只运行给出的几件，不看周期；次序仍是运行的次序。
	report, err = RunDue(paths, DueOptions{Now: now, Jobs: []string{"brew", "registry"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.Jobs, []string{"registry", "brew"}) || reasons(report)["registry"] != "手动指定" {
		t.Errorf("手动指定的几件都应运行：%+v", report)
	}

	// 手动运行没有指定要运行哪几件：流水线把 DueJobs 里的全部放进 Jobs，都没有到周期时也都运行。
	report, err = RunDue(paths, DueOptions{Now: now, Jobs: DueJobs})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.Jobs, DueJobs) || reasons(report)["brew"] != "手动指定" {
		t.Errorf("手动运行没有指定时应全部运行：%+v", report)
	}

	// 都没有到周期时：要运行的几件事是空的，--write 写出的每一行都是 skip。
	fresh := Paths{DataDir: t.TempDir(), RunDir: t.TempDir()}
	st, err = OpenStore(fresh)
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range DueJobs {
		recordRun(t, st, job, store.StatusOK, ago(5*time.Minute), "")
	}
	st.Close()
	list = fresh.RunDir + "/jobs.txt"
	report, err = RunDue(fresh, DueOptions{Now: now, Write: list})
	if err != nil {
		t.Fatal(err)
	}
	if report.ColdStart || report.Jobs == nil || len(report.Jobs) != 0 {
		t.Errorf("都没有到周期时应没有要运行的（空的数组，不是 null）：%+v", report)
	}
	if b, err := os.ReadFile(list); err != nil || string(b) != "registry skip\nconan skip\nsupport skip\nbrew skip\n" {
		t.Errorf("都没有到周期时 --write 写出的每一行应是 skip：%q，%v", b, err)
	}

	// 不认识的事：报错，不写出任何东西。
	if _, err = RunDue(fresh, DueOptions{Jobs: []string{"export"}}); !errors.Is(err, ErrUnknownJob) || !strings.Contains(err.Error(), "export") {
		t.Errorf("给出了不认识的事应报错并写明是哪一个，得到 %v", err)
	}
}
