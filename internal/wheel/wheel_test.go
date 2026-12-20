package wheel

import (
	"reflect"
	"testing"
)

func TestParseFilename(t *testing.T) {
	cases := []struct {
		name string
		want File
	}{
		{"numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", File{Filename: "numpy-2.2.6-cp313-cp313-ohos_aarch64.whl", Distribution: "numpy", Version: "2.2.6", Python: "cp313", ABI: "cp313", Platform: "ohos_aarch64", Kind: KindWheel}},
		{"pyyaml-6.0.3-1-cp312-cp312-ohos_aarch64.whl", File{Filename: "pyyaml-6.0.3-1-cp312-cp312-ohos_aarch64.whl", Distribution: "pyyaml", Version: "6.0.3", Build: "1", Python: "cp312", ABI: "cp312", Platform: "ohos_aarch64", Kind: KindWheel}},
		{"PyYAML-6.0.3-cp312-cp312-ohos_aarch64.whl", File{Filename: "PyYAML-6.0.3-cp312-cp312-ohos_aarch64.whl", Distribution: "PyYAML", Version: "6.0.3", Python: "cp312", ABI: "cp312", Platform: "ohos_aarch64", Kind: KindWheel}},
		{"102116078_topsis_py-1.0-py3-none-ohos_aarch64.whl", File{Filename: "102116078_topsis_py-1.0-py3-none-ohos_aarch64.whl", Distribution: "102116078_topsis_py", Version: "1.0", Python: "py3", ABI: "none", Platform: "ohos_aarch64", Kind: KindWheel}},
		{"charset_normalizer-3.4.7-py3-none-any.whl", File{Filename: "charset_normalizer-3.4.7-py3-none-any.whl", Distribution: "charset_normalizer", Version: "3.4.7", Python: "py3", ABI: "none", Platform: "any", Kind: KindWheel}},
		{"cryptography-44.0.2-1!-cp37-abi3-ohos_aarch64.whl", File{Filename: "cryptography-44.0.2-1!-cp37-abi3-ohos_aarch64.whl", Distribution: "cryptography", Version: "44.0.2", Build: "1!", Python: "cp37", ABI: "abi3", Platform: "ohos_aarch64", Kind: KindWheel}},
		{"requests-2.34.2.tar.gz", File{Filename: "requests-2.34.2.tar.gz", Distribution: "requests", Version: "2.34.2", Kind: KindSdist}},
		{"zope.interface-7.2.zip", File{Filename: "zope.interface-7.2.zip", Distribution: "zope.interface", Version: "7.2", Kind: KindSdist}},
		{"pywin32-308-cp312-cp312-win_amd64.whl", File{Filename: "pywin32-308-cp312-cp312-win_amd64.whl", Distribution: "pywin32", Version: "308", Python: "cp312", ABI: "cp312", Platform: "win_amd64", Kind: KindWheel}},
		{"something-1.0.exe", File{Filename: "something-1.0.exe", Kind: KindOther}},
		{"ab-cd.whl", File{Filename: "ab-cd.whl", Kind: KindOther}},
	}
	for _, c := range cases {
		got := ParseFilename(c.name)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n 得到 %+v\n 要是 %+v", c.name, got, c.want)
		}
	}
}

func TestIsOhosWheel(t *testing.T) {
	if !ParseFilename("a-1.0-cp312-cp312-ohos_aarch64.whl").IsOhosWheel() {
		t.Error("本平台的 wheel 应当认出来")
	}
	if ParseFilename("a-1.0-py3-none-any.whl").IsOhosWheel() {
		t.Error("通用 wheel 不算本平台的 wheel")
	}
	if ParseFilename("a-1.0.tar.gz").IsOhosWheel() {
		t.Error("源码包不算")
	}
}

func TestRuntimes(t *testing.T) {
	cases := []struct {
		filename string
		want     []string
	}{
		{"numpy-2.2.6-cp312-cp312-ohos_aarch64.whl", []string{"3.12"}},
		{"numpy-2.2.6-cp315-cp315-ohos_aarch64.whl", []string{"3.15"}},
		{"gsd-5.0.1-cp311-abi3-ohos_aarch64.whl", []string{"3.12", "3.13", "3.14", "3.15"}},
		{"striders-0.1-cp38-abi3-ohos_aarch64.whl", []string{"3.12", "3.13", "3.14", "3.15"}},
		{"x-1.0-cp313-abi3-ohos_aarch64.whl", []string{"3.13", "3.14", "3.15"}},
		{"x-1.0-py3-none-ohos_aarch64.whl", []string{"3.12", "3.13", "3.14", "3.15"}},
		{"x-1.0-py2.py3-none-ohos_aarch64.whl", []string{"3.12", "3.13", "3.14", "3.15"}},
		{"x-1.0-cp316-cp316-ohos_aarch64.whl", nil}, // 写在范围之外
		{"x-1.0-cp36-cp36m-ohos_aarch64.whl", nil},  // Python 2 的标记不算
		{"x-1.0-py3-none-any.whl", nil},             // 通用 wheel 不算
		{"x-1.0-cp312.cp313-cp312.cp313-ohos_aarch64.whl", []string{"3.12", "3.13"}},
		{"x-1.0-cp36m-cp36m-ohos_aarch64.whl", nil}, // 标记里带了 m：不是 Python 3 的写法，不算
	}
	for _, c := range cases {
		got := ParseFilename(c.filename).Runtimes(DefaultRuntimes)
		if len(got) == 0 && len(c.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: 得到 %v，要是 %v", c.filename, got, c.want)
		}
	}
}

func TestNormalizeName(t *testing.T) {
	cases := map[string]string{
		"Pillow":              "pillow",
		"zope.interface":      "zope-interface",
		"102116078_topsis-py": "102116078-topsis-py",
		"A__B--C":             "a-b-c",
		"  requests  ":        "requests",
	}
	for in, want := range cases {
		if got := NormalizeName(in); got != want {
			t.Errorf("%q: 得到 %q，要是 %q", in, got, want)
		}
	}
}
