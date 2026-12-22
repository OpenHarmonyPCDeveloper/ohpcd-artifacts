package jobs

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// registrySecrets 是测试里交给采集的认证信息（替身不核对它）。
var registrySecrets = config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}

// sizeLine 是 wheelSizes 里「大小取到了」的一个文件的那一行。
func sizeLine(name, version, filename string) string {
	return name + "|" + version + "|已记下|" + filename + "|" + strconv.FormatInt(sizeOf(filename), 10)
}

// twoFileFixture 是一个还没有采集过的替身：numpy 2.2.6 有两个本平台的 wheel 文件，gsd 5.0.1 有一个。
// 记字段形状的那一次请求取的是 numpy（它的本平台 wheel 文件最多），所以 gsd 的版本详情接口怎么回答都不影响记字段形状。
func twoFileFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6"), pkg("gsd", "5.0.1")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") +
		anchor("numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "a2") + "</body></html>"
	f.pages["gsd"] = "<html><body>" + anchor("gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", "d1") + "</body></html>"
	return f
}

// 取文件大小（架构会话第 52 条、第 53 条）：采集到文件列表页以后，为本平台有 wheel 文件的每个版本请求一次版本详情接口，
// 把应答里每个文件的大小（字节）记进库，并记下「取大小时这个版本标签的推送时间」。以后的运行里推送时间没有变的版本不再请求；
// 版本标签重新推送、或者已取过的版本多了一个文件时，这一个版本再请求一次。原有文件的大小不因为重新采集而丢掉。
func TestRegistryFetchesFileSizes(t *testing.T) {
	f := wheelsFixture(t)
	want := []string{
		sizeLine("charset-normalizer", "3.4.9", "charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("gsd", "5.0.1", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl"),
		sizeLine("numpy", "1.26.4", "numpy-1.26.4-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp314-cp314-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp315-cp315-ohos_aarch64.whl"),
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("第一次采集以后文件的大小不对：\n 得到 %q\n 要是 %q", got, want)
	}
	if got := f.calls(); got != 1+wheelsFixtureSizedVersions {
		t.Fatalf("第一次采集应当请求版本详情接口 %d 次（取大小 %d 次，记字段形状 1 次），实际 %d 次",
			1+wheelsFixtureSizedVersions, wheelsFixtureSizedVersions, got)
	}

	// 第二次运行：版本与文件都重新写了一遍，大小还在；推送时间没有变，不请求。
	_, details, err := RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{}) || f.calls() != 1+wheelsFixtureSizedVersions {
		t.Fatalf("推送时间没有变时不应当请求：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("第二次运行以后大小应当还在：\n 得到 %q\n 要是 %q", got, want)
	}

	// numpy 1.26.4 的版本标签重新推送（推送时间变了）：这一个版本再请求一次。
	numpy := pkg("numpy", "2.2.6", "1.26.4")
	numpy["tags"].([]any)[1].(map[string]any)["last_pusher"].(map[string]any)["push_at"] = "2026-07-01T00:00:00Z"
	f.pypiList = []map[string]any{numpy, pkg("gsd", "5.0.1"), pkg("charset-normalizer", "3.4.9", "3.4.7")}
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 2+wheelsFixtureSizedVersions {
		t.Fatalf("版本标签重新推送时只应当再请求这一个版本：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("重新推送以后大小应当不变：\n 得到 %q\n 要是 %q", got, want)
	}

	// 已取过的版本（numpy 1.26.4）多了一个本平台的 wheel 文件（重新取文件列表页时看到）：这一个版本再请求一次，
	// 新文件有了大小，原有文件的大小不变。
	f.pages["numpy"] = strings.Replace(f.pages["numpy"], "</body>",
		anchor("numpy-1.26.4-cp313-cp313-ohos_aarch64.whl", "b3")+"</body>", 1)
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{RefetchFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 3+wheelsFixtureSizedVersions {
		t.Fatalf("已取过的版本多了文件时只应当再请求这一个版本：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
	}
	// 库里按文件名排序：新文件排在 numpy 1.26.4 的 cp312 文件后面、numpy 2.2.6 的文件前面。
	want = append(want[:3], append([]string{sizeLine("numpy", "1.26.4", "numpy-1.26.4-cp313-cp313-ohos_aarch64.whl")}, want[3:]...)...)
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, want) {
		t.Fatalf("多了一个文件以后的大小不对：\n 得到 %q\n 要是 %q", got, want)
	}
}

// 接口对一个版本回答 404：运行照常成功，记一条告警，这个文件的大小不记成取过；结果里它算在「回答 404」里；
// 每一次运行都再请求，接口恢复以后取到（架构会话第 53 条）。
func TestRegistryFileSizeNotFoundIsRetriedNextRound(t *testing.T) {
	f := twoFileFixture(t)
	f.versionDetailStatus["gsd@5.0.1"] = http.StatusNotFound
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	_, details, err := RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, log)
	if err != nil {
		t.Fatalf("接口对一个版本回答 404 时运行不应当出错：%v", err)
	}
	want := SizesStats{Fetched: 1, NotFound: 1, FailedNames: []string{"gsd@5.0.1（接口回答 404）"}}
	if !reflect.DeepEqual(details.Sizes, want) {
		t.Fatalf("结果里取到的、回答 404 的数不对：\n 得到 %+v\n 要是 %+v", details.Sizes, want)
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{
		"gsd|5.0.1|没有取到|gsd-5.0.1-cp311-abi3-ohos_aarch64.whl|没有大小",
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl"),
	}) {
		t.Fatalf("回答 404 的版本不应当记成取过：%q", got)
	}
	if n := strings.Count(logs.String(), "文件的大小没有取到，下一轮再取"); n != 1 || !strings.Contains(logs.String(), "version=5.0.1") {
		t.Errorf("应当为回答 404 的版本记一条告警，写明是哪一个版本；日志是：\n%s", logs.String())
	}
	if got := f.calls(); got != 1+2 {
		t.Fatalf("第一次运行应当请求 3 次（记字段形状 1 次，取大小 2 次），实际 %d 次", got)
	}
	// 第二次运行：这一个版本再请求，其余的不请求。
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{NotFound: 1, FailedNames: []string{"gsd@5.0.1（接口回答 404）"}}) || f.calls() != 1+2+1 {
		t.Fatalf("第二次运行应当只再请求回答 404 的那一个版本：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
	}
	// 接口恢复：取到。
	delete(f.versionDetailStatus, "gsd@5.0.1")
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 1+2+1+1 {
		t.Fatalf("接口恢复以后应当取到这一个版本：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{
		sizeLine("gsd", "5.0.1", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl"),
	}) {
		t.Fatalf("接口恢复以后应当记下大小：%q", got)
	}
}

// 别的失败（接口回答 401、403、400；应答里没有 files）：与 404 一样，运行照常成功，记一条告警，不记成取过，下一次运行再请求；
// 结果里算在「别的失败」里，告警与结果里写明类别。接口回答 401、403（令牌或权限不对）时不重试：这一个版本只请求一次。
func TestRegistryFileSizeOtherFailures(t *testing.T) {
	for _, c := range []struct {
		name     string
		set      func(f *fixture)
		category string
	}{
		{"接口回答 401", func(f *fixture) { f.versionDetailStatus["gsd@5.0.1"] = http.StatusUnauthorized }, "接口回答 401"},
		{"接口回答 403", func(f *fixture) { f.versionDetailStatus["gsd@5.0.1"] = http.StatusForbidden }, "接口回答 403"},
		{"接口回答 400", func(f *fixture) { f.versionDetailStatus["gsd@5.0.1"] = http.StatusBadRequest }, "接口回答 400"},
		{"应答里没有 files", func(f *fixture) { f.versionDetailBare["gsd@5.0.1"] = true }, "应答里没有 files"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := twoFileFixture(t)
			c.set(f)
			var logs bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logs, nil))
			_, details, err := RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, log)
			if err != nil {
				t.Fatalf("运行不应当因为一个版本的大小没有取到而出错：%v", err)
			}
			want := SizesStats{Fetched: 1, Failed: 1, FailedNames: []string{"gsd@5.0.1（" + c.category + "）"}}
			if !reflect.DeepEqual(details.Sizes, want) {
				t.Fatalf("结果里取到的、别的失败的数不对：\n 得到 %+v\n 要是 %+v", details.Sizes, want)
			}
			// 日志里带空格的值用引号括起来。
			if !strings.Contains(logs.String(), "category="+strconv.Quote(c.category)) || !strings.Contains(logs.String(), "version=5.0.1") {
				t.Errorf("告警里应当写明类别与版本；日志是：\n%s", logs.String())
			}
			if got := f.calls(); got != 1+2 {
				t.Fatalf("第一次运行应当请求 3 次（记字段形状 1 次，取大小 2 次），实际 %d 次", got)
			}
			// 下一次运行再请求这一个版本。
			_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, log)
			if err != nil {
				t.Fatal(err)
			}
			if details.Sizes.Failed != 1 || f.calls() != 1+2+1 {
				t.Fatalf("第二次运行应当只再请求没有取到的那一个版本：结果 %+v，调用了 %d 次", details.Sizes, f.calls())
			}
		})
	}
}

