package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 版本详情接口在一次采集里有两处用到：取文件大小（有本平台 wheel 文件的版本各请求一次，架构会话第 53 条）与记字段形状（一次）。
//
// 字段形状：取本平台 wheel 文件最多的那个「包、版本」，记进数据目录里的记录文件，文件里只有字段名与类型，没有应答里的值；
// 记过以后不再为它调用这个接口。接口没有取到时不写记录文件，运行照常成功，下一次运行再取。
func TestRegistryRecordsVersionDetailShapeOnce(t *testing.T) {
	f := wheelsFixture(t)
	if got := f.calls(); got != 1+wheelsFixtureSizedVersions {
		t.Fatalf("一次运行里版本详情接口应当被调用 %d 次（取文件大小 %d 次，记字段形状 1 次），实际 %d 次",
			1+wheelsFixtureSizedVersions, wheelsFixtureSizedVersions, got)
	}
	path := filepath.Join(f.paths.DataDir, versionDetailShapeFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rec struct {
		Interface  string          `json:"interface"`
		RecordedAt string          `json:"recorded_at"`
		Registry   string          `json:"registry"`
		Package    string          `json:"package"`
		Version    string          `json:"version"`
		Fields     json.RawMessage `json:"fields"`
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		t.Fatalf("记录文件不是 JSON：%v\n%s", err, b)
	}
	// numpy 2.2.6 有四个本平台的 wheel 文件，是最多的那个「包、版本」。
	if rec.Interface != "版本详情" || rec.Registry != "pypi" || rec.Package != "numpy" || rec.Version != "2.2.6" ||
		!strings.HasPrefix(rec.RecordedAt, "20") || len(rec.Fields) == 0 {
		t.Fatalf("记录的内容不对：%s", b)
	}
	for _, value := range []string{"VALUE-", "2001-01-01"} {
		if strings.Contains(string(b), value) {
			t.Errorf("记录里不应当有应答的值 %q：%s", value, b)
		}
	}
	type field struct {
		Type    string           `json:"type"`
		Count   int              `json:"count"`
		Present int              `json:"present"`
		Fields  map[string]field `json:"fields"`
		Items   *field           `json:"items"`
	}
	var shape field
	if err := json.Unmarshal(rec.Fields, &shape); err != nil {
		t.Fatal(err)
	}
	files := shape.Fields["pypi"].Fields["files"]
	if files.Type != "array" || files.Count != 4 || files.Items == nil {
		t.Fatalf("files 的形状不对：%s", rec.Fields)
	}
	for name, want := range map[string]struct {
		typ     string
		present int
	}{"name": {"string", 4}, "size": {"number", 4}, "sha256": {"string", 1}, "created_at": {"string", 1}} {
		if got := files.Items.Fields[name]; got.Type != want.typ || got.Present != want.present {
			t.Errorf("files 里的 %s 应当是 %s（在 %d 项里），得到 %+v", name, want.typ, want.present, got)
		}
	}
	if tags := shape.Fields["pypi"].Fields["tags"]; tags.Type != "array" || tags.Count != 1 ||
		tags.Items.Fields["last_pusher"].Fields["push_at"].Type != "string" {
		t.Errorf("tags 的形状不对：%s", rec.Fields)
	}
	// 再运行一次：文件大小都已经取到、推送时间没有变，记录文件也已经有：不再调用这个接口。
	if _, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	if got := f.calls(); got != 1+wheelsFixtureSizedVersions {
		t.Fatalf("记过一次、大小都取到以后不应当再调用版本详情接口，实际调用了 %d 次", got)
	}
}

// 版本详情接口没有取到（404）：运行照常成功，不写记录文件，文件的大小不记成取过，每一次运行都再取；取到以后记下，以后的运行不再取。
func TestRegistryVersionDetailNotFetched(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	f.versionDetailStatus["numpy@2.2.6"] = http.StatusNotFound
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	path := filepath.Join(f.paths.DataDir, versionDetailShapeFile)
	for i := 1; i <= 2; i++ {
		_, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
		if err != nil {
			t.Fatalf("第 %d 次运行不应当因为版本详情接口没有取到而出错：%v", i, err)
		}
		// 每一次运行为取大小请求一次（记字段形状的那一次没有成功，所以每一次运行也再请求）。
		if got := f.calls(); got != 2*i {
			t.Fatalf("没有取到时每一次运行都应当再取：第 %d 次运行以后调用了 %d 次", i, got)
		}
		if details.Sizes.NotFound != 1 || details.Sizes.Fetched != 0 {
			t.Errorf("没有取到时结果里应当记「回答 404」1 个、取到 0 个：%+v", details.Sizes)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("没有取到时不应当写记录文件：%v", err)
		}
		if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{"numpy|2.2.6|没有取到|numpy-2.2.6-cp312-cp312-ohos_aarch64.whl|没有大小"}) {
			t.Fatalf("没有取到时不应当记文件的大小：%q", got)
		}
	}
	delete(f.versionDetailStatus, "numpy@2.2.6")
	_, details, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log)
	if err != nil {
		t.Fatal(err)
	}
	// 前两次运行各请求 2 次（记字段形状、取大小，都没有取到）；第 3 次运行各取到一次。
	if got := f.calls(); got != 6 {
		t.Fatalf("第 3 次运行应当取到（取大小一次、记字段形状一次），实际调用了 %d 次", got)
	}
	if details.Sizes.Fetched != 1 {
		t.Errorf("第 3 次运行应当取到大小：%+v", details.Sizes)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"package": "numpy"`) {
		t.Fatalf("取到以后应当写记录文件：%v\n%s", err, b)
	}
	if got := wheelSizes(t, f); !reflect.DeepEqual(got, []string{"numpy|2.2.6|已记下|numpy-2.2.6-cp312-cp312-ohos_aarch64.whl|" +
		strconv.FormatInt(sizeOf("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl"), 10)}) {
		t.Fatalf("取到以后应当记下大小：%q", got)
	}
}

// wheelSizes 读出库里有本平台 wheel 文件的版本与文件的大小，每个文件一行：包名|版本|取大小以后有没有记下推送时间|文件名|大小
// （没有大小、没有记下时写「没有大小」「没有取到」）。
func wheelSizes(t *testing.T, f *fixture) []string {
	t.Helper()
	st, err := OpenStore(f.paths)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	return sizeRows(t, st)
}

func sizeRows(t *testing.T, st *store.Store) []string {
	t.Helper()
	rows, err := st.DB().Query(`SELECT p.name, v.name, (COALESCE(v.sizes_push_at, '') = COALESCE(v.push_at, '')), f.filename, f.size
	    FROM registry_files f
	    JOIN registry_packages p ON p.id = f.package_id
	    JOIN registry_versions v ON v.package_id = p.id AND v.name = f.version
	    WHERE p.registry = 'pypi' AND p.listed = 1 AND f.is_ohos_wheel = 1 AND v.name <> '' AND v.name <> 'latest'
	    ORDER BY f.filename`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var name, version, filename string
		var marked int // 1：取大小以后记下了推送时间
		var sz *int64
		if err := rows.Scan(&name, &version, &marked, &filename, &sz); err != nil {
			t.Fatal(err)
		}
		mark, size := "没有取到", "没有大小"
		if marked == 1 {
			mark = "已记下"
		}
		if sz != nil {
			size = strconv.FormatInt(*sz, 10)
		}
		out = append(out, strings.Join([]string{name, version, mark, filename, size}, "|"))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
