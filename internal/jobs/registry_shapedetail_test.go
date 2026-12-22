package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/config"
)

// 版本详情接口的字段形状：一次正常的运行里取一次（取本平台 wheel 文件最多的那个「包、版本」），记进数据目录里的记录文件，
// 文件里只有字段名与类型，没有应答里的值；以后的运行不再取这个接口。接口没有取到时不写记录文件，运行照常成功，
// 下一次运行再取。
func TestRegistryRecordsVersionDetailShapeOnce(t *testing.T) {
	f := wheelsFixture(t)
	if f.versionDetailCalls != 1 {
		t.Fatalf("一次运行里版本详情接口应当被调用 1 次，实际 %d 次", f.versionDetailCalls)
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
	for _, value := range []string{"VALUE-", "12345678", "2001-01-01"} {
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
	if files.Type != "array" || files.Count != 2 || files.Items == nil {
		t.Fatalf("files 的形状不对：%s", rec.Fields)
	}
	for name, want := range map[string]struct {
		typ     string
		present int
	}{"name": {"string", 2}, "size": {"number", 2}, "sha256": {"string", 1}, "created_at": {"string", 1}} {
		if got := files.Items.Fields[name]; got.Type != want.typ || got.Present != want.present {
			t.Errorf("files 里的 %s 应当是 %s（在 %d 项里），得到 %+v", name, want.typ, want.present, got)
		}
	}
	if tags := shape.Fields["pypi"].Fields["tags"]; tags.Type != "array" || tags.Count != 1 ||
		tags.Items.Fields["last_pusher"].Fields["push_at"].Type != "string" {
		t.Errorf("tags 的形状不对：%s", rec.Fields)
	}
	// 再运行一次：不再取这个接口。
	if _, _, err := RunRegistry(context.Background(), f.config(), config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	if f.versionDetailCalls != 1 {
		t.Fatalf("记过一次以后不应当再取版本详情接口，实际调用了 %d 次", f.versionDetailCalls)
	}
}

// 版本详情接口没有取到（404）：运行照常成功，不写记录文件，下一次运行再取；取到以后记下，以后的运行不再取。
func TestRegistryVersionDetailNotFetched(t *testing.T) {
	f := newFixture(t)
	f.pypiList = []map[string]any{pkg("numpy", "2.2.6")}
	f.pages["numpy"] = "<html><body>" + anchor("numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", "a1") + "</body></html>"
	f.versionDetailMissing = true
	sec := config.Secrets{RegistryUser: "cnb", RegistryToken: "t"}
	path := filepath.Join(f.paths.DataDir, versionDetailShapeFile)
	for i := 1; i <= 2; i++ {
		if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log); err != nil {
			t.Fatalf("第 %d 次运行不应当因为版本详情接口没有取到而出错：%v", i, err)
		}
		if f.versionDetailCalls != i {
			t.Fatalf("没有取到时每一次运行都应当再取：第 %d 次运行以后调用了 %d 次", i, f.versionDetailCalls)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("没有取到时不应当写记录文件：%v", err)
		}
	}
	f.versionDetailMissing = false
	if _, _, err := RunRegistry(context.Background(), f.config(), sec, f.paths, RegistryOptions{}, f.log); err != nil {
		t.Fatal(err)
	}
	if f.versionDetailCalls != 3 {
		t.Fatalf("第 3 次运行应当取到，实际调用了 %d 次", f.versionDetailCalls)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"package": "numpy"`) {
		t.Fatalf("取到以后应当写记录文件：%v\n%s", err, b)
	}
}
