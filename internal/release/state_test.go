package release

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/jsonorder"
)

// fakeState 是测试里当作状态附件的一段内容。
var fakeState = []byte("state archive bytes")

// builtWithState 生成一个带状态附件的数据包。
func builtWithState(t *testing.T) *Package {
	t.Helper()
	db, _ := newDB(t)
	seed(t, db)
	opts := testOptions()
	opts.State = fakeState
	pk, err := Build(context.Background(), db, opts)
	if err != nil {
		t.Fatal(err)
	}
	return pk
}

// 用例 29：这一期带状态附件时，说明文件最外层在 files 后面另有一项 state（只增的改动）；状态附件不列在 files 里，
// 校验文件里也没有它的一行；写出与核对都带着它。
func TestPackageWithStateAttachment(t *testing.T) {
	pk := builtWithState(t)
	doc, err := jsonorder.Parse(pk.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if want := "schema_version,tag,repository,generated_at,cold_start,component,sources,files,state"; strings.Join(doc.Keys, ",") != want {
		t.Errorf("带状态附件时各键的顺序应是 [%s]，得到 [%s]", want, strings.Join(doc.Keys, ","))
	}
	so, ok := doc.Values["state"].(*jsonorder.Object)
	if !ok || strings.Join(so.Keys, ",") != "name,bytes,sha256" {
		t.Fatalf("state 一项的写法不对：%v", doc.Values["state"])
	}
	if so.Values["name"] != StateName || so.Values["bytes"] != json.Number(strconv.Itoa(len(fakeState))) || so.Values["sha256"] != sha256Hex(fakeState) {
		t.Errorf("state 一项的值不对：%v", so.Values)
	}
	for _, it := range doc.Values["files"].([]any) {
		if it.(*jsonorder.Object).Values["name"] == StateName {
			t.Error("状态附件不该列在 files 里")
		}
	}
	if strings.Contains(string(pk.Sums), StateName) {
		t.Error("校验文件里不该有状态附件的一行")
	}
	if strings.Count(string(pk.Sums), "\n") != 14 {
		t.Errorf("校验文件应仍是 14 行（13 个附件加 release.json）")
	}
	dir := filepath.Join(t.TempDir(), "release")
	if err := pk.Write(dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, StateName))
	if err != nil || !bytes.Equal(b, fakeState) {
		t.Fatalf("写出的状态附件不对：%v", err)
	}
	opts := CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository}
	r := Check(dir, opts)
	if !r.Passed() {
		t.Fatalf("带状态附件的数据包核对应通过：%v", r.Problems)
	}
	if len(r.Files) != 15 {
		t.Errorf("核对过 %d 个文件，应是 15 个（13 个附件、release.json、状态附件）", len(r.Files))
	}
	last := r.Files[len(r.Files)-1]
	if last.Name != StateName || last.Bytes != len(fakeState) || !last.OK || last.Rows != -1 {
		t.Errorf("状态附件的核对结果不对：%+v", last)
	}
	// 不带状态附件的数据包照旧通过，说明文件里没有 state 一项。
	plain := builtPackage(t)
	if doc, _ := jsonorder.Parse(plain.Manifest); slices.Contains(doc.Keys, "state") {
		t.Error("不带状态附件时不应有 state 一项")
	}
}

