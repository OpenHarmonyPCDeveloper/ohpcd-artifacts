package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// allItems 是不按天判断时的几件事：四件事都要运行。
func allItems() []CollectItem {
	items := []CollectItem{}
	for _, job := range DueJobs {
		items = append(items, CollectItem{Job: job, Run: true})
	}
	return items
}

// collect 按次序运行要运行的每一件事；一件事没有成功不影响后面的几件事；退出码取没有成功的那几件事里最要紧的一个。
func TestRunCollectRunsEveryJobEvenAfterFailures(t *testing.T) {
	var order []string
	// 每一件事记住自己的名字，核对运行的次序；registry、conan、brew 三件事以不同的原因没有成功。
	runners := map[string]collectRunner{}
	for _, job := range DueJobs {
		job := job
		var err error
		switch job {
		case "registry":
			err = ErrRegistryAuth
		case "conan":
			err = ErrAlreadyRunning
		case "brew":
			err = errors.New("配方仓库取不到")
		}
		runners[job] = func(ctx context.Context) (any, any, error) {
			order = append(order, job)
			if err != nil {
				return nil, nil, err
			}
			return map[string]any{"job": job}, nil, nil
		}
	}
	report := runCollect(context.Background(), allItems(), runners)

	if want := []string{"registry", "conan", "support", "brew"}; !reflect.DeepEqual(order, want) {
		t.Errorf("四件事应各运行一次、按次序运行，即使前面的事没有成功：%v", order)
	}
	if report.Failed != 3 || report.ExitCode != 1 {
		t.Errorf("没有成功的应是 3 件，退出码应是 1（有出错的事）：%+v", report)
	}
	if len(report.Jobs) != 4 {
		t.Fatalf("报告里应有四件事：%+v", report.Jobs)
	}
	reg, conan, support, brew := report.Jobs[0], report.Jobs[1], report.Jobs[2], report.Jobs[3]
	if reg.OK || reg.ExitCode != 4 || !strings.Contains(reg.Error, "制品仓的认证失败") {
		t.Errorf("registry 应记下制品仓的认证失败（退出码 4）：%+v", reg)
	}
	if conan.OK || conan.ExitCode != 3 {
		t.Errorf("conan 应记下已有运行在进行（退出码 3）：%+v", conan)
	}
	if !support.OK || support.ExitCode != 0 || support.Error != "" || support.Result == nil {
		t.Errorf("support 应是成功的，带着它自己的报告：%+v", support)
	}
	if brew.OK || brew.ExitCode != 1 || brew.Error != "配方仓库取不到" {
		t.Errorf("brew 应记下出错的原因（退出码 1）：%+v", brew)
	}

	// 输出的写法：没有成功的事不带 result、details 两项（不是 null）；没有运行的事带着原因，不算没有成功。
	b, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if strings.Contains(out, `"result":null`) || strings.Contains(out, `"details":null`) {
		t.Errorf("输出里不应有 null 的报告：%s", out)
	}
	if !strings.Contains(out, `"result":{"job":"support"}`) || !strings.Contains(out, `"exit_code":4`) || !strings.Contains(out, `"error":"制品仓的认证失败"`) {
		t.Errorf("输出里应有 support 自己的报告与 registry 的退出码：%s", out)
	}
}

// 没有运行的几件事不算没有成功；退出码按 1、3、4 的次序取最要紧的一个；都成功时是 0。
func TestCollectExitCodeAndSkippedJobs(t *testing.T) {
	skipped := []CollectItem{{Job: "registry", Run: false, Reason: "今天已经成功运行过"}}
	if report := runCollect(context.Background(), skipped, map[string]collectRunner{}); report.Failed != 0 || report.ExitCode != 0 {
		t.Errorf("没有运行的事不算没有成功：%+v", report)
	}
	for _, c := range []struct {
		codes []int
		want  int
	}{
		{nil, 0},
		{[]int{4}, 4},
		{[]int{4, 4}, 4},
		{[]int{4, 3}, 3},
		{[]int{3, 4}, 3},
		{[]int{4, 1}, 1},
		{[]int{1, 3, 4}, 1},
	} {
		if got := collectExitCode(c.codes); got != c.want {
			t.Errorf("collectExitCode(%v) 应是 %d，得到 %d", c.codes, c.want, got)
		}
	}
}

// --due：今天都已经成功运行过时四件事都不运行，各自带着原因；这时不会去采集（不需要联网）。
func TestRunCollectDueSkipsJobsThatSucceededToday(t *testing.T) {
	paths := Paths{DataDir: t.TempDir(), RunDir: t.TempDir()}
	st, err := OpenStore(paths)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, job := range DueJobs {
		recordRun(t, st, job, store.StatusOK, now.Add(-5*time.Minute), "")
	}
	st.Close()
	report, err := RunCollect(context.Background(), config.Config{}, config.Secrets{}, paths, CollectOptions{Due: true}, testLogger())
	if err != nil {
		t.Fatal(err)
	}
	if !report.Due || report.Failed != 0 || report.ExitCode != 0 || len(report.Jobs) != 4 {
		t.Fatalf("今天都已经成功运行过时不应有运行的事：%+v", report)
	}
	for i, item := range report.Jobs {
		if item.Run || item.OK || item.Job != DueJobs[i] || item.Reason != "今天已经成功运行过" {
			t.Errorf("第 %d 件事应是不运行、原因写明今天已经成功运行过：%+v", i, item)
		}
	}
}
