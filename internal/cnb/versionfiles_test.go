package cnb

import (
	"errors"
	"reflect"
	"testing"
)

// VersionFiles：从版本详情的应答里读出每个文件的名字与大小（字节数）；size 不是不小于 0 的整数时这一项的 OK 为假；
// 应答里没有 files（外层不是对象、没有 pypi、files 不是数组）时返回 ErrNoFiles。
func TestVersionFiles(t *testing.T) {
	v, err := decodeJSON([]byte(`{"pypi": {"name": "PyYAML", "files": [
	  {"name": "PyYAML-6.0.3-cp312-cp312-ohos_aarch64.whl", "size": 160460, "sha256": "x"},
	  {"name": "a.whl", "size": 0},
	  {"name": "b.whl", "size": "12"},
	  {"name": "c.whl", "size": -1},
	  {"name": "d.whl"},
	  {"name": "e.whl", "size": 1.5},
	  {"name": "f.whl", "size": null}
	]}}`))
	if err != nil {
		t.Fatal(err)
	}
	files, err := VersionFiles(v)
	if err != nil {
		t.Fatal(err)
	}
	want := []VersionFile{
		{"PyYAML-6.0.3-cp312-cp312-ohos_aarch64.whl", 160460, true},
		{"a.whl", 0, true},
		{"b.whl", 0, false},
		{"c.whl", 0, false},
		{"d.whl", 0, false},
		{"e.whl", 0, false},
		{"f.whl", 0, false},
	}
	if !reflect.DeepEqual(files, want) {
		t.Errorf("读出的文件不对：\n 得到 %+v\n 要是 %+v", files, want)
	}
	// 应答里没有 files。
	for _, body := range []string{`{}`, `{"pypi": {}}`, `{"pypi": {"files": {}}}`, `{"pypi": {"files": null}}`, `{"other": {"files": []}}`, `[]`, `"x"`} {
		v, err := decodeJSON([]byte(body))
		if err != nil {
			t.Fatalf("%s：%v", body, err)
		}
		if _, err := VersionFiles(v); !errors.Is(err, ErrNoFiles) {
			t.Errorf("应答 %s 里没有 files，应当返回 ErrNoFiles，得到 %v", body, err)
		}
	}
	// files 是空数组：没有文件，不算出错。
	if files, err := VersionFiles(map[string]any{"pypi": map[string]any{"files": []any{}}}); err != nil || len(files) != 0 {
		t.Errorf("files 是空数组时应当没有文件、不出错：%v %v", files, err)
	}
}
