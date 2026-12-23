package state

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/release"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// 状态包的名字与约定里写的相同（internal/release 的 StateName）。
func TestNameMatchesRelease(t *testing.T) {
	if Name != release.StateName {
		t.Errorf("状态包的名字是 %q，约定里写的是 %q", Name, release.StateName)
	}
	if SchemaVersion() < 1 {
		t.Errorf("表结构版本号应是不小于 1 的整数，得到 %d", SchemaVersion())
	}
}

// testDataDir 造一个数据目录：库里有两次运行记录，另有配方清单与指纹文件，以及几个不该进状态包的目录。
func testDataDir(t *testing.T) (string, string) {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "data")
	st, err := store.Open(filepath.Join(dataDir, DBName))
	if err != nil {
		t.Fatal(err)
	}
	first, _ := st.StartRun("registry", map[string]string{"a": "1"})
	if err := st.Finish(first, nil, map[string]any{"ok": true}, nil, ""); err != nil {
		t.Fatal(err)
	}
	second, _ := st.StartRun("conan", nil)
	if err := st.Finish(second, nil, map[string]any{"ok": false}, nil, "boom"); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"brew-manifest.json":   "{\"count\":12}\n",
		"fingerprints.json":    "{\"x\":\"y\"}\n",
		"lock/registry":        "",
		"export-staging/a.txt": "staging",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dataDir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dataDir, second.ID
}