// 状态附件的各种不对，核对都要报出来（约定第 3.7 节第 4 版）。
func TestCheckStateAttachmentProblems(t *testing.T) {
	pk := builtWithState(t)
	plain := builtPackage(t)
	opts := CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository}
	type broken struct {
		name    string
		pk      *Package
		change  func(dir string)
		problem string
	}
	cases := []broken{
		{"说明文件记了 state 而目录里没有状态附件", pk, func(dir string) {
			os.Remove(filepath.Join(dir, StateName))
		}, "缺少文件 " + StateName},
		{"状态附件改了一个字节", pk, func(dir string) {
			b := append([]byte{}, fakeState...)
			b[0] ^= 1
			os.WriteFile(filepath.Join(dir, StateName), b, 0o644)
		}, StateName + "：SHA-256 与说明文件里记的不同"},
		{"校验文件里多了状态附件的一行", pk, func(dir string) {
			sums, _ := os.ReadFile(filepath.Join(dir, SumsName))
			os.WriteFile(filepath.Join(dir, SumsName), append([]byte(sha256Hex(fakeState)+"  "+StateName+"\n"), sums...), 0o644)
		}, SumsName + " 里不该有 " + StateName + " 的一行"},
		{"state 一项的名字不对", pk, func(dir string) {
			doc, _ := jsonorder.Parse(pk.Manifest)
			doc.Values["state"].(*jsonorder.Object).Values["name"] = "other.tar.gz"
			os.WriteFile(filepath.Join(dir, ManifestName), append(jsonorder.EncodeIndent(doc), '\n'), 0o644)
			rewriteSums(t, dir, sha256Hex(append(jsonorder.EncodeIndent(doc), '\n')), "")
		}, "state 的 name 要是 " + StateName},
		{"state 的位置不在最后", pk, func(dir string) {
			doc, _ := jsonorder.Parse(pk.Manifest)
			i := slices.Index(doc.Keys, "state")
			doc.Keys = slices.Delete(slices.Clone(doc.Keys), i, i+1)
			j := slices.Index(doc.Keys, "files")
			doc.Keys = slices.Insert(doc.Keys, j, "state")
			os.WriteFile(filepath.Join(dir, ManifestName), append(jsonorder.EncodeIndent(doc), '\n'), 0o644)
			rewriteSums(t, dir, sha256Hex(append(jsonorder.EncodeIndent(doc), '\n')), "")
		}, "最外层各键的顺序"},
		{"状态附件也列在 files 里", pk, func(dir string) {
			doc, _ := jsonorder.Parse(pk.Manifest)
			items := doc.Values["files"].([]any)
			entry := &jsonorder.Object{Keys: []string{"name", "bytes", "sha256"},
				Values: map[string]any{"name": StateName, "bytes": json.Number(strconv.Itoa(len(fakeState))), "sha256": sha256Hex(fakeState)}}
			doc.Values["files"] = append(items, entry)
			os.WriteFile(filepath.Join(dir, ManifestName), append(jsonorder.EncodeIndent(doc), '\n'), 0o644)
			rewriteSums(t, dir, sha256Hex(append(jsonorder.EncodeIndent(doc), '\n')), "")
		}, "不该列在 files 里"},
	}
	for _, tc := range cases {
		dir := filepath.Join(t.TempDir(), "release")
		if err := tc.pk.Write(dir); err != nil {
			t.Fatal(err)
		}
		if tc.change != nil {
			tc.change(dir)
		}
		got := Check(dir, opts)
		if got.Passed() || !containsSub(got.Problems, tc.problem) {
			t.Errorf("%s：应报 %q，得到 %v", tc.name, tc.problem, got.Problems)
		}
	}
	// 说明文件里没有 state 一项而 Release 里带着状态附件（第 4 版以前的 Release 不带它，带上也不算错）：
	// 「不多不少」不算它，核对通过，也不核对它的内容。
	dir := filepath.Join(t.TempDir(), "release")
	if err := plain.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, StateName), []byte("随便什么内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := Check(dir, opts)
	if !got.Passed() {
		t.Errorf("说明文件里没有 state 一项时不因状态附件判这一批不能用：%v", got.Problems)
	}
	for _, f := range got.Files {
		if f.Name == StateName {
			t.Errorf("说明文件里没有记状态附件时不应核对它：%v", got.Files)
		}
	}
	// 「名字互不相同」算上状态附件：files 里有一项去掉目录以后与它同名。
	dir = filepath.Join(t.TempDir(), "release")
	if err := pk.Write(dir); err != nil {
		t.Fatal(err)
	}
	doc, _ := jsonorder.Parse(pk.Manifest)
	items := doc.Values["files"].([]any)
	entry := &jsonorder.Object{Keys: []string{"name", "bytes", "sha256"},
		Values: map[string]any{"name": "other/" + StateName, "bytes": json.Number("1"), "sha256": shaA}}
	doc.Values["files"] = append(items, entry)
	os.WriteFile(filepath.Join(dir, ManifestName), append(jsonorder.EncodeIndent(doc), '\n'), 0o644)
	rewriteSums(t, dir, sha256Hex(append(jsonorder.EncodeIndent(doc), '\n')), "")
	os.MkdirAll(filepath.Join(dir, "other"), 0o755)
	os.WriteFile(filepath.Join(dir, "other", StateName), []byte("x"), 0o644)
	got = Check(dir, opts)
	if got.Passed() || !containsSub(got.Problems, "other/"+StateName+" 与 "+StateName+" 在 Release 里的名字相同") {
		t.Errorf("与状态附件在 Release 里同名时应报出来：%v", got.Problems)
	}
}

