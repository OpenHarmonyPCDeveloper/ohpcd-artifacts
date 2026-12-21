package jobs

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// TestCompareTables：组件的映像与「平台的表」先原样相同，再制造四种差别，核对比对结果。
// 平台那一边在本机用 SQLite 代替：只换表名，列与内容的写法照平台的样子。
func TestCompareTables(t *testing.T) {
	f := newFixture(t)
	w := newWebFake(t)
	old := fetchSleep
	fetchSleep = func(time.Duration) {}
	t.Cleanup(func() { fetchSleep = old })
	cfg := f.config()
	cfg.Support.ListURL = w.srv.URL + "/support_list.md"
	cfg.Support.CategoryBase = w.srv.URL + "/categories"
	cfg.Support.NpmSearchURL = w.srv.URL + "/search"
	cfg.Support.GhContentsURL = w.srv.URL + "/contents"
	cfg.Support.GhRawBase = w.srv.URL + "/data"
	cfg.Support.NpmDownloadsBase = w.srv.URL + "/downloads/point/last-month"
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6", "1.26.4"), pkg("charset-normalizer", "3.4.9")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	f.pages["charset-normalizer"] = "<html><body>" + anchor("charset_normalizer-3.4.9-cp312-cp312-ohos_aarch64.whl", "e1") + "</body></html>"
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	if _, err := RunSupport(context.Background(), cfg, sec, f.paths, SupportOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RunRegistry(context.Background(), cfg, sec, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pdb, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer pdb.Close()
	ctx := context.Background()
	// 平台的表：照平台的表名建，内容先从映像原样抄过来。python_wheels 平台上是空的。
	for _, tb := range platform.Tables {
		if tb.Mirror == "" {
			if _, err := pdb.ExecContext(ctx, `CREATE TABLE python_wheels (id, package_id, arch, python_tag, abi_tag,
				platform_tag, filename, size, sha256, uploaded_at)`); err != nil {
				t.Fatal(err)
			}
			continue
		}
		mcols, err := sqliteColumns(ctx, st.DB(), tb.Mirror)
		if err != nil {
			t.Fatal(err)
		}
		mrows, err := platform.LoadRows(ctx, st.DB(), tb.Mirror, mcols)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pdb.ExecContext(ctx, "CREATE TABLE "+tb.Name+" ("+strings.Join(mcols, ", ")+")"); err != nil {
			t.Fatal(err)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(mcols)), ",")
		for _, r := range mrows {
			vals := make([]any, len(mcols))
			for i, c := range mcols {
				vals[i] = r[c]
			}
			if _, err := pdb.ExecContext(ctx, "INSERT INTO "+tb.Name+" ("+strings.Join(mcols, ", ")+") VALUES ("+placeholders+")", vals...); err != nil {
				t.Fatal(err)
			}
		}
	}

	compareAll := func() map[string]platform.TableResult {
		t.Helper()
		out := map[string]platform.TableResult{}
		for _, tb := range platform.Tables {
			pcols, err := sqliteColumns(ctx, pdb, tb.Name)
			if err != nil {
				t.Fatal(err)
			}
			res, err := compareOne(ctx, st.DB(), pdb, tb, pcols, 0)
			if err != nil {
				t.Fatalf("比对 %s：%v", tb.Name, err)
			}
			out[tb.Name] = res
		}
		return out
	}

	// 1. 两边相同：没有要解释的差别。
	all := compareAll()
	for name, res := range all {
		if res.Different != 0 || res.OnlyPlatform != 0 {
			t.Errorf("%s 不应当有差别：%+v", name, res)
		}
		if name == "python_wheels" {
			if res.PlatformRows != 0 || res.ComponentRows != 2 || res.OnlyComponent != 2 {
				t.Errorf("python_wheels：平台是空的，组件有 2 个本平台 wheel：%+v", res)
			}
			continue
		}
		if res.Same != res.ComponentRows {
			t.Errorf("%s：相同的行数应当等于组件的行数：%+v", name, res)
		}
	}
	if all["python_support"].ComponentRows == 0 || all["python_packages"].ComponentRows == 0 ||
		all["npm_packages"].ComponentRows == 0 || all["hot_packages_stats"].ComponentRows == 0 {
		t.Fatalf("映像里应当有行：%+v", all)
	}

	// 2. 制造四种差别：平台改了一行；平台多一行版本写作 latest 的；平台多一行别的；平台少一行。
	for _, q := range []string{
		`UPDATE python_support SET flag = '否' WHERE name = 'numpy'`,
		`INSERT INTO python_packages (name, version, summary, status) VALUES ('old-pkg', 'latest', 's', 'adapted')`,
		`INSERT INTO python_support (name, version, flag) VALUES ('platform-only', '1', '是')`,
		`DELETE FROM npm_packages WHERE name = (SELECT name FROM npm_packages ORDER BY name LIMIT 1)`,
	} {
		if _, err := pdb.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	all = compareAll()
	if r := all["python_support"]; r.Different != 1 || r.OnlyPlatform != 1 || r.Same != r.ComponentRows-1 {
		t.Errorf("python_support 的结果不对：%+v", r)
	} else {
		var both, onlyP *platform.Difference
		for i := range r.Examples {
			if r.Examples[i].Side == "both" {
				both = &r.Examples[i]
			}
			if r.Examples[i].Side == "platform" {
				onlyP = &r.Examples[i]
			}
		}
		if both == nil || both.Key != "numpy" || both.Columns["flag"] != [2]string{"是", "否"} {
			t.Errorf("值不同的例子不对：%+v", r.Examples)
		}
		if onlyP == nil || onlyP.Key != "platform-only" {
			t.Errorf("只在平台的例子不对：%+v", r.Examples)
		}
	}
	if r := all["python_packages"]; r.AllowedLatest != 1 || r.OnlyPlatform != 0 || r.Unexplained() != 0 {
		t.Errorf("版本写作 latest 的一行应当算允许的差别：%+v", r)
	}
	if r := all["npm_packages"]; r.OnlyComponent != 1 || r.OnlyPlatform != 0 {
		t.Errorf("平台少了一行时应当记成只在组件：%+v", r)
	}
}