func TestSaveAndRestoreRoundTrip(t *testing.T) {
	dataDir, conanRun := testDataDir(t)
	out := filepath.Join(t.TempDir(), "nested", Name)
	desc, err := Save(dataDir, out, SaveOptions{Tag: "catalog-20261223-0930", RunID: "42", ComponentCommit: strings.Repeat("ab", 20)})
	if err != nil {
		t.Fatal(err)
	}
	// 说明文件：只有数据目录最上一层的文件，按名字排序；目录不算。
	var names []string
	for _, f := range desc.Files {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "artifacts.db,brew-manifest.json,fingerprints.json" {
		t.Fatalf("状态包里的文件不对：%v", names)
	}
	if desc.SchemaVersion != SchemaVersion() || desc.Tag != "catalog-20261223-0930" || desc.RunID != "42" ||
		desc.ComponentCommit != strings.Repeat("ab", 20) || !strings.HasSuffix(desc.SavedAt, "Z") {
		t.Errorf("说明文件不对：%+v", desc)
	}
	if _, err := time.Parse(timeFormat, desc.SavedAt); err != nil {
		t.Errorf("存状态的时刻读不懂：%q", desc.SavedAt)
	}
	// Info 只读说明文件，Verify 逐个核对，两者读出的说明文件相同。
	info, err := Info(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflectDeepEqual(info, desc) {
		t.Errorf("Info 读出的说明文件与存下的不同")
	}
	if _, err := Verify(out); err != nil {
		t.Fatalf("刚存的状态包核对应通过：%v", err)
	}
	// 包里的写法：第一项是说明文件，各项都是普通文件，修改时间相同，没有目录。
	gz, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	zr, _ := gzip.NewReader(gz)
	tr := tar.NewReader(zr)
	count := 0
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if hdr.Typeflag != tar.TypeReg || strings.Contains(hdr.Name, "/") || hdr.Mode != 0o644 {
			t.Errorf("包里的 %q 写法不对：类型 %d，权限 %o", hdr.Name, hdr.Typeflag, hdr.Mode)
		}
		if count == 0 && hdr.Name != DescriptorName {
			t.Errorf("第一项应是说明文件，现在是 %q", hdr.Name)
		}
		if hdr.ModTime.UTC().Format(timeFormat) != desc.SavedAt {
			t.Errorf("%s 的修改时间应是存状态的时刻：%v", hdr.Name, hdr.ModTime)
		}
		count++
	}
	if count != 4 {
		t.Errorf("包里应有 4 项，得到 %d 项", count)
	}

	// 取回到一个还不存在的数据目录：文件与原来的逐字节相同，库能打开，运行记录还在。
	target := filepath.Join(t.TempDir(), "restored")
	got, err := Restore(out, target, RestoreOptions{ExpectTag: "catalog-20261223-0930"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflectDeepEqual(got, desc) {
		t.Errorf("取回时读出的说明文件与存下的不同")
	}
	for _, f := range desc.Files {
		a, err := os.ReadFile(filepath.Join(dataDir, f.Name))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(target, f.Name))
		if err != nil {
			t.Fatalf("取回以后没有 %s：%v", f.Name, err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("%s 取回以后与原来的不同", f.Name)
		}
	}
	if ents, _ := os.ReadDir(target); len(ents) != 3 {
		t.Errorf("取回以后数据目录里应只有 3 个文件，得到 %d 个", len(ents))
	}
	st, err := store.Open(filepath.Join(target, DBName))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	last, err := st.LastRun("conan")
	if err != nil || last.ID != conanRun || last.Status != store.StatusFailed {
		t.Errorf("取回的库里应留着运行记录：%v %+v", err, last)
	}
	// 取回到一个空的、已经存在的数据目录也可以。
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(out, empty, RestoreOptions{}); err != nil {
		t.Errorf("取回到空的数据目录应成功：%v", err)
	}
}

func reflectDeepEqual(a, b *Descriptor) bool {
	return a.SchemaVersion == b.SchemaVersion && a.SavedAt == b.SavedAt && a.Tag == b.Tag && a.RunID == b.RunID &&
		a.ComponentCommit == b.ComponentCommit && len(a.Files) == len(b.Files) &&
		func() bool {
			for i := range a.Files {
				if a.Files[i] != b.Files[i] {
					return false
				}
			}
			return true
		}()
}

// 存状态时不带凭据：这一次运行拿到的凭据的值出现在要存的文件里就不存，也不写出文件。
func TestSaveRefusesCredentials(t *testing.T) {
	dataDir, _ := testDataDir(t)
	out := filepath.Join(t.TempDir(), Name)
	_, err := Save(dataDir, out, SaveOptions{Secrets: []string{"", "没有出现过的值"}})
	if err != nil {
		t.Fatalf("凭据的值没有出现时应能存：%v", err)
	}
	_, err = Save(dataDir, out, SaveOptions{Secrets: []string{"{\"count\":12}"}})
	if err == nil || !strings.Contains(err.Error(), "brew-manifest.json") || !strings.Contains(err.Error(), "凭据") {
		t.Errorf("凭据的值出现在文件里时应报错并写明是哪个文件：%v", err)
	}
	if strings.Contains(err.Error(), "{\"count\":12}") {
		t.Errorf("出错的话里不该写出凭据的值：%v", err)
	}
	// 数据目录里还没有库：没有状态可存。
	if _, err := Save(t.TempDir(), out, SaveOptions{}); err == nil {
		t.Error("没有库时应当出错")
	}
}

// 取回时的各种核对不过：都不取，数据目录里不留东西。
func TestRestoreRefuses(t *testing.T) {
	dataDir, _ := testDataDir(t)
	good := filepath.Join(t.TempDir(), Name)
	_, err := Save(dataDir, good, SaveOptions{Tag: "catalog-20261223-0930"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(good)

	// 说明文件记的标签不是要取的那一期。
	if _, err := Restore(good, filepath.Join(t.TempDir(), "a"), RestoreOptions{ExpectTag: "catalog-20261223-1000"}); !errors.Is(err, ErrTagMismatch) {
		t.Errorf("标签不同时应报 ErrTagMismatch：%v", err)
	}
	// 数据目录里已经有东西。
	if _, err := Restore(good, dataDir, RestoreOptions{}); err == nil || !strings.Contains(err.Error(), "已经有东西") {
		t.Errorf("数据目录不空时应报错：%v", err)
	}
	// 完好的状态包取回一次，记下每个文件的摘要：后面核对不报错的那些改动，取回的文件要与这次逐字节相同。
	goodTarget := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(good, goodTarget, RestoreOptions{}); err != nil {
		t.Fatal(err)
	}
	goodHashes := func(dir string) map[string]string {
		hashes := map[string]string{}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			b, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			sum := sha256.Sum256(b)
			hashes[e.Name()] = hex.EncodeToString(sum[:])
		}
		return hashes
	}
	want := goodHashes(goodTarget)
	if len(want) < 3 {
		t.Fatalf("取回的文件太少：%v", want)
	}
	// 每 11 个字节取 1 个，改一位：大多数应当核对不过（内容或压缩数据坏了）；
	// 核对不报错的只可能改在不影响内容的位置（压缩包头部的几个字节、tar 头部没用到的字段、补零的数据换了写法），
	// 这时取回的文件要与完好时相同。核对不过时不留文件。
	checked, detected := 0, 0
	for at := 0; at < len(raw); at += 11 {
		checked++
		bad := append([]byte{}, raw...)
		bad[at] ^= 0x01
		broken := filepath.Join(t.TempDir(), Name)
		if err := os.WriteFile(broken, bad, 0o644); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(t.TempDir(), "restored")
		if _, err := Restore(broken, target, RestoreOptions{}); err != nil {
			detected++
			if ents, _ := os.ReadDir(target); len(ents) != 0 {
				t.Errorf("第 %d 个字节：核对不过时数据目录里不应留东西：%v", at, ents)
			}
			continue
		}
		if got := goodHashes(target); !reflect.DeepEqual(got, want) {
			t.Errorf("第 %d 个字节改了一位，核对没有报错，取回的文件却与完好时不同：%v", at, got)
		}
	}
	if float64(detected)/float64(checked) < 0.8 {
		t.Errorf("改了一位的地方至少九成应核对不过：%d 个里只有 %d 个", checked, detected)
	}
	if detected == 0 {
		t.Errorf("改了一位的地方应有一些核对不过：%d 个里一个也没有", checked)
	}
	// 不是状态包的文件。
	junk := filepath.Join(t.TempDir(), Name)
	if err := os.WriteFile(junk, []byte("不是压缩包"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(junk); err == nil {
		t.Error("不是 gzip 压缩包时应报错")
	}

	// 自己拼的状态包：表结构版本比程序的新、多出一个文件、少一个文件、说明文件里列的摘要不对。
	files := map[string][]byte{"artifacts.db": {1}, "brew-manifest.json": {2}, "fingerprints.json": {3}}
	build := func(mutate func(d *Descriptor), extra string) string {
		t.Helper()
		d := &Descriptor{SchemaVersion: SchemaVersion(), SavedAt: "2026-12-23T10:00:00Z", Tag: "catalog-20261223-0930", RunID: "7"}
		for _, name := range []string{"artifacts.db", "brew-manifest.json", "fingerprints.json"} {
			sum := sha256.Sum256(files[name])
			d.Files = append(d.Files, Entry{Name: name, Bytes: int64(len(files[name])), SHA256: hex.EncodeToString(sum[:])})
		}
		if mutate != nil {
			mutate(d)
		}
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		add := func(name string, body []byte) {
			_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: name, Size: int64(len(body)), Mode: 0o644})
			_, _ = tw.Write(body)
		}
		body, _ := json.Marshal(d)
		add(DescriptorName, body)
		for _, f := range d.Files {
			add(f.Name, files[f.Name])
		}
		if extra != "" {
			add(extra, []byte("x"))
		}
		_ = tw.Close()
		_ = gz.Close()
		p := filepath.Join(t.TempDir(), Name)
		if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	target := filepath.Join(t.TempDir(), "restored")
	if _, err := Restore(build(func(d *Descriptor) { d.SchemaVersion = SchemaVersion() + 1 }, ""), target, RestoreOptions{}); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("表结构版本比程序新时应报 ErrNewerSchema：%v", err)
	}
	if ents, _ := os.ReadDir(target); len(ents) != 0 {
		t.Errorf("不取时数据目录里不应建任何东西：%v", ents)
	}
	if _, err := Verify(build(nil, "extra.txt")); err == nil || !strings.Contains(err.Error(), "多出来") {
		t.Errorf("多出一个文件时应报错：%v", err)
	}
	if _, err := Verify(build(nil, "")); err != nil {
		t.Errorf("按说明文件拼的状态包核对应通过：%v", err)
	}
	if _, err := Verify(build(func(d *Descriptor) { d.Files[1].SHA256 = strings.Repeat("0", 64) }, "")); err == nil ||
		!strings.Contains(err.Error(), "brew-manifest.json") {
		t.Errorf("摘要不对时应报错并写明是哪个文件：%v", err)
	}
}
