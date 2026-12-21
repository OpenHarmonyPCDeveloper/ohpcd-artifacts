package jobs

import (
	"context"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/cnb"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// 并行运行期间（设置里 platform.write 为假）组件不写平台的表，也不要求有平台数据库的地址。
// 切换以后为真而没有地址时，写不了平台的表，要说清原因。
func TestWritePlatformSwitch(t *testing.T) {
	f := newFixture(t)
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	cfg := f.config()
	if cfg.Platform.Write {
		t.Fatal("默认不写平台的表")
	}
	res, err := writePlatform(ctx, cfg, config.Secrets{}, st, supportTargets(), f.log)
	if err != nil || res != nil {
		t.Fatalf("platform.write 为假时什么也不该做：%v %v", res, err)
	}
	cfg.Platform.Write = true
	res, err = writePlatform(ctx, cfg, config.Secrets{DatabaseURL: "  "}, st, supportTargets(), f.log)
	if err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有平台数据库的地址时应当报错：%v", err)
	}
	if res != nil {
		t.Fatalf("出错时不应有写成的表：%v", res)
	}
}

// conan 这件事涉及的表：reg_packages，不删除；映像里的说明是空时保留平台里的说明（架构会话第 20 条第三节第 1 点）。
// 制品仓同步写 reg_packages 时不带这个开关。
func TestConanTargets(t *testing.T) {
	got := conanTargets()
	want := []platformTarget{{table: "reg_packages", opts: platform.ApplyOptions{SkipDelete: "Conan 采集不删除", KeepEmptyDescription: true}}}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("conan 这件事的表不对：得到 %+v，要的是 %+v", got, want)
	}
	for _, tg := range registryTargets(config.Default(), config.Secrets{}, RegistryOptions{}, []cnb.Result{{Slug: "conan", Type: "conan", Pulled: 10}}) {
		if tg.table == "reg_packages" && tg.opts.KeepEmptyDescription {
			t.Errorf("制品仓同步写 reg_packages 时不该带保留说明的开关：%+v", tg)
		}
	}
}

// 写不了平台的表时，这件事的运行记为失败，结果里没有 platform 一项；并行运行期间也没有这一项。
func TestRegistryJobReportsPlatformWriteFailure(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	report, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatalf("并行运行期间不写平台的表，不该出错：%v", err)
	}
	if _, ok := report["platform"]; ok {
		t.Fatal("并行运行期间结果里不该有 platform 一项")
	}
	cfg := f.config()
	cfg.Platform.Write = true
	report, _, err = RunRegistry(context.Background(), cfg, sec, f.paths, RegistryOptions{}, f.log)
	if err == nil || !strings.Contains(err.Error(), "OHPCD_DB_URL") {
		t.Fatalf("没有地址时这件事应当失败并说明原因：%v", err)
	}
	if _, ok := report["platform"]; ok {
		t.Fatal("没有写成的表时结果里不该有 platform 一项")
	}
}

// registry 这件事涉及的表：python_packages 与 reg_packages。平台上的删除与映像里的删除同时进行——
// 只有这一次完整地同步过、同步没有出错、取详情失败的包不超过 20% 的仓才删；只采集给出的几个包时不删。
func TestRegistryTargets(t *testing.T) {
	cfg := config.Default()
	cfg.Registry.Registries = []string{"pypi", "conan", "other"}
	cfg.Registry.PurgeRegistries = []string{"pypi", "conan"}
	none := config.Secrets{}
	ok := []cnb.Result{{Slug: "pypi", Type: "pypi", Pulled: 100}, {Slug: "conan", Type: "conan", Pulled: 10}}
	got := registryTargets(cfg, none, RegistryOptions{}, ok)
	want := []platformTarget{{table: "python_packages", opts: platform.ApplyOptions{Purge: true}},
		{table: "reg_packages", opts: platform.ApplyOptions{Purge: true, URLPattern: "%/conan/%"}},
		{table: "reg_packages", opts: platform.ApplyOptions{SkipDelete: "前面已经按仓库写过"}}}
	if len(got) != len(want) {
		t.Fatalf("应当写 %d 次，实际 %d： %+v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 次不对：得到 %+v，要的是 %+v", i+1, got[i], want[i])
		}
	}
	// conan 仓取详情失败的包超过 20%：映像里不删，平台上也不删；pypi 不受影响。
	got = registryTargets(cfg, none, RegistryOptions{}, []cnb.Result{{Slug: "pypi", Pulled: 100}, {Slug: "conan", Pulled: 10, Skipped: 3}})
	if !got[0].opts.Purge || got[1].opts.Purge || !strings.Contains(got[1].opts.SkipDelete, "conan") {
		t.Fatalf("conan 仓取详情失败的包超过 20%% 时不该删：%+v", got)
	}
	// pypi 仓同步出错、或这一次没有同步它：python_packages 不删。
	for _, res := range [][]cnb.Result{{{Slug: "pypi", Pulled: 100, Error: "boom"}, {Slug: "conan", Pulled: 10}}, {{Slug: "conan", Pulled: 10}}} {
		if got := registryTargets(cfg, none, RegistryOptions{}, res); got[0].opts.Purge || got[0].opts.SkipDelete == "" {
			t.Fatalf("pypi 没有同步成功时不该删：%+v", got[0])
		}
	}
	// 列表是空的（0 个包）：不删。
	if got := registryTargets(cfg, none, RegistryOptions{}, []cnb.Result{{Slug: "pypi", Pulled: 100}, {Slug: "conan"}}); got[1].opts.Purge {
		t.Fatalf("conan 仓是空的时候不该删：%+v", got[1])
	}
	// 只采集给出的几个包：不删除任何行。
	got = registryTargets(cfg, none, RegistryOptions{Only: []string{"pypi/numpy", "conan/zlib"}}, ok)
	for i, tg := range got {
		if tg.opts.Purge || !strings.Contains(tg.opts.SkipDelete, "只采集给出的几个包") {
			t.Errorf("第 %d 次不该删：%+v", i+1, tg)
		}
	}
	// 只同步整个 conan 仓：conan 可以删，pypi 这一次没有同步。
	got = registryTargets(cfg, none, RegistryOptions{Only: []string{"conan"}}, []cnb.Result{{Slug: "conan", Pulled: 10}})
	if got[0].opts.Purge || !got[1].opts.Purge {
		t.Fatalf("只同步 conan 仓时不对：%+v", got)
	}
	// 环境变量把删除名单定成只有 pypi：不按仓库删除，python_packages 仍然可以删。
	got = registryTargets(cfg, config.Secrets{PurgeRegistries: "pypi"}, RegistryOptions{}, ok)
	if len(got) != 2 || !got[0].opts.Purge || got[1].opts.Purge || got[1].opts.SkipDelete == "" {
		t.Fatalf("删除名单里只有 pypi 时不对：%+v", got)
	}
	// 删除名单里没有 pypi：python_packages 也不删。
	if got := registryTargets(cfg, config.Secrets{PurgeRegistries: "conan"}, RegistryOptions{}, ok); got[0].opts.Purge || !got[1].opts.Purge {
		t.Fatalf("删除名单里没有 pypi 时 python_packages 不该删：%+v", got)
	}
}
