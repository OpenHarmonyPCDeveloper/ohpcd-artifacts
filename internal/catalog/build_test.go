package catalog

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

const buildNow = "2026-12-23T00:00:00Z"

func newBuildStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "artifacts.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func execBuild(t *testing.T, st *store.Store, query string, args ...any) {
	t.Helper()
	if _, err := st.DB().Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// addRegistryPackage 在组件的库里放一个 PyPI 仓库的包、一个版本和一个文件。
func addRegistryPackage(t *testing.T, st *store.Store, pkg, version, filename, platform string, ohosWheel, listed int) {
	t.Helper()
	db := st.DB()
	res, err := db.Exec(`INSERT INTO registry_packages (registry, name, listed, first_seen, last_seen) VALUES ('pypi', ?, ?, ?, ?)`,
		pkg, listed, buildNow, buildNow)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := db.Exec(`INSERT INTO registry_versions (package_id, name, first_seen, last_seen) VALUES (?, ?, ?, ?)`,
		id, version, buildNow, buildNow); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO registry_files (package_id, version, filename, kind, python_tag, abi_tag, platform_tag, is_ohos_wheel, first_seen, last_seen)
	    VALUES (?, ?, ?, 'wheel', 'cp312', 'cp312', ?, ?, ?, ?)`, id, version, filename, platform, ohosWheel, buildNow, buildNow); err != nil {
		t.Fatal(err)
	}
}

// addPlatformPackage 在平台表的映像里放一个包版本；inRegistry 表示它登记了上传时间或制品仓地址。
func addPlatformPackage(t *testing.T, st *store.Store, name, version string, inRegistry bool) {
	t.Helper()
	uploaded, address := any(nil), any(nil)
	if inRegistry {
		uploaded = buildNow
	}
	execBuild(t, st, `INSERT INTO py_packages (name, version, category, uploaded_at, registry_address, created_at, updated_at)
	    VALUES (?, ?, 'utilities', ?, ?, ?, ?)`, name, version, uploaded, address, buildNow, buildNow)
}

func addSupport(t *testing.T, st *store.Store, name, flag string) {
	t.Helper()
	execBuild(t, st, `INSERT INTO py_support (name, version, flag, category, first_seen, last_seen) VALUES (?, '1.0', ?, '', ?, ?)`,
		name, flag, buildNow, buildNow)
}

// 库里有了本平台的 wheel 文件以后，状态按「有没有为本平台编译的 wheel 文件」判定，与网站的支持列表接口相同。
func TestBuildPythonStatusByPlatformWheel(t *testing.T) {
	st := newBuildStore(t)

	const ohos = "ohos_aarch64"
	addRegistryPackage(t, st, "withwheel", "1.0", "withwheel-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1, 1)
	addPlatformPackage(t, st, "withwheel", "1.0", true)
	addSupport(t, st, "withwheel", "是")

	// 制品仓里有本平台 wheel 文件、支持列表里标记却是「否」的包（网站上的 53 个这一类）：按文件算，已适配。
	addRegistryPackage(t, st, "flagno-wheel", "2.0", "flagno_wheel-2.0-cp313-cp313-ohos_aarch64.whl", ohos, 1, 1)
	addPlatformPackage(t, st, "flagno-wheel", "2.0", false)
	addSupport(t, st, "flagno-wheel", "否")

	// 制品仓里有这个包、但没有本平台的 wheel 文件（网站上的 89 个这一类）：原来是已适配，现在是适配中。
	addPlatformPackage(t, st, "inregistry-nowheel", "3.0", true)
	addSupport(t, st, "inregistry-nowheel", "是")

	// 只有平台标记不是本平台的 wheel 文件：不算。
	addRegistryPackage(t, st, "anyonly", "1.0", "anyonly-1.0-py3-none-any.whl", "any", 0, 1)
	addPlatformPackage(t, st, "anyonly", "1.0", true)
	addSupport(t, st, "anyonly", "是")

	// 包版本不在映像的 python_packages 里：平台的 python_wheels 不会有这一行，不算。
	addRegistryPackage(t, st, "orphanwheel", "1.0", "orphanwheel-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1, 1)
	addSupport(t, st, "orphanwheel", "是")

	// 版本标签是 latest、包不在列表里：与将要写进 python_wheels 的行一样不算。
	addRegistryPackage(t, st, "latestonly", "latest", "latestonly-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1, 1)
	addSupport(t, st, "latestonly", "是")
	addRegistryPackage(t, st, "unlisted", "1.0", "unlisted-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1, 0)
	addPlatformPackage(t, st, "unlisted", "1.0", true)
	addSupport(t, st, "unlisted", "是")

	// 没有本平台 wheel 文件的包：支持列表里这个包名有一行标记「否」就是验证通过，不区分大小写、去掉首尾空白。
	addSupport(t, st, "pure", "否")
	addSupport(t, st, "Mixed", "是")
	addSupport(t, st, " mixed ", "否")
	addSupport(t, st, "pending", "是")
	addSupport(t, st, "Pending2", "是")
	addSupport(t, st, "pending2 ", "是")

	got, err := BuildPythonStatus(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"withwheel":          StatusAdapted,
		"flagno-wheel":       StatusAdapted,
		"inregistry-nowheel": StatusInProgress,
		"anyonly":            StatusInProgress,
		"orphanwheel":        StatusInProgress,
		"latestonly":         StatusInProgress,
		"unlisted":           StatusInProgress,
		"pure":               StatusPurePython,
		"Mixed":              StatusPurePython,
		" mixed ":            StatusPurePython,
		"pending":            StatusInProgress,
		"Pending2":           StatusInProgress,
		"pending2 ":          StatusInProgress,
	}
	if len(got) != len(want) {
		t.Fatalf("条数不对: 得到 %d，应当 %d", len(got), len(want))
	}
	byName := map[string]StatusEntry{}
	for _, e := range got {
		byName[e.Name] = e
	}
	for name, status := range want {
		if e := byName[name]; e.Status != status {
			t.Errorf("%s 的状态不对: 得到 %s，应当 %s", name, e.Status, status)
		}
	}
	// 分类与版本照支持列表的行；空的分类写成 other。
	if e := byName["withwheel"]; e.Category != "other" || e.Version != "1.0" {
		t.Errorf("分类或版本不对: %+v", e)
	}
	// 行按包名排序（按 Unicode 码位）。
	names := make([]string, len(got))
	for i, e := range got {
		names[i] = e.Name
	}
	if !slices.IsSorted(names) {
		t.Errorf("没有按包名排序: %v", names)
	}

	// 按包名数：Mixed 与「 mixed 」是同一个包名，Pending2 与「pending2 」是同一个包名，各只算一次。
	counts := StatusCounts(got)
	if counts[StatusAdapted] != 2 || counts[StatusPurePython] != 2 || counts[StatusInProgress] != 7 {
		t.Errorf("三种状态的包数不对: %v（应当已适配 2、验证通过 2、适配中 7）", counts)
	}
	if len(counts) != 3 {
		t.Errorf("出现了别的状态值: %v", counts)
	}
}

// 平台表里还没有本平台的 wheel 文件时（数据没有装），按原来的办法判定。
func TestBuildPythonStatusBeforePlatformWheels(t *testing.T) {
	st := newBuildStore(t)
	addPlatformPackage(t, st, "inregistry", "1.0", true)
	addSupport(t, st, "inregistry", "是")
	addPlatformPackage(t, st, "plainrow", "1.0", false)
	addSupport(t, st, "plainrow", "是")
	addSupport(t, st, "pure", "否")
	addSupport(t, st, "pending", "是")

	if names, loaded, err := PlatformWheelNames(context.Background(), st); err != nil || loaded || len(names) != 0 {
		t.Fatalf("没有本平台的 wheel 文件时应当报告「没有」: %v %v %v", names, loaded, err)
	}
	got, err := BuildPythonStatus(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"inregistry": StatusAdapted,
		"plainrow":   StatusInProgress,
		"pure":       StatusPurePython,
		"pending":    StatusInProgress,
	}
	if len(got) != len(want) {
		t.Fatalf("条数不对: 得到 %d，应当 %d", len(got), len(want))
	}
	for _, e := range got {
		if e.Status != want[e.Name] {
			t.Errorf("%s 的状态不对: 得到 %s，应当 %s", e.Name, e.Status, want[e.Name])
		}
	}
}

// 只有版本标签不是本平台的文件、或者包版本都不在映像的 python_packages 里时，也算「还没有本平台的 wheel 文件」。
func TestPlatformWheelNamesEmpty(t *testing.T) {
	st := newBuildStore(t)
	addRegistryPackage(t, st, "anyonly", "1.0", "anyonly-1.0-py3-none-any.whl", "any", 0, 1)
	addPlatformPackage(t, st, "anyonly", "1.0", true)
	addRegistryPackage(t, st, "orphanwheel", "1.0", "orphanwheel-1.0-cp312-cp312-ohos_aarch64.whl", "ohos_aarch64", 1, 1)
	addSupport(t, st, "orphanwheel", "是")
	names, loaded, err := PlatformWheelNames(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if loaded || len(names) != 0 {
		t.Fatalf("应当报告没有本平台的 wheel 文件: %v %v", names, loaded)
	}
	got, err := BuildPythonStatus(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Status != StatusInProgress {
		t.Fatalf("应当按原来的办法判定: %+v", got)
	}
}