// 取到了版本详情，但应答里有一个文件没有大小：有大小的文件记下大小；没有大小的文件不记，这个版本不记成取过，
// 结果里记进 unknown_files，下一次运行再请求；应答里有了大小以后取到。
func TestRegistryFileSizeMissingInResponse(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") +
		anchor("numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", "a2") + "</body></html>"
	f.noSize["numpy-2.2.6-cp313-cp313-ohos_aarch64.whl"] = true
	_, details, err := RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1, UnknownFiles: 1}) {
		t.Fatalf("结果里应当记一个版本取到、一个文件没有大小：%+v", details.Sizes)
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{
		"numpy|2.2.6|没有取到|numpy-2.2.6-cp312-cp312-ohos_aarch64.whl|" + strconv.FormatInt(sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"), 10),
		"numpy|2.2.6|没有取到|numpy-2.2.6-cp313-cp313-ohos_aarch64.whl|没有大小",
	}) {
		t.Fatalf("有文件没有大小时这个版本不应当记成取过：%q", got)
	}
	delete(f.noSize, "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl")
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 1+1+1 {
		t.Fatalf("应答里有了大小以后应当取到：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"),
		sizeLine("numpy", "2.2.6", "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl"),
	}) {
		t.Fatalf("应答里有了大小以后两个文件都应当有大小：%q", got)
	}
}

