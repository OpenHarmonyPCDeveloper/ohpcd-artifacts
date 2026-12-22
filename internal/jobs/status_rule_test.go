package jobs

import (
	"context"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/catalog"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/platform"
)

// python-status 清单判定状态用的「有本平台 wheel 文件的包名」，必须正好是组件将要写进平台 python_wheels 的行
// （platform.Wheels）里、包版本在映像的 python_packages 里的那些包。两边取的不是同一批文件时，同一个包在清单里
// 和在网站上会有不同的状态。
func TestStatusWheelNamesMatchWrittenWheels(t *testing.T) {
	p := Paths{DataDir: t.TempDir(), RunDir: t.TempDir()}
	st, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	const now = "2026-12-23T00:00:00Z"
	db := st.DB()
	pkg := func(name string, listed int) int {
		res, err := db.Exec(`INSERT INTO registry_packages (registry, name, listed, first_seen, last_seen) VALUES ('pypi', ?, ?, ?, ?)`,
			name, listed, now, now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return int(id)
	}
	file := func(id int, version, filename, plat string, ohos int) {
		if _, err := db.Exec(`INSERT OR IGNORE INTO registry_versions (package_id, name, first_seen, last_seen) VALUES (?, ?, ?, ?)`,
			id, version, now, now); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO registry_files (package_id, version, filename, kind, python_tag, abi_tag, platform_tag, is_ohos_wheel, first_seen, last_seen)
		    VALUES (?, ?, ?, 'wheel', 'cp312', 'cp312', ?, ?, ?, ?)`, id, version, filename, plat, ohos, now, now); err != nil {
			t.Fatal(err)
		}
	}
	inPackages := func(name, version string) {
		if _, err := db.Exec(`INSERT INTO py_packages (name, version, category, created_at, updated_at) VALUES (?, ?, 'utilities', ?, ?)`,
			name, version, now, now); err != nil {
			t.Fatal(err)
		}
	}

	const ohos = "ohos_aarch64"
	a := pkg("alpha", 1)
	file(a, "1.0", "alpha-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1)
	file(a, "1.0", "alpha-1.0-cp313-cp313-ohos_aarch64.whl", ohos, 1)
	inPackages("alpha", "1.0")
	b := pkg("beta", 1)
	file(b, "2.0", "beta-2.0-py3-none-any.whl", "any", 0)
	inPackages("beta", "2.0")
	c := pkg("gamma", 1)
	file(c, "3.0", "gamma-3.0-cp312-cp312-ohos_aarch64.whl", ohos, 1)
	d := pkg("delta", 1)
	file(d, "4.0", "delta-4.0-cp312-cp312-ohos_aarch64.whl", ohos, 1)
	inPackages("delta", "4.0")
	e := pkg("epsilon", 1)
	file(e, "latest", "epsilon-1.0-cp312-cp312-ohos_aarch64.whl", ohos, 1)
	inPackages("epsilon", "1.0")
	f := pkg("zeta", 0)
	file(f, "6.0", "zeta-6.0-cp312-cp312-ohos_aarch64.whl", ohos, 1)
	inPackages("zeta", "6.0")

	wheels, err := platform.Wheels(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, w := range wheels {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM py_packages WHERE name = ? AND version = ?`, w.Name, w.Version).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			want[catalog.NormalizeName(w.Name)] = true
		}
	}
	if len(wheels) != 4 || len(want) != 2 {
		t.Fatalf("样例不对: wheel 行 %d，其中在映像里的包 %d", len(wheels), len(want))
	}
	got, loaded, err := catalog.PlatformWheelNames(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded || len(got) != len(want) {
		t.Fatalf("包名不对: 得到 %v，应当 %v（loaded=%v）", got, want, loaded)
	}
	for name := range want {
		if !got[name] {
			t.Errorf("少了 %s", name)
		}
	}
}
