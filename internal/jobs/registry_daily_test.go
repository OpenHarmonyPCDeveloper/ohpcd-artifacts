package jobs

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// 版本标签没有变的包，每天（UTC）第一次运行时重新取文件列表页：维护者可以给已有的版本补传文件。
// 当天已经取到的，这一天的其余运行不再取；上一轮没取到的，每一轮都取。
func TestRunRegistryRefetchesUnchangedOnceADay(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6"), pkg("charset-normalizer", "3.4.9"), pkg("gsd", "5.0.1")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	f.pages["charset-normalizer"] = "<html><body>" + anchor("charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "e1") + "</body></html>"
	f.pages["gsd"] = "<html><body>" + anchor("gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "d1") + "</body></html>"
	sec := config.Secrets{RegistryToken: "t"}
	_, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 3 || details.Files.Skipped != 0 {
		t.Fatalf("第一次运行应当取 3 页：%+v", details.Files)
	}

	// 同一天再运行：三个包的标签都没有变，今天都取过，不再取。
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 0 || details.Files.Skipped != 3 {
		t.Fatalf("同一天再运行不应当再取：%+v", details.Files)
	}

	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	yesterday := time.Now().UTC().Add(-24*time.Hour).Format("2006-01-02") + "T04:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// numpy 记成昨天取的；charset-normalizer 今天取过但上一轮没取到；gsd 今天取到了。
	exec(`UPDATE registry_packages SET files_checked_at = ? WHERE name = 'numpy'`, yesterday)
	exec(`UPDATE registry_packages SET files_status = 'error: HTTP 500' WHERE name = 'charset-normalizer'`)

	// 新的一天：numpy 重新取；没取到的再取；今天取过的 gsd 不取。numpy 的页面多了一个文件，补进库里。
	f.pages["numpy"] += anchor("numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "a2")
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 2 || details.Files.Skipped != 1 || details.Files.Failed != 0 {
		t.Fatalf("新的一天应当取 numpy 与 charset-normalizer 两页：%+v", details.Files)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM registry_files f JOIN registry_packages p ON p.id = f.package_id
		WHERE p.name = 'numpy'`); n != 2 {
		t.Fatalf("补传的文件应当进库：numpy 应当有 2 个文件，得到 %d", n)
	}
	var status string
	if err := st.DB().QueryRow(`SELECT files_status FROM registry_packages WHERE name = 'charset-normalizer'`).Scan(&status); err != nil || status != "ok" {
		t.Fatalf("没取到的包重取之后应当记成取到：%v %q", err, status)
	}

	// --refetch-files：全部都取，不管今天取没取过。
	_, details, err = RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{RefetchFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Files.Checked != 3 || details.Files.Skipped != 0 {
		t.Fatalf("要求全部重取时应当取 3 页：%+v", details.Files)
	}
}

// 每一轮的日志里写出这一轮取了多少页、跳过多少页（架构会话第 11 条）：只读核对「每天一次」时看这一行。
func TestRunRegistryLogsFileCounts(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6"), pkg("gsd", "5.0.1")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	f.pages["gsd"] = "<html><body>" + anchor("gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "d1") + "</body></html>"
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	sec := config.Secrets{RegistryToken: "t"}
	for i := 0; i < 2; i++ {
		if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, log); err != nil {
			t.Fatal(err)
		}
	}
	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	var counts []string
	for _, l := range lines {
		if strings.Contains(l, "文件列表页取完") {
			counts = append(counts, l)
		}
	}
	if len(counts) != 2 {
		t.Fatalf("每一轮应当各有一行统计：%q", logs.String())
	}
	// 第一轮取 2 页；第二轮同一天再运行，两个包都取过，跳过 2 页。
	for i, want := range []string{"checked=2 skipped=0 failed=0", "checked=0 skipped=2 failed=0"} {
		for _, part := range strings.Fields(want) {
			if !strings.Contains(counts[i], part) {
				t.Errorf("第 %d 轮的统计里应当有 %s：%s", i+1, part, counts[i])
			}
		}
	}
}