// 状态附件在 Release 里的名字不带目录，下载下来在一层：放回目录时它不动；说明文件里有它、下载的文件里没有（或者反过来）都报错。
func TestRestoreLayoutWithState(t *testing.T) {
	pk := builtWithState(t)
	flat := filepath.Join(t.TempDir(), "downloaded")
	if err := os.Mkdir(flat, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFlat(t, pk, flat)
	if err := os.WriteFile(filepath.Join(flat, StateName), pk.State, 0o644); err != nil {
		t.Fatal(err)
	}
	moved, err := RestoreLayout(flat)
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != len(Attachments) {
		t.Errorf("状态附件不带目录，不应被挪动：挪动了 %d 个", len(moved))
	}
	if r := Check(flat, CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository}); !r.Passed() {
		t.Errorf("放回以后核对应通过：%v", r.Problems)
	}
	// 下载的文件里少了状态附件。
	flat = filepath.Join(t.TempDir(), "downloaded")
	if err := os.Mkdir(flat, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFlat(t, pk, flat)
	if _, err := RestoreLayout(flat); err == nil || !strings.Contains(err.Error(), "少了文件 "+StateName) {
		t.Errorf("少了状态附件时应报错：%v", err)
	}
	// 说明文件里没有 state 一项，下载的文件里却有状态附件：不算多出来的文件，留在原处，放回以后核对通过。
	plain := builtPackage(t)
	flat = filepath.Join(t.TempDir(), "downloaded")
	if err := os.Mkdir(flat, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFlat(t, plain, flat)
	if err := os.WriteFile(filepath.Join(flat, StateName), fakeState, 0o644); err != nil {
		t.Fatal(err)
	}
	if moved, err := RestoreLayout(flat); err != nil || len(moved) != len(Attachments) {
		t.Errorf("说明文件里没有 state 一项而下载到了状态附件时应照常放回：%v（挪动了 %d 个）", err, len(moved))
	}
	if r := Check(flat, CheckOptions{Tag: testOptions().Tag, Repository: testOptions().Repository}); !r.Passed() {
		t.Errorf("放回以后核对应通过：%v", r.Problems)
	}
}

// check-state 核对的是从 Release 下载下来的三个文件（不下载 13 个数据附件）：
// 说明文件与校验文件一致、标签相同、状态附件与说明文件里记的相同；较早的 Release 不带状态附件。
func TestCheckStateFromRelease(t *testing.T) {
	pk := builtWithState(t)
	writeThree := func(dir string, manifest, sums, state []byte) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, ManifestName), manifest, 0o644)
		os.WriteFile(filepath.Join(dir, SumsName), sums, 0o644)
		if state != nil {
			os.WriteFile(filepath.Join(dir, StateName), state, 0o644)
		}
	}
	dir := filepath.Join(t.TempDir(), "previous")
	writeThree(dir, pk.Manifest, pk.Sums, pk.State)
	r := CheckState(dir, CheckOptions{Tag: testOptions().Tag})
	if !r.Passed() || !r.HasState || r.Bytes != len(fakeState) || r.SHA256 != sha256Hex(fakeState) {
		t.Errorf("刚生成的三个文件核对应通过：%+v", r)
	}
	if r := CheckState(dir, CheckOptions{Tag: "catalog-20261223-1000"}); r.Passed() || !containsSub(r.Problems, "正在取的标签是 catalog-20261223-1000") {
		t.Errorf("标签不同时应核出来：%+v", r)
	}
	// 状态附件坏了。
	dir = filepath.Join(t.TempDir(), "previous-corrupt")
	writeThree(dir, pk.Manifest, pk.Sums, append([]byte("x"), fakeState[1:]...))
	if r := CheckState(dir, CheckOptions{}); r.Passed() || !r.HasState || !containsSub(r.Problems, StateName+"：SHA-256 与说明文件里记的不同") {
		t.Errorf("状态附件改了应核出来：%+v", r)
	}
	// 状态附件没有下载下来。
	dir = filepath.Join(t.TempDir(), "previous-nostate")
	writeThree(dir, pk.Manifest, pk.Sums, nil)
	if r := CheckState(dir, CheckOptions{}); r.Passed() || !r.HasState || !containsSub(r.Problems, "读不了 "+StateName) {
		t.Errorf("没有状态附件时应核出来：%+v", r)
	}
	// 说明文件坏了（与校验文件里记的摘要不同）。
	dir = filepath.Join(t.TempDir(), "previous-badmanifest")
	bad := append([]byte{}, pk.Manifest...)
	bad[40] ^= 1
	writeThree(dir, bad, pk.Sums, pk.State)
	if r := CheckState(dir, CheckOptions{}); r.Passed() || !containsSub(r.Problems, "在 "+SumsName+" 里的一行与文件不一致") {
		t.Errorf("说明文件改了应核出来：%+v", r)
	}
	// 较早的 Release 不带状态附件：核对其余两项通过，HasState 是假。
	plain := builtPackage(t)
	dir = filepath.Join(t.TempDir(), "old")
	writeThree(dir, plain.Manifest, plain.Sums, nil)
	r = CheckState(dir, CheckOptions{})
	if !r.Passed() || r.HasState {
		t.Errorf("不带状态附件的 Release 应是「通过、不带状态」：%+v", r)
	}
	// 说明文件里记了 state、校验文件里也有它的一行：校验文件不对。
	dir = filepath.Join(t.TempDir(), "previous-sums")
	sums := append([]byte(sha256Hex(fakeState)+"  "+StateName+"\n"), pk.Sums...)
	writeThree(dir, pk.Manifest, sums, pk.State)
	if r := CheckState(dir, CheckOptions{}); r.Passed() || !containsSub(r.Problems, "里不该有 "+StateName+" 的一行") {
		t.Errorf("校验文件里列了状态附件时应核出来：%+v", r)
	}
}