// 保护：连续 20 个版本取不到时，这一轮停掉取大小这一步（已经在进行的请求做完为止），运行照常成功，结果里记 stopped；
// 下一轮再取。
func TestRegistryFileSizesStopAfterConsecutiveFailures(t *testing.T) {
	f := newFixture(t)
	var versions []string
	var page strings.Builder
	page.WriteString("<html><body>")
	for i := 0; i < 25; i++ {
		v := fmt.Sprintf("1.%d.0", i)
		versions = append(versions, v)
		page.WriteString(anchor("many-"+v+"-cp312-cp312-ohos_aarch64.whl", "s"))
		f.versionDetailStatus["many@"+v] = http.StatusNotFound
	}
	page.WriteString("</body></html>")
	f.pypiList = []map[string]any{pkg("many", versions...)}
	f.pages["many"] = page.String()
	cfg := f.config()
	cfg.Registry.DetailThreads = 2
	_, details, err := RunRegistry(context.Background(), cfg, registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatalf("连续取不到时运行不应当出错：%v", err)
	}
	// 同时进行的请求最多 2 个：第 20 个失败时停掉；这时最多还有 2 个版本已经交给请求方（一个在请求，一个在停掉以前的瞬间刚拿到），它们也做完。
	if !details.Sizes.Stopped || details.Sizes.Failed != 0 || details.Sizes.NotFound < 20 || details.Sizes.NotFound > 20+2 ||
		len(details.Sizes.FailedNames) != details.Sizes.NotFound {
		t.Fatalf("连续 20 个取不到时应当停掉：%+v", details.Sizes)
	}
	if got := f.calls(); got != 1+details.Sizes.NotFound {
		t.Fatalf("停掉以后不应当再请求：调用了 %d 次，取不到 %d 个", got, details.Sizes.NotFound)
	}
	// 接口恢复：下一轮把 25 个版本都取到。
	f.versionDetailStatus = map[string]int{}
	_, details, err = RunRegistry(context.Background(), cfg, registrySecrets, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if details.Sizes.Stopped || details.Sizes.Fetched != 25 || details.Sizes.NotFound != 0 {
		t.Fatalf("接口恢复以后下一轮应当把 25 个版本都取到：%+v", details.Sizes)
	}
	got := wheelSizes(t, f)
	if len(got) != 25 {
		t.Fatalf("接口恢复以后应当有 25 个文件：%q", got)
	}
	for _, line := range got {
		if !strings.Contains(line, "|已记下|") || strings.HasSuffix(line, "|没有大小") {
			t.Fatalf("接口恢复以后每个文件都应当有大小：%q", got)
		}
	}
}

// 只采集一个包时只给它取大小；要求不取文件列表页时也不取大小。
func TestRegistryFileSizesFollowOnlyAndSkipFiles(t *testing.T) {
	f := twoFileFixture(t)
	_, details, err := RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{Only: []string{"pypi/gsd"}}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 1+1 {
		t.Fatalf("只采集 gsd 时只应当给它取大小（另有一次是记字段形状）：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{sizeLine("gsd", "5.0.1", "gsd-5.0.1-cp311-abi3-ohos_aarch64.whl")}) {
		t.Fatalf("只采集 gsd 时的结果不对：%q", got)
	}
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths,
		RegistryOptions{Only: []string{"pypi/numpy"}, SkipFiles: true}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{}) || f.calls() != 1+1 {
		t.Fatalf("不取文件列表页时不应当取大小：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
	_, details, err = RunRegistry(context.Background(), f.config(), registrySecrets, f.paths, RegistryOptions{Only: []string{"pypi/numpy"}}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(details.Sizes, SizesStats{Fetched: 1}) || f.calls() != 1+1+1 {
		t.Fatalf("只采集 numpy 时只应当给它取大小：%+v，调用了 %d 次", details.Sizes, f.calls())
	}
}
